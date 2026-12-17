package main

import (
 "context"
 "io"
 "math"
 "net/http"
 "strconv"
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
 var start float64
 if raw:=r.URL.Query().Get("start");raw!=""{
  var err error
  start,err=strconv.ParseFloat(raw,64)
  if err!=nil || !(start>=0) || math.IsInf(start,0){
   fail(w,http.StatusBadRequest,"Invalid playback position.")
   return
  }
 }
 requestedAudio:=-1
 if raw:=r.URL.Query().Get("audio");raw!=""{
  var err error
  requestedAudio,err=strconv.Atoi(raw)
  if err!=nil || requestedAudio<0{fail(w,http.StatusBadRequest,"Invalid audio track.");return}
 }
 source,err:=a.verifiedVideoSource(r.PathValue("hash"),r.URL.Query().Get("path"))
 if err!=nil{fail(w,http.StatusNotFound,err.Error());return}
 defer source.Close()
 if info,err:=source.Stat();err!=nil || info.Size()>maxMKVFileSize{
  fail(w,http.StatusUnprocessableEntity,"The video exceeds the compatibility streaming limit.")
  return
 }

 if a.playback==nil{fail(w,http.StatusServiceUnavailable,"The media converter is unavailable.");return}
 // A seek replaces the <video> source. Give its previous request time to
 // release the encoder while the browser closes the connection.
 wait:=time.NewTimer(2*time.Second)
 defer wait.Stop()
 select{
 case a.playback.slot<-struct{}{}:
  defer func(){<-a.playback.slot}()
 case <-r.Context().Done():return
 case <-wait.C:
  fail(w,http.StatusServiceUnavailable,"The media converter is busy. Try again shortly.")
  return
 }
 ffmpeg,err:=mediatools.Resolve(a.dataDir,"ffmpeg")
 if err!=nil{fail(w,http.StatusServiceUnavailable,"Built-in video conversion is unavailable.");return}
 ffprobe,err:=mediatools.Resolve(a.dataDir,"ffprobe")
 if err!=nil{fail(w,http.StatusServiceUnavailable,"Built-in video inspection is unavailable.");return}
 probeCtx,stopProbe:=context.WithTimeout(r.Context(),15*time.Second)
 parsed,err:=probeVideo(probeCtx,ffprobe,source)
 stopProbe()
 if err!=nil{fail(w,http.StatusUnprocessableEntity,err.Error());return}
 if start>0 && start>=parsed.durationSeconds(){
  fail(w,http.StatusBadRequest,"Playback position is outside the video.")
  return
 }
 audio:=parsed.defaultAudio()
 if requestedAudio>=0{
  audio=parsed.audioByIndex(requestedAudio)
  if audio==nil{fail(w,http.StatusBadRequest,"Audio track is unavailable for this file.");return}
 }

 video:=parsed.firstVideo()
 if video==nil{fail(w,http.StatusUnprocessableEntity,"This file contains no video stream.");return}

 args:=[]string{"-nostdin","-v","error","-xerror","-threads",strconv.Itoa(min(2,transcodeThreads())),"-readrate","2"}
 if start>0{args=append(args,"-ss",strconv.FormatFloat(start,'f',3,64))}
 args=append(args,"-i","/proc/self/fd/3","-map","0:v:0","-sn","-dn")
 // Accurate input seeks require decoding and discarding frames between the
 // preceding keyframe and the requested position.
 if start==0 && video.browserH264(){
  args=append(args,"-c:v","copy")
 }else{
  plan:=planTranscode(hostMemoryProfile(),video.Height,true)
  if plan.Refuse!=""{fail(w,http.StatusServiceUnavailable,plan.Refuse);return}
  args=compatibilityVideoArgs(args,plan.Threads)
 }
 args=compatibilityAudioArgs(args,audio,0,false)
 args=append(args,"-movflags",playbackMovflags(""),"-frag_duration","1000000","-flush_packets","1","-f","mp4","pipe:1")
 ctx,cancel:=context.WithTimeout(r.Context(),3*time.Hour)
 defer cancel()
 cmd,err:=mkvCommand(ctx,ffmpeg,source,args...)
 if err!=nil{fail(w,http.StatusUnprocessableEntity,"Unable to read the video.");return}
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
  fail(w,http.StatusUnprocessableEntity,"Unable to open the compatibility stream.")
 }else if copyErr!=nil || runErr!=nil{
  // End a failed stream without a clean HTTP EOF so the player can show retry.
  panic(http.ErrAbortHandler)
 }
}

func compatibilityVideoArgs(args []string,threads int)[]string{
 return streamVideoArgs(args,threads,720)
}

func streamVideoArgs(args []string,threads,quality int)[]string{
 width,height,rate:=1280,720,"3M"
 switch quality{
 case 480:width,height,rate=854,480,"1050k"
 case 360:width,height,rate=640,360,"520k"
 case 240:width,height,rate=426,240,"210k"
 }
 scale:="scale=w='min("+strconv.Itoa(width)+",iw)':h='min("+strconv.Itoa(height)+",ih)':force_original_aspect_ratio=decrease:force_divisible_by=2"
 return append(args,"-vf",scale,
  "-c:v","libx264","-preset","ultrafast","-tune","zerolatency","-crf","23","-maxrate",rate,"-bufsize",rate,
  "-pix_fmt","yuv420p","-threads",strconv.Itoa(threads))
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
