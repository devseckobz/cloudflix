package main

import (
 "context"
 "net/http"
 "os"
 "slices"
 "strconv"
 "strings"
 "time"

 "github.com/devseckobz/cloudflix/internal/mediatools"
)

type playbackAudio struct{
 Present bool `json:"present"`
 NeedsCompatibility bool `json:"needsCompatibility"`
 Duration float64 `json:"duration,omitempty"`
 VideoCompatible bool `json:"videoCompatible"`
 VideoCodec string `json:"videoCodec,omitempty"`
 Width int `json:"width,omitempty"`
 Height int `json:"height,omitempty"`
 FrameRate float64 `json:"frameRate,omitempty"`
 Bitrate int64 `json:"bitrate,omitempty"`
 CopyVideo bool `json:"copyVideo"`
 Tracks []playbackAudioTrack `json:"tracks"`
}

type playbackAudioTrack struct{
 Codec string `json:"codec"`
 CopyAudio bool `json:"copyAudio"`
 Index int `json:"index"`
 Language string `json:"language,omitempty"`
 Title string `json:"title,omitempty"`
 Channels int `json:"channels,omitempty"`
 ChannelLayout string `json:"channelLayout,omitempty"`
 Default bool `json:"default"`
 NeedsCompatibility bool `json:"needsCompatibility"`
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

type playbackInspection struct{
 playbackProbe
 ctx context.Context
 cancel context.CancelFunc
 done chan struct{}
 viewers int
 queued bool
 status int
 message string
}

func (m *mkvManager) cancelInspectionsLocked(hash string){
 for _,job:=range m.inspections{
  if job.hash==hash{job.cancel()}
 }
}

// Join the same revision even when both inspection slots are busy.
func (m *mkvManager) inspectionLocked(hash string,stat os.FileInfo)(job *playbackInspection,start bool){
 for _,p:=range m.inspections{
  if p.hash==hash && p.ctx.Err()==nil && sameRevision(stat,p.source){
   p.viewers++
   return p,false
  }
 }
 queued:=false
 select{
 case m.audioProbes<-struct{}{}:
 default:
  if len(m.inspections)==0 || len(m.inspections)>=32{return nil,false}
  queued=true
 }
 ctx,cancel:=context.WithTimeout(context.Background(),5*time.Second)
 job=&playbackInspection{playbackProbe:playbackProbe{hash:hash,source:stat},
  ctx:ctx,cancel:cancel,done:make(chan struct{}),viewers:1,queued:queued}
 m.inspections=append(m.inspections,job)
 return job,true
}

func (m *mkvManager) finishInspection(job *playbackInspection,parsed ffProbe,status int,message string){
 m.mu.Lock()
 defer m.mu.Unlock()
 defer job.cancel()
 m.inspections=slices.DeleteFunc(m.inspections,func(p *playbackInspection)bool{return p==job})
 if !job.queued{<-m.audioProbes}
 if job.ctx.Err()!=nil{status,message=503,"Video inspection was interrupted."}
 job.parsed,job.status,job.message=parsed,status,message
 if status==0 && len(parsed.Streams)<=64{
  now:=time.Now()
  m.probes=slices.DeleteFunc(m.probes,func(p playbackProbe)bool{
   return !now.Before(p.expires) || p.hash==job.hash && os.SameFile(job.source,p.source)
  })
  if len(m.probes)>=8{m.probes=slices.Delete(m.probes,0,1)}
  job.expires=now.Add(2*time.Minute)
  m.probes=append(m.probes,job.playbackProbe)
 }
 close(job.done)
}

func (m *mkvManager) runInspection(job *playbackInspection,dataDir string,source *os.File){
 defer source.Close()
 // A synchronized start can briefly fill both probe slots. Queue by revision
 // within the original deadline so a burst doesn't force a player downgrade.
 if job.queued{
  select{
  case m.audioProbes<-struct{}{}:job.queued=false
  case <-job.ctx.Done():m.finishInspection(job,ffProbe{},503,"Video inspection was interrupted.");return
  }
 }
 ffprobe,err:=mediatools.Resolve(dataDir,"ffprobe")
 if err!=nil{m.finishInspection(job,ffProbe{},503,"Built-in video inspection is unavailable.");return}
 parsed,err:=probeVideo(job.ctx,ffprobe,source)
 if err!=nil{m.finishInspection(job,ffProbe{},422,err.Error());return}
 if stat,err:=source.Stat();err!=nil || !sameRevision(job.source,stat){
  m.finishInspection(job,ffProbe{},503,"The video changed during inspection.")
  return
 }
 m.finishInspection(job,parsed,0,"")
}

func (a *application) inspectPlayback(w http.ResponseWriter,r *http.Request,source *os.File,stat os.FileInfo,timeout time.Duration)(ffProbe,bool){
 m:=a.playback
 hash:=r.PathValue("hash")
 // Reserve work under the same lock as the cache lookup.
 m.mu.Lock()
 for _,p:=range m.probes{
  if p.hash==hash && time.Now().Before(p.expires) && sameRevision(stat,p.source){
   m.mu.Unlock()
   return p.parsed,true
  }
 }
 job,start:=m.inspectionLocked(hash,stat)
 m.mu.Unlock()
 if job==nil{fail(w,503,"Video inspection is busy.");return ffProbe{},false}
 if start{
  // Reopen only the verified descriptor, never a pathname. Its requesting
  // browser can disconnect while other viewers still need the same result.
  input,err:=os.Open("/proc/self/fd/"+strconv.FormatUint(uint64(source.Fd()),10))
  if err!=nil{m.finishInspection(job,ffProbe{},503,"Video inspection is unavailable.")}else{
   go m.runInspection(job,a.dataDir,input)
  }
 }
 ctx,cancel:=context.WithTimeout(r.Context(),timeout)
 defer cancel()
 if !m.waitInspection(ctx,job){
  if r.Context().Err()==nil{fail(w,503,"Video inspection timed out.")}
  return ffProbe{},false
 }
 if job.status!=0{fail(w,job.status,job.message);return ffProbe{},false}
 return job.parsed,true
}

func (m *mkvManager) waitInspection(ctx context.Context,job *playbackInspection)bool{
 select{
 case <-job.done:return true
 case <-ctx.Done():
  m.mu.Lock()
  job.viewers--
  if job.viewers==0{job.cancel()}
  m.mu.Unlock()
  return false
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
 stat,err:=source.Stat()
 if err!=nil{fail(w,404,"Video file is unavailable.");return}
 parsed,ok:=a.inspectPlayback(w,r,source,stat,4*time.Second)
 if !ok{return}
 w.Header().Set("Cache-Control","no-store")
 info:=playbackAudioInfoFor(parsed)
 if info.Duration>0{
  info.Bitrate=int64(float64(stat.Size())*8/info.Duration)
 }
 respond(w,http.StatusOK,info)
}

func playbackAudioInfoFor(parsed ffProbe)playbackAudio{
 primary:=parsed.defaultAudio()
 info:=audioForPlayback(primary)
 info.Duration=parsed.videoDuration()
 if video:=parsed.firstVideo();video!=nil{
  info.VideoCompatible=video.browserH264()
  info.CopyVideo=info.VideoCompatible
  info.Width,info.Height=video.Width,video.Height
  info.VideoCodec=videoCodecString(video)
  info.FrameRate=playbackRate(video.FrameRate)
 }
 tracks:=parsed.audioStreams()
 info.Tracks=make([]playbackAudioTrack,0,len(tracks))
 for _,track:=range tracks{
  info.Tracks=append(info.Tracks,playbackAudioTrack{Index:track.Index,Language:mkvLanguage(track.Tags.Language),
   Codec:track.CodecName,CopyAudio:track.CodecName=="aac" && track.Profile=="LC" && track.Channels>0 && track.Channels<=2,
   Title:track.audioTitle(),Channels:track.Channels,ChannelLayout:track.ChannelLayout,Default:track==primary,
   NeedsCompatibility:audioForPlayback(track).NeedsCompatibility})
 }
 return info
}
