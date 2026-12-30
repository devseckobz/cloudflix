package main

import (
 "bytes"
 "os"
 "os/exec"
 "path/filepath"
 "testing"

 "github.com/devseckobz/cloudflix/internal/mediatools"
)

// Same four seconds for both encoders, with no segment cache. Report
// generation time separately from warm hits and from HTTP/browser delivery.
func BenchmarkCloudflixEngine(b *testing.B){
 if _,err:=exec.LookPath("ffmpeg");err!=nil{b.Skip("FFmpeg needed for fixture")}
 dir:=b.TempDir()
 path:=filepath.Join(dir,"sample.mkv")
 cmd:=exec.CommandContext(b.Context(),"ffmpeg","-v","error","-f","lavfi","-i","testsrc2=size=1280x720:rate=24",
  "-f","lavfi","-i","sine=frequency=440:sample_rate=48000","-t","8","-c:v","libx264","-threads","2","-preset","veryfast",
  "-b:v","2700k","-g","96","-keyint_min","96","-sc_threshold","0","-bf","2","-c:a","ac3","-ac","2",path)
 if out,err:=cmd.CombinedOutput();err!=nil{b.Fatalf("fixture %v %s",err,out)}
 source,err:=os.Open(path)
 if err!=nil{b.Fatal(err)}
 defer source.Close()
 stat,err:=source.Stat()
 if err!=nil{b.Fatal(err)}
 a:=application{playback:newMKVManager(),dataDir:dir}
 exe,err:=mediatools.Resolve(dir,"ffmpeg")
 if err!=nil{b.Fatal(err)}
 cuts:=copyCuts(b.Context(),source,stat.Size(),path,8)
 if len(cuts)!=3{b.Fatal(cuts)}
 audio:=&ffStream{Index:1,CodecName:"ac3",Channels:2}
 full:=&hlsPlayback{source:stat,height:720,quality:720,segments:2,duration:8,audio:audio}
 copyOnly:=&hlsPlayback{source:stat,height:720,quality:-1,segments:2,duration:8,audio:audio,cuts:cuts}
 for _,test:=range []struct{name string;p *hlsPlayback}{{"Encode",full},{"Audio",copyOnly},{"Cached",copyOnly}}{
  b.Run(test.name,func(b *testing.B){
   if test.name=="Cached"{
    a.playback.registerHLS("bench",test.p)
    if _,_,err:=a.sharedSegment(b.Context(),source,test.p,0);err!=nil{b.Fatal(err)}
    if a.playback.cachedSegment(test.p,0)==nil{b.Fatal("cache unavailable")}
   }
   b.ReportAllocs()
   for b.Loop(){
    if _,_,err:=a.sharedSegment(b.Context(),source,test.p,0);err!=nil{b.Fatal(err)}
   }
  })
 }
 // Compare packaging overhead on identical H.264 packets. This standalone
 // fMP4 fragment includes its initialization boxes, with no HLS manifest.
 for _,format:=range []string{"mpegts","mp4"}{
  b.Run(format,func(b *testing.B){
   args:=[]string{"-v","error","-i","/proc/self/fd/3","-map","0:v:0","-c:v","copy","-t","4"}
   if format=="mp4"{args=append(args,"-movflags",playbackMovflags(""))}
   args=append(args,"-f",format,"pipe:1")
   var size int
   for b.Loop(){
    cmd,err:=mkvCommand(b.Context(),exe,source,args...)
    if err!=nil{b.Fatal(err)}
    data,err:=cmd.Output()
    if err!=nil || len(data)==0{b.Fatalf("mux %v bytes %d",err,len(data))}
    if format=="mp4" && (!bytes.Contains(data,[]byte("moof")) || !bytes.Contains(data,[]byte("moov"))){b.Fatal("invalid fMP4")}
    size=len(data)
   }
   b.ReportMetric(float64(size),"bytes/segment")
  })
 }
}
