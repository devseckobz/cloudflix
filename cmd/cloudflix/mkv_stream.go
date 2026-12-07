package main

import (
 "context"
 "io"
 "net/http"
 "strconv"
 "strings"
 "time"

 "github.com/devseckobz/cloudflix/internal/mediatools"
)

// The compatibility stream shares the conversion slot and exits when the
// viewer leaves. Nothing is written to the library or playback cache.
func (a *application) streamCompatibleMKV(w http.ResponseWriter,r *http.Request){
 if r.Method!=http.MethodGet{
  w.Header().Set("Allow",http.MethodGet)
  fail(w,http.StatusMethodNotAllowed,"Use GET to open a compatibility stream.")
  return
 }
 if site:=r.Header.Get("Sec-Fetch-Site");site!="" && site!="same-origin" && site!="none"{
  fail(w,http.StatusForbidden,"Open the compatibility stream from Cloudflix.")
  return
 }
 source,err:=a.validatedMKVSource(r.PathValue("hash"),r.URL.Query().Get("path"))
 if err!=nil{fail(w,http.StatusNotFound,err.Error());return}
 defer source.Close()

 if a.playback==nil{fail(w,http.StatusServiceUnavailable,"The media converter is unavailable.");return}
 select{
 case a.playback.slot<-struct{}{}:
  defer func(){<-a.playback.slot}()
 default:
  fail(w,http.StatusServiceUnavailable,"The media converter is busy. Try again shortly.")
  return
 }
 ffmpeg,err:=mediatools.Resolve(a.dataDir,"ffmpeg")
 if err!=nil{fail(w,http.StatusServiceUnavailable,"Built-in video conversion is unavailable.");return}
 ffprobe,err:=mediatools.Resolve(a.dataDir,"ffprobe")
 if err!=nil{fail(w,http.StatusServiceUnavailable,"Built-in video inspection is unavailable.");return}
 probeCtx,stopProbe:=context.WithTimeout(r.Context(),15*time.Second)
 parsed,err:=probeMKV(probeCtx,ffprobe,source)
 stopProbe()
 if err!=nil{fail(w,http.StatusUnprocessableEntity,err.Error());return}

 var video,audio *ffStream
 for i:=range parsed.Streams{
  stream:=&parsed.Streams[i]
  if video==nil && stream.CodecType=="video"{video=stream}
  if audio==nil && stream.CodecType=="audio"{audio=stream}
 }
 if video==nil{fail(w,http.StatusUnprocessableEntity,"This MKV contains no video stream.");return}

 args:=[]string{"-nostdin","-v","error","-xerror","-threads",strconv.Itoa(min(2,transcodeThreads())),"-readrate","2",
  "-i","/proc/self/fd/3","-map","0:v:0","-map","0:a:0?","-sn","-dn"}
 if video.browserH264(){
  args=append(args,"-c:v","copy")
 }else{
  plan:=planTranscode(hostMemoryProfile(),video.Height,true)
  if plan.Refuse!=""{fail(w,http.StatusServiceUnavailable,plan.Refuse);return}
  args=append(args,"-vf","scale=w='min(1280,iw)':h='min(720,ih)':force_original_aspect_ratio=decrease:force_divisible_by=2",
   "-c:v","libx264","-preset","ultrafast","-tune","zerolatency","-crf","23","-maxrate","3M","-bufsize","3M",
   "-pix_fmt","yuv420p","-threads",strconv.Itoa(plan.Threads))
 }
 if audio==nil || strings.EqualFold(audio.CodecName,"aac"){
  args=append(args,"-c:a","copy")
 }else{
  args=append(args,"-c:a","aac","-b:a","128k")
 }
 args=append(args,"-movflags",playbackMovflags(""),"-frag_duration","1000000","-flush_packets","1","-f","mp4","pipe:1")
 ctx,cancel:=context.WithTimeout(r.Context(),3*time.Hour)
 defer cancel()
 cmd,err:=mkvCommand(ctx,ffmpeg,source,args...)
 if err!=nil{fail(w,http.StatusUnprocessableEntity,"Unable to read the MKV.");return}
 output,err:=cmd.StdoutPipe()
 if err!=nil{fail(w,http.StatusInternalServerError,"Unable to open the video stream.");return}
 if err:=cmd.Start();err!=nil{output.Close();fail(w,http.StatusInternalServerError,"Unable to start the video stream.");return}

 w.Header().Set("Content-Type","video/mp4")
 w.Header().Set("Cache-Control","private, no-store")
 w.Header().Set("X-Accel-Buffering","no")
 w.Header().Set("Accept-Ranges","none")
 controller:=http.NewResponseController(w)
 defer controller.SetWriteDeadline(time.Time{})
 watchdog:=time.AfterFunc(30*time.Second,cancel)
 defer watchdog.Stop()
 writer:=mkvStreamWriter{w,controller,watchdog}
 n,copyErr:=io.Copy(writer,output)
 if copyErr!=nil{cancel()}
 runErr:=cmd.Wait()
 if r.Context().Err()!=nil{return}
 if n==0 && copyErr==nil{
  fail(w,http.StatusUnprocessableEntity,"Unable to stream this MKV. Download it or convert it to MP4.")
 }else if copyErr!=nil || runErr!=nil{
  // End a failed stream without a clean HTTP EOF so the player can show retry.
  panic(http.ErrAbortHandler)
 }
}

type mkvStreamWriter struct{
 http.ResponseWriter
 controller *http.ResponseController
 watchdog *time.Timer
}

func (w mkvStreamWriter)Write(data []byte)(int,error){
 w.watchdog.Reset(30*time.Second)
 _=w.controller.SetWriteDeadline(time.Now().Add(20*time.Second))
 n,err:=w.ResponseWriter.Write(data)
 if err!=nil{return n,err}
 return n,w.controller.Flush()
}
