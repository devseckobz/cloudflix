package main

import (
 "context"
 "net/http"
 "os"
 "slices"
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

// Audio selection and HLS variants inspect the same file. Only reuse metadata
// after the request has verified ownership and opened the current revision.
type playbackProbe struct{
 hash string
 source os.FileInfo
 parsed ffProbe
 expires time.Time
}

func sameRevision(a,b os.FileInfo)bool{
 return os.SameFile(a,b) && a.Size()==b.Size() && a.ModTime().Equal(b.ModTime())
}

func (a *application) inspectPlayback(w http.ResponseWriter,r *http.Request,source *os.File,stat os.FileInfo,timeout time.Duration)(ffProbe,bool){
 m:=a.playback
 hash:=r.PathValue("hash")
 m.mu.Lock()
 for _,p:=range m.probes{
  if p.hash==hash && time.Now().Before(p.expires) && sameRevision(stat,p.source){
   m.mu.Unlock()
   return p.parsed,true
  }
 }
 m.mu.Unlock()
 // Release the inspection slot before writing a potentially large playlist.
 select{
 case m.audioProbes<-struct{}{}:
  defer func(){<-m.audioProbes}()
 default:fail(w,503,"Video inspection is busy.");return ffProbe{},false
 }
 ffprobe,err:=mediatools.Resolve(a.dataDir,"ffprobe")
 if err!=nil{fail(w,503,"Built-in video inspection is unavailable.");return ffProbe{},false}
 ctx,cancel:=context.WithTimeout(r.Context(),timeout)
 defer cancel()
 parsed,err:=probeVideo(ctx,ffprobe,source)
 if err!=nil{fail(w,422,err.Error());return ffProbe{},false}
 if len(parsed.Streams)<=64{
  m.mu.Lock()
  now:=time.Now()
  m.probes=slices.DeleteFunc(m.probes,func(p playbackProbe)bool{
   return !now.Before(p.expires) || p.hash==hash && os.SameFile(stat,p.source)
  })
  if len(m.probes)>=8{m.probes=slices.Delete(m.probes,0,1)}
  m.probes=append(m.probes,playbackProbe{hash,stat,parsed,now.Add(2*time.Minute)})
  m.mu.Unlock()
 }
 return parsed,true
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
 stat,err:=source.Stat()
 if err!=nil{fail(w,404,"Video file is unavailable.");return}
 parsed,ok:=a.inspectPlayback(w,r,source,stat,4*time.Second)
 if !ok{return}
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
