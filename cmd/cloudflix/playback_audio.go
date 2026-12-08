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
 VideoCompatible bool `json:"videoCompatible"`
 Tracks []playbackAudioTrack `json:"tracks"`
}

type playbackAudioTrack struct{
 Index int `json:"index"`
 Language string `json:"language,omitempty"`
 Title string `json:"title,omitempty"`
 Channels int `json:"channels,omitempty"`
 ChannelLayout string `json:"channelLayout,omitempty"`
 Default bool `json:"default"`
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
 primary:=parsed.defaultAudio()
 info:=audioForPlayback(primary)
 info.Duration=parsed.videoDuration()
 if video:=parsed.firstVideo();video!=nil{info.VideoCompatible=video.browserH264()}
 tracks:=parsed.audioStreams()
 info.Tracks=make([]playbackAudioTrack,0,len(tracks))
 for _,track:=range tracks{
  info.Tracks=append(info.Tracks,playbackAudioTrack{Index:track.Index,Language:mkvLanguage(track.Tags.Language),
   Title:track.audioTitle(),Channels:track.Channels,ChannelLayout:track.ChannelLayout,Default:track==primary})
 }
 respond(w,http.StatusOK,info)
}
