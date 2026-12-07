package main

import (
 "context"
 "net/http"
 "strings"
 "time"

 "github.com/devseckobz/cloudflix/internal/mediatools"
)

type playbackAudio struct{
 Present bool `json:"present"`
 NeedsCompatibility bool `json:"needsCompatibility"`
 Duration float64 `json:"duration,omitempty"`
}

func audioForPlayback(stream *ffStream)playbackAudio{
 if stream==nil{return playbackAudio{}}
 // Dolby and DTS decoding varies across Chromium builds. For other formats
 // outside its ordinary web audio codecs, also prefer a stereo AAC stream.
 switch strings.ToLower(stream.CodecName){
 case "aac","mp3","opus","vorbis","flac":
  return playbackAudio{Present:true}
 default:
  return playbackAudio{Present:true,NeedsCompatibility:true}
 }
}

func (a *application) playbackAudioInfo(w http.ResponseWriter,r *http.Request){
 if r.Method!=http.MethodGet{
  w.Header().Set("Allow",http.MethodGet)
  fail(w,http.StatusMethodNotAllowed,"Use GET to inspect playback audio.")
  return
 }
 source,err:=a.verifiedVideoSource(r.PathValue("hash"),r.URL.Query().Get("path"))
 if err!=nil{fail(w,http.StatusNotFound,err.Error());return}
 defer source.Close()

 if a.playback==nil{fail(w,http.StatusServiceUnavailable,"Video inspection is unavailable.");return}
 select{
 case a.playback.audioProbes<-struct{}{}:
  defer func(){<-a.playback.audioProbes}()
 default:
  fail(w,http.StatusServiceUnavailable,"Video inspection is busy.")
  return
 }
 ffprobe,err:=mediatools.Resolve(a.dataDir,"ffprobe")
 if err!=nil{fail(w,http.StatusServiceUnavailable,"Built-in video inspection is unavailable.");return}
 ctx,cancel:=context.WithTimeout(r.Context(),4*time.Second)
 defer cancel()
 parsed,err:=probeVideo(ctx,ffprobe,source)
 if err!=nil{fail(w,http.StatusUnprocessableEntity,err.Error());return}
 w.Header().Set("Cache-Control","no-store")
 info:=audioForPlayback(parsed.defaultAudio())
 info.Duration=parsed.durationSeconds()
 respond(w,http.StatusOK,info)
}
