package main

import (
 "bytes"
 "context"
 "errors"
 "os"
 "os/exec"
 "path/filepath"
 "slices"
 "strconv"
 "strings"
 "testing"
 "time"

 "github.com/devseckobz/cloudflix/internal/mediatools"
)

func accelArgs(height int)[]string{
 args:=[]string{"-nostdin","-v","error","-xerror","-threads","1","-ss","0","-i","/proc/self/fd/3",
  "-map","0:v:0","-sn","-dn","-t","1","-r","30"}
 args=streamVideoArgs(args,1,height)
 args=streamAudioArgs(args,&ffStream{Index:1},0,false,"96k")
 return append(args,"-ar","48000","-muxdelay","0","-muxpreload","0","-f","mpegts","pipe:1")
}

func TestEngineAccelOptions(t *testing.T){
 if newEngineAccel("","")!=nil || newEngineAccel("auto","")!=nil || newEngineAccel("nvenc","ffmpeg")!=nil{
  t.Fatal("hardware must require explicit activation and an absolute path")
 }
 for _,mode:=range []string{"nvenc","vaapi"}{
  a:=newEngineAccel(mode,"")
  if a.exe!="/usr/bin/ffmpeg" || a.videoArgs([]string{"-c:v","copy"})!=nil{t.Fatal("unexpected accelerator configuration")}
  for height,rate:=range map[int]string{240:"210k",360:"520k",480:"1050k",720:"3M"}{
   cpu:=accelArgs(height)
   untouched:=slices.Clone(cpu)
   gpu:=a.videoArgs(cpu)
   if !slices.Equal(cpu,untouched){t.Fatal("mutated fallback options")}
   tail:=cpu[slices.Index(cpu,"-c:a:0")-2:]
   if !slices.Equal(gpu[len(gpu)-len(tail):],tail){t.Fatal("changed audio or transport options")}
   cmd:=" "+strings.Join(gpu," ")+" "
   if strings.Contains(cmd,"libx264") || strings.Contains(cmd,"-crf"){t.Fatal(cmd)}
   options:=[]string{"-c:v h264_"+mode,"-b:v "+rate,"-maxrate "+rate,"-bufsize "+rate,
    "-bf 0","-force_key_frames 0","-g "+strconv.Itoa(hlsSegmentSeconds*30),"-i /proc/self/fd/3"}
   if mode=="vaapi"{
    options=append(options,"-vaapi_device /dev/dri/renderD128","-idr_interval 0","-rc_mode CBR")
    if !strings.Contains(cmd,",format=nv12,hwupload "){t.Fatal(cmd)}
   }else{
    options=append(options,"-pix_fmt yuv420p","-forced-idr 1","-rc cbr")
   }
   for _,opt:=range options{
    if !strings.Contains(cmd," "+opt+" "){t.Fatalf("missing %s in %s",opt,cmd)}
   }
  }
 }
}

func TestEngineAccelRecovery(t *testing.T){
 dir:=t.TempDir()
 binary:=func(name,body string)string{
  path:=filepath.Join(dir,name)
  if err:=os.WriteFile(path,[]byte("#!/bin/sh\n"+body+"\n"),0700);err!=nil{t.Fatal(err)}
  return path
 }
 source,err:=os.Open(binary("source","fixture"))
 if err!=nil{t.Fatal(err)}
 defer source.Close()
 cpu:=binary("software","cat <&3")
 success:="printf G; head -c 187 /dev/zero"
 for _,mode:=range []string{"nvenc","vaapi"}{
  a:=newEngineAccel(mode,binary("gpu",success))
  args:=accelArgs(720)
  data,err:=a.encode(t.Context(),"/missing",source,args)
  if err!=nil || len(data)!=188 || a.retryAfter.Load()!=0{t.Fatalf("GPU output %d %v",len(data),err)}
  ctx,cancel:=context.WithCancel(t.Context())
  cancel()
  if _,err:=a.encode(ctx,cpu,source,args);!errors.Is(err,context.Canceled) || a.retryAfter.Load()!=0{t.Fatal("cancel ran an encoder")}
  for _,body:=range []string{"printf partial; cat <&3; exit 1","printf invalid","exec sleep 20"}{
   a=newEngineAccel(mode,binary("gpu",body))
   ctx,cancel:=context.WithTimeout(t.Context(),1800*time.Millisecond)
   data,err:=a.encode(ctx,cpu,source,args)
   cancel()
   if err!=nil || string(data)!="#!/bin/sh\nfixture\n" || a.retryAfter.Load()<=time.Now().UnixNano(){t.Fatalf("failed recovery for %q: %q %v",body,data,err)}
   binary("gpu",success)
   if got,err:=a.encode(t.Context(),cpu,source,args);err!=nil || !bytes.Equal(got,data){t.Fatal("GPU retried during cooldown")}
  }
 }
}

func TestEngineAccelSystemEncoderOrBundledFallback(t *testing.T){
 if _,err:=exec.LookPath("ffmpeg");err!=nil{t.Skip("system FFmpeg is needed to generate a video")}
 if _,err:=exec.LookPath("ffprobe");err!=nil{t.Skip("system ffprobe is needed to inspect the result")}
 dir:=t.TempDir()
 input:=filepath.Join(dir,"example.mkv")
 cmd:=exec.CommandContext(t.Context(),"ffmpeg","-v","error","-f","lavfi","-i","testsrc2=size=320x240:duration=1",
  "-f","lavfi","-i","sine=duration=1","-c:v","libx264","-threads","1","-c:a","ac3",input)
 if out,err:=cmd.CombinedOutput();err!=nil{t.Fatalf("fixture %v %s",err,out)}
 source,err:=os.Open(input)
 if err!=nil{t.Fatal(err)}
 defer source.Close()
 cpu,err:=mediatools.Resolve(dir,"ffmpeg")
 if err!=nil{t.Fatal(err)}
 for _,mode:=range []string{"nvenc","vaapi"}{
  a:=newEngineAccel(mode,"")
  data,err:=a.encode(t.Context(),cpu,source,accelArgs(240))
  if err!=nil{t.Fatal(err)}
  t.Logf("%s software fallback = %t",mode,a.retryAfter.Load()!=0)
  probe:=exec.CommandContext(t.Context(),"ffprobe","-v","error","-show_entries","stream=codec_name,pix_fmt","-of","csv=p=0","pipe:0")
  probe.Stdin=bytes.NewReader(data)
  tracks,err:=probe.Output()
  if err!=nil || !bytes.Contains(tracks,[]byte("h264,yuv420p")) || !bytes.Contains(tracks,[]byte("aac")){t.Fatalf("%s %q %v",mode,tracks,err)}
 }
}
