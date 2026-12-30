package main

import (
 "context"
 "errors"
 "log"
 "os"
 "path/filepath"
 "slices"
 "strconv"
 "sync/atomic"
 "time"
)

// Opt in at service startup. The private FFmpeg remains the CPU fallback.
// Only the HLS video encoder changes. Decode and scale stay on the CPU.
var hlsAccel=newEngineAccel(os.Getenv("CLOUDFLIX_ACCEL"),os.Getenv("CLOUDFLIX_ACCEL_FFMPEG"))

type engineAccel struct{
 mode,exe string
 retryAfter atomic.Int64
}

func newEngineAccel(mode,exe string)*engineAccel{
 if mode!="nvenc" && mode!="vaapi"{return nil}
 if exe==""{exe="/usr/bin/ffmpeg"}
 if !filepath.IsAbs(exe){return nil}
 return &engineAccel{mode:mode,exe:exe}
}

// Replace the software video options produced by streamVideoArgs. Leave
// source selection, seek, scaling limits, audio and muxing intact. Each
// short-lived process must produce a self-contained segment starting at IDR.
func (a *engineAccel) videoArgs(cpu []string)[]string{
 start:=slices.Index(cpu,"-vf")
 if start<0 || len(cpu)<start+4 || cpu[start+2]!="-c:v" || cpu[start+3]!="libx264"{return nil}
 end:=slices.Index(cpu[start:],"-threads")
 if end<0 || start+end+1>=len(cpu){return nil}
 end+=start
 rate:=slices.Index(cpu[start:end],"-maxrate")
 if rate<0 || start+rate+1>=end{return nil}
 peak:=cpu[start+rate+1]
 args:=make([]string,0,len(cpu)+16)
 if a.mode=="vaapi"{args=append(args,"-vaapi_device","/dev/dri/renderD128")}
 args=append(args,cpu[:start]...)
 scale:=cpu[start+1]
 if a.mode=="vaapi"{
  args=append(args,"-vf",scale+",format=nv12,hwupload","-c:v","h264_vaapi","-rc_mode","CBR","-idr_interval","0")
 }else{
  args=append(args,"-vf",scale,"-c:v","h264_nvenc","-pix_fmt","yuv420p","-preset","p4",
   "-tune","ll","-rc","cbr","-zerolatency","1","-forced-idr","1")
 }
 args=append(args,"-b:v",peak,"-maxrate",peak,"-bufsize",peak,"-bf","0","-aud","1",
  "-g",strconv.Itoa(30*hlsSegmentSeconds),"-force_key_frames","0")
 return append(args,cpu[end:]...)
}

func encodeEngineSegment(ctx context.Context,ffmpeg string,source *os.File,args []string)([]byte,error){
 return hlsAccel.encode(ctx,ffmpeg,source,args)
}

func (a *engineAccel) encode(ctx context.Context,ffmpeg string,source *os.File,args []string)([]byte,error){
 if err:=ctx.Err();err!=nil{return nil,err}
 if a!=nil{
  retry:=a.retryAfter.Load()
  if time.Now().UnixNano()>=retry{
   // Reserve most of the original request budget for software fallback.
   budget:=4*time.Second
   if deadline,ok:=ctx.Deadline();ok{budget=min(budget,time.Until(deadline)/3)}
   if gpu:=a.videoArgs(args);gpu!=nil && budget>=100*time.Millisecond{
    attempt,cancel:=context.WithTimeout(ctx,budget)
    data,err:=runEngineSegment(attempt,a.exe,source,gpu)
    cancel()
    if ctx.Err()!=nil{return nil,ctx.Err()}
    if err==nil && len(data)%188==0 && data[0]==0x47{return data,nil}
    if a.retryAfter.CompareAndSwap(retry,time.Now().Add(time.Minute).UnixNano()){
     log.Printf("Cloudflix %s encoding unavailable, using software for one minute",a.mode)
    }
   }
  }
 }
 return runEngineSegment(ctx,ffmpeg,source,args)
}

func runEngineSegment(ctx context.Context,exe string,source *os.File,args []string)([]byte,error){
 cmd,err:=mkvCommand(ctx,exe,source,args...)
 if err!=nil{return nil,errors.New("Unable to read the video.")}
 var data hlsSegmentBuffer
 cmd.Stdout=&data
 cmd.WaitDelay=250*time.Millisecond
 if err=cmd.Run();err!=nil||data.data.Len()==0{
  return nil,errors.New("Unable to generate this playback segment.")
 }
 return data.data.Bytes(),nil
}
