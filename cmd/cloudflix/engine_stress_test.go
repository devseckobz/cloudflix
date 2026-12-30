package main

import (
 "context"
 "crypto/sha256"
 "fmt"
 "os"
 "testing"
 "time"
)

func TestEngineProbeBurstQueue(t *testing.T){
 m:=newMKVManager()
 file,err:=os.CreateTemp(t.TempDir(),"test")
 if err!=nil{t.Fatal(err)}
 defer file.Close()
 stat,err:=file.Stat()
 if err!=nil{t.Fatal(err)}
 reserve:=func(hash string)(*playbackInspection,bool){
  m.mu.Lock()
  defer m.mu.Unlock()
  return m.inspectionLocked(hash,stat)
 }
 var jobs []*playbackInspection
 for i:=0;i<32;i++{
  job,start:=reserve(fmt.Sprint(i))
  if !start || job.queued!=(i>=2){t.Fatalf("reservation %d",i)}
  jobs=append(jobs,job)
 }
 if extra,_:=reserve("extra");extra!=nil{t.Fatal("unbounded inspection queue")}
 if match,start:=reserve("3");match!=jobs[3] || start{t.Fatal("duplicate queued probe")}
 // Cancellation of a queued job must leave both active slots occupied.
 input,err:=os.Open(file.Name())
 if err!=nil{t.Fatal(err)}
 jobs[2].cancel()
 m.runInspection(jobs[2],t.TempDir(),input)
 if len(m.audioProbes)!=2 || jobs[2].status!=503{t.Fatal("queued cancellation took an active slot")}
 for i,job:=range jobs{
  if i!=2{m.finishInspection(job,ffProbe{},503,"done")}
 }
 if len(m.audioProbes)!=0 || len(m.inspections)!=0{t.Fatal("leaked reservations")}
}

func TestEngineCopyCapacityAndQueueCancellation(t *testing.T){
 p:=hostProfile{Cores:2,TotalBytes:1024*mib,AvailableBytes:768*mib}
 s:=engineScheduler{copies:1,memory:96*mib}
 if _,ok:=s.plan(p,-1);!ok{t.Fatal("second core idle")}
 s.copies++
 if _,ok:=s.plan(p,-1);ok{t.Fatal("oversubscribed copy jobs")}
 s.copies,s.videos=1,1
 if _,ok:=s.plan(p,-1);ok{t.Fatal("did not leave capacity for video")}
 m:=newMKVManager()
 m.videoQueue<-struct{}{}
 ctx,stop:=context.WithTimeout(t.Context(),25*time.Millisecond)
 defer stop()
 if _,_,err:=m.acquireEngine(ctx,720);err==nil{t.Fatal("queue ignored timeout")}
 if len(m.videoQueue)!=1 || len(m.copyQueue)!=0{t.Fatal("queue leak")}
}

func TestEngineCachedValidator(t *testing.T){
 m:=newMKVManager()
 p:=&hlsPlayback{}
 m.hls["movie"]=p
 a,b:=[]byte("first"),[]byte("other")
 m.rememberSegment(p,0,a)
 if len(m.segments)!=1 || m.segments[0].etag==""{t.Fatal("missing validator")}
 m.rememberSegment(p,0,b)
 for _,data:=range [][]byte{a,b}{
  if got,want:=m.segmentETag(data),fmt.Sprintf(`"%x"`,sha256.Sum256(data));got!=want{t.Fatal("stale validator",got,want)}
 }
}

func TestEngineFullPoolProtectsActivePlaylists(t *testing.T){
 m:=newMKVManager()
 info,err:=os.Stat(".")
 if err!=nil{t.Fatal(err)}
 for i:=range hlsSessionLimit{
  id:=fmt.Sprint(i)
  if m.registerHLS(id,&hlsPlayback{hash:id,source:info})!=id{t.Fatal("early refusal")}
 }
 extra:=&hlsPlayback{hash:"new",source:info}
 if m.registerHLS("extra",extra)!=""{t.Fatal("evicted an active viewer")}
 if id:=m.registerHLS("same",&hlsPlayback{hash:"0",source:info});id!="0"{t.Fatal("failed to share active stream")}
 m.hls["1"].used=time.Now().Add(-2*hlsActiveWindow)
 if m.registerHLS("extra",extra)!="extra" || m.hls["1"]!=nil || len(m.hls)!=hlsSessionLimit{t.Fatal("failed to reuse idle slot")}
 for i:=range hlsSessionLimit{
  if i!=1 && m.hlsPlayback(fmt.Sprint(i),fmt.Sprint(i))==nil{t.Fatal("lost active viewer",i)}
 }
}
