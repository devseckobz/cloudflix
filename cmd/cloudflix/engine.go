package main

import (
 "context"
 "errors"
 "fmt"
 "os"
 "runtime"
 "strconv"
 "strings"
 "sync"
 "time"
)

// An approximate RFC 6381 capability hint from ffprobe. Omit unknown profiles
// rather than guessing that a device can decode them.
func videoCodecString(video *ffStream)string{
 if video.CodecName!="h264" || video.Level<=0 || video.Level>255{return ""}
 var prefix string
 switch video.Profile{
 case "Constrained Baseline":prefix="42e0"
 case "Baseline":prefix="4200"
 case "Main":prefix="4d00"
 case "High":prefix="6400"
 default:return ""
 }
 return fmt.Sprintf("avc1.%s%02x",prefix,video.Level)
}

func playbackRate(raw string)float64{
 num,den,ok:=strings.Cut(raw,"/")
 if !ok{return 0}
 n,e:=strconv.ParseUint(num,10,32)
 d,err:=strconv.ParseUint(den,10,32)
 if e!=nil || err!=nil || d==0 || n>1000*d{return 0}
 return float64(n)/float64(d)
}

// Keep the existing converter semaphore for legacy full-file preparation.
// Active segment jobs collectively hold one permit. Small hosts serialize
// encoders, but a copy or AAC job can fit alongside a video encode.
type engineScheduler struct{
 mu sync.Mutex
 copies,videos int
 opening bool
 memory uint64
 changed chan struct{}
}

func (s *engineScheduler) plan(p hostProfile,height int)(transcodeDecision,bool){
 p.AvailableBytes-=min(s.memory,p.AvailableBytes)
 if height<0{
  room:=p.AvailableBytes>=memoryReserve(p.TotalBytes)+96*mib
  return transcodeDecision{MemoryBytes:96*mib},room && s.copies<min(4,max(1,p.Cores-s.videos))
 }
 if s.videos>0 && (p.Cores<8 || s.videos>=2){return transcodeDecision{},false}
 if p.Cores>=8{p.Cores/=2}
 plan:=planTranscode(p,height,true)
 return plan,plan.Refuse==""
}

func (m *mkvManager) acquireCopy(ctx context.Context)(func(),error){
 _,release,err:=m.acquireEngine(ctx,-1)
 return release,err
}

func (m *mkvManager) acquireEngine(ctx context.Context,height int)(transcodeDecision,func(),error){
 // Only the next request in each class competes for newly released capacity.
 // A player filling its buffer must not jump ahead of another waiting viewer.
 queue:=m.videoQueue
 if height<0{queue=m.copyQueue}
 select{
 case queue<-struct{}{}:defer func(){<-queue}()
 case <-ctx.Done():return transcodeDecision{},nil,ctx.Err()
 }
 s:=&m.scheduler
 for ctx.Err()==nil{
  p:=hostMemoryProfileForEngine()
  s.mu.Lock()
  first:=s.videos+s.copies==0
  plan,ok:=s.plan(p,height)
  if !ok && first{
   s.mu.Unlock()
   if plan.Refuse!=""{return plan,nil,errors.New(plan.Refuse)}
   return plan,nil,errors.New("Insufficient memory to start playback.")
  }
  if s.opening{ok=false}
  if ok && first{
   // Never wait for a legacy converter under the scheduler lock. Other
   // clients must still be able to join or cancel while the slot is busy.
   s.opening=true
   s.mu.Unlock()
   select{
   case m.slot<-struct{}{}:
   case <-ctx.Done():
    s.mu.Lock()
    s.opening=false
    s.wake()
    s.mu.Unlock()
    return plan,nil,ctx.Err()
   }
   s.mu.Lock()
   s.opening=false
   s.wake()
   plan,ok=s.plan(hostMemoryProfileForEngine(),height)
   if !ok{<-m.slot;s.mu.Unlock();continue}
  }
  if ok{
   if height<0{s.copies++}else{s.videos++}
   s.memory+=plan.MemoryBytes
   s.mu.Unlock()
   return plan,func(){
    s.mu.Lock()
    if height<0{s.copies--}else{s.videos--}
    s.memory-=plan.MemoryBytes
    if s.videos+s.copies==0{<-m.slot}
    s.wake()
    s.mu.Unlock()
   },nil
  }
  if s.changed==nil{s.changed=make(chan struct{})}
  signal:=s.changed
  s.mu.Unlock()
  select{
  case <-signal:
  case <-ctx.Done():
  }
 }
 return transcodeDecision{},nil,ctx.Err()
}

func (s *engineScheduler) wake(){
 if s.changed!=nil{close(s.changed);s.changed=nil}
}

func hostMemoryProfileForEngine()hostProfile{
 p:=hostMemoryProfile()
 p.Cores=min(p.Cores,runtime.GOMAXPROCS(0))
 return p
}

func segmentCacheBudget(p hostProfile)int{
 available:=p.AvailableBytes-min(p.AvailableBytes,memoryReserve(p.TotalBytes))
 return int(min(hlsCacheBytes,available/16))
}

type segmentKey struct{
 playback *hlsPlayback
 index int
}

type segmentWork struct{
 ctx context.Context
 cancel context.CancelFunc
 done chan struct{}
 viewers int
 data []byte
 status int
 err error
}

// A viewer can seek away while a second viewer still needs the same bytes.
// Reopen the verified descriptor so cancellation never closes another reader.
func (a *application) sharedSegment(ctx context.Context,source *os.File,p *hlsPlayback,index int)([]byte,int,error){
 m:=a.playback
 if data:=m.cachedSegment(p,index);data!=nil{return data,200,nil}
 key:=segmentKey{p,index}
 m.mu.Lock()
 job:=m.pending[key]
 if job==nil || job.ctx.Err()!=nil{
  if len(m.pending)>=32{m.mu.Unlock();return nil,503,errors.New("Playback is busy.")}
  input,err:=os.Open("/proc/self/fd/"+strconv.FormatUint(uint64(source.Fd()),10))
  if err!=nil{m.mu.Unlock();return nil,503,errors.New("Unable to open this movie.")}
  work,cancel:=context.WithTimeout(context.Background(),40*time.Second)
  job=&segmentWork{ctx:work,cancel:cancel,done:make(chan struct{})}
  if m.pending==nil{m.pending=make(map[segmentKey]*segmentWork)}
  m.pending[key]=job
  go func(){
   defer input.Close()
   defer cancel()
   job.data,job.status,job.err=a.encodeHLSSegment(work,input,p,index)
   m.mu.Lock()
   if m.pending[key]==job{delete(m.pending,key)}
   close(job.done)
   m.mu.Unlock()
  }()
 }
 job.viewers++
 m.mu.Unlock()
 select{
 case <-ctx.Done():
  m.mu.Lock()
  job.viewers--
  if job.viewers==0{job.cancel()}
  m.mu.Unlock()
  return nil,503,ctx.Err()
 case <-job.done:
  return job.data,job.status,job.err
 }
}
