package main

import (
 "context"
 "errors"
 "math"
 "os"
 "testing"
 "time"
)

func TestEngineCapabilities(t *testing.T){
 parsed:=ffProbe{Streams:[]ffStream{
  {CodecType:"video",CodecName:"h264",PixelFormat:"yuv420p",Profile:"High",Level:41,FrameRate:"24000/1001",Width:1920,Height:1080},
  {CodecType:"audio",CodecName:"aac",Channels:2,Profile:"LC"},
  {CodecType:"audio",CodecName:"ac3",Channels:6},
 }}
 info:=playbackAudioInfoFor(parsed)
 if !info.CopyVideo || info.VideoCodec!="avc1.640029" || info.Width!=1920 || info.Height!=1080 || math.Abs(info.FrameRate-23.976)>0.001{
  t.Fatalf("invalid video hint %+v",info)
 }
 if len(info.Tracks)!=2 || !info.Tracks[0].CopyAudio || info.Tracks[1].CopyAudio || info.Tracks[1].Codec!="ac3"{t.Fatal(info.Tracks)}
 for _,rate:=range []string{"1/0","0/0","-1/30","nan","30000/1"}{
  if playbackRate(rate)!=0{t.Fatal(rate)}
 }
 parsed.Streams[0].CodecName="hevc"
 info=playbackAudioInfoFor(parsed)
 if info.CopyVideo || info.VideoCodec!=""{t.Fatal("unsupported copy")}
}

func TestEngineBudget(t *testing.T){
 s:=engineScheduler{}
 p:=hostProfile{Cores:2,TotalBytes:1024*mib,AvailableBytes:896*mib}
 plan,ok:=s.plan(p,720)
 if !ok{t.Fatal(plan)}
 s.videos=1
 s.memory=plan.MemoryBytes
 if _,ok:=s.plan(p,720);ok{t.Fatal("two encoders on small host")}
 if _,ok:=s.plan(p,-1);!ok{t.Fatal("copy blocked by encoder")}
 p.AvailableBytes=s.memory+memoryReserve(p.TotalBytes)
 if _,ok:=s.plan(p,-1);ok{t.Fatal("memory overcommit")}
 p.AvailableBytes=0
 if segmentCacheBudget(p)!=0{t.Fatal("cache grew under pressure")}
 p.AvailableBytes=memoryReserve(p.TotalBytes)+32*mib
 if segmentCacheBudget(p)!=int(2*mib){t.Fatal("cache did not shrink")}
 p=hostProfile{Cores:8,TotalBytes:8<<30,AvailableBytes:6<<30}
 if _,ok:=s.plan(p,720);!ok{t.Fatal("spare encoder capacity not used")}
 if segmentCacheBudget(p)!=hlsCacheBytes{t.Fatal("cache cap")}
}

func TestEngineViewerCancellation(t *testing.T){
 m:=newMKVManager()
 a:=application{playback:m}
 m.slot<-struct{}{}
 file,err:=os.CreateTemp(t.TempDir(),"clip")
 if err!=nil{t.Fatal(err)}
 defer file.Close()
 p:=&hlsPlayback{height:720}
 ctx,cancel:=context.WithTimeout(t.Context(),5*time.Second)
 defer cancel()
 request:=func(ctx context.Context)chan error{
  ch:=make(chan error,1)
  go func(){_,_,err:=a.sharedSegment(ctx,file,p,0);ch<-err}()
  return ch
 }
 wait:=func(n int)*segmentWork{
  t.Helper()
  for ctx.Err()==nil{
   m.mu.Lock()
   job:=m.pending[segmentKey{p,0}]
   ready:=job!=nil && job.viewers==n
   m.mu.Unlock()
   if ready{return job}
   time.Sleep(time.Millisecond)
  }
  t.Fatal("viewer timeout")
  return nil
 }
 first,leave:=context.WithCancel(ctx)
 defer leave()
 c1:=request(first)
 job:=wait(1)
 second,stop:=context.WithCancel(ctx)
 defer stop()
 c2:=request(second)
 if job!=wait(2){t.Fatal("parallel encode")}
 leave()
 if !errors.Is(<-c1,context.Canceled) || job.ctx.Err()!=nil{t.Fatal("first viewer stopped second viewer")}
 stop()
 if !errors.Is(<-c2,context.Canceled){t.Fatal("second viewer did not cancel")}
 select{
 case <-job.done:
 case <-ctx.Done():t.Fatal("abandoned encode did not stop")
 }
 <-m.slot
 release,err:=m.acquireCopy(ctx)
 if err!=nil{t.Fatal(err)}
 release()
 if len(m.slot)!=0{t.Fatal("leaked slot")}
}
