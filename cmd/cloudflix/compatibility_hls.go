package main

import (
 "bytes"
 "compress/gzip"
 "context"
 "crypto/sha256"
 "errors"
 "fmt"
 "math"
 "net/http"
 "net/url"
 "os"
 "strconv"
 "strings"
 "sync"
 "time"

 "github.com/devseckobz/cloudflix/internal/mediatools"
 "github.com/devseckobz/cloudflix/static"
)

const (
 hlsSegmentSeconds=4
 hlsSessionLimit=32
 hlsSessionIdle=3*time.Hour
 // Protect active timelines through the longest client buffer and a seek.
 hlsActiveWindow=time.Minute
 hlsSegmentLimit=4<<20
 hlsCacheBytes=8<<20
 hlsCacheEntries=12
 hlsCacheTTL=time.Minute
)

type hlsSeekIndex struct{
 once sync.Once
 aligned []bool
}

type hlsPlayback struct{
 seek *hlsSeekIndex
 cuts []float64
 hash,path string
 source os.FileInfo
 duration float64
 segments int
 audio *ffStream
 height int
 frameRate string
 quality int
 used time.Time
}

func (playback *hlsPlayback) sameSource(other *hlsPlayback)bool{
 if playback.hash!=other.hash||playback.path!=other.path||playback.quality!=other.quality||!sameRevision(playback.source,other.source){return false}
 if playback.audio==nil||other.audio==nil{return playback.audio==nil&&other.audio==nil}
 return playback.audio.Index==other.audio.Index
}

func (m *mkvManager) registerHLS(id string,playback *hlsPlayback)string{
 m.mu.Lock()
 defer m.mu.Unlock()
 now:=time.Now()
 var oldest string
 for key,current:=range m.hls{
  if now.Sub(current.used)>hlsSessionIdle{delete(m.hls,key);continue}
  // VOD playlist segment URLs must stay stable when a player reloads it.
  if current.sameSource(playback){current.used=now;return key}
  if now.Sub(current.used)<hlsActiveWindow{continue}
  if oldest=="" || current.used.Before(m.hls[oldest].used){oldest=key}
 }
 if len(m.hls)>=hlsSessionLimit{
  if oldest==""{return ""}
  delete(m.hls,oldest)
 }
 playback.used=now
 m.hls[id]=playback
 return id
}

func (m *mkvManager) hlsPlayback(id,hash string)*hlsPlayback{
 m.mu.Lock()
 defer m.mu.Unlock()
 playback:=m.hls[id]
 if playback==nil || playback.hash!=hash{return nil}
 now:=time.Now()
 if now.Sub(playback.used)>hlsSessionIdle{delete(m.hls,id);return nil}
 playback.used=now
 return playback
}

func hlsSegmentCount(duration float64)int{
 count:=max(1,int(math.Ceil(duration/hlsSegmentSeconds)))
 if count>1 && duration-float64(count-1)*hlsSegmentSeconds<0.25{count--}
 return count
}

func (playback *hlsPlayback) segmentDuration(index int)float64{
 if index==playback.segments-1{return playback.duration-float64(index*hlsSegmentSeconds)}
 return hlsSegmentSeconds
}

func allowHLSRequest(w http.ResponseWriter,r *http.Request)bool{
 if site:=r.Header.Get("Sec-Fetch-Site");site!=""&&site!="same-origin"&&site!="none"{
  fail(w,403,"Open the stream from Cloudflix.")
  return false
 }
 return true
}

// List the suggested starting variant first. The player can then change
// bitrate on aligned segment boundaries without discarding buffered media.
// Peak rates include the AAC track, transport overhead and encoder bursts.
var hlsVariants=[]struct{height,bandwidth int}{
 {240,460000},{360,920000},{480,1700000},{720,4400000},
}

func hlsMaster(query url.Values)[]byte{
 first:=360
 for _,v:=range hlsVariants{
  if query.Get("initial")==strconv.Itoa(v.height){first=v.height;break}
 }
 params:=url.Values{"path":{query.Get("path")}}
 for _,key:=range []string{"audio","start"}{
  if value:=query.Get(key);value!=""{params.Set(key,value)}
 }
 var b bytes.Buffer
 b.WriteString("#EXTM3U\n#EXT-X-VERSION:3\n#EXT-X-INDEPENDENT-SEGMENTS\n")
 for _,initial:=range []bool{true,false}{
  for _,v:=range hlsVariants{
   if (v.height==first)!=initial{continue}
   params.Set("quality",strconv.Itoa(v.height))
   fmt.Fprintf(&b,"#EXT-X-STREAM-INF:BANDWIDTH=%d\nhls.m3u8?%s\n",v.bandwidth,params.Encode())
  }
 }
 return b.Bytes()
}

func sendPlaylist(w http.ResponseWriter,r *http.Request,data []byte){
 w.Header().Set("Content-Type","application/vnd.apple.mpegurl")
 w.Header().Set("Cache-Control","private, no-store")
 w.Header().Add("Vary","Accept-Encoding")
 if len(data)>=1024 && static.AcceptsGzip(r.Header.Get("Accept-Encoding")){
  w.Header().Set("Content-Encoding","gzip")
  z,_:=gzip.NewWriterLevel(w,gzip.BestSpeed)
  _,_=z.Write(data)
  _=z.Close()
  return
 }
 _,_=w.Write(data)
}

func (a *application) compatibilityPlaylist(w http.ResponseWriter,r *http.Request){
 if !allowHLSRequest(w,r){return}
 if a.playback==nil{fail(w,503,"The media converter is unavailable.");return}
 quality:=720
 query:=r.URL.Query()
 switch query.Get("quality"){
 case "","720":
 case "auto":quality=0
 case "480":quality=480
 case "360":quality=360
 case "240":quality=240
 default:fail(w,400,"Invalid stream quality.");return
 }
 hash,path:=r.PathValue("hash"),query.Get("path")
 source,err:=a.verifiedVideoSource(hash,path)
 if err!=nil{fail(w,404,err.Error());return}
 defer source.Close()
 stat,err:=source.Stat()
 if err!=nil||stat.Size()>maxMKVFileSize{fail(w,422,"The video exceeds the streaming limit.");return}
 if r.Method==http.MethodHead{
  sendPlaylist(w,r,nil)
  return
 }
 if quality==0{
  sendPlaylist(w,r,hlsMaster(query))
  return
 }

 parsed,ok:=a.inspectPlayback(w,r,source,stat,5*time.Second)
 if !ok{return}
 duration:=parsed.videoDuration()
 video:=parsed.firstVideo()
 if video==nil||duration<=0||duration>24*60*60{fail(w,422,"The movie timeline is unavailable.");return}
 audio:=parsed.defaultAudio()
 if raw:=query.Get("audio");raw!=""{
  index,err:=strconv.Atoi(raw)
  if err!=nil{fail(w,400,"Invalid audio track.");return}
  audio=parsed.audioByIndex(index)
  if audio==nil{fail(w,400,"Audio track is unavailable for this file.");return}
 }
 start:=0.0
 if raw:=query.Get("start");raw!=""{
  start,err=strconv.ParseFloat(raw,64)
  if err!=nil||!(start>=0&&start<duration){fail(w,400,"Invalid playback position.");return}
 }
 id,err:=randomToken()
 if err!=nil{fail(w,500,"Unable to open a playback playlist.");return}
 playback:=&hlsPlayback{hash:hash,path:path,source:stat,duration:duration,segments:hlsSegmentCount(duration),audio:audio,height:video.Height,frameRate:video.FrameRate,quality:quality}
 if video.CodecName=="h264" && strings.HasSuffix(strings.ToLower(path),".mkv"){playback.seek=&hlsSeekIndex{}}
 id=a.playback.registerHLS(id,playback)
 if id==""{playlistBusy(w);return}

 var playlist bytes.Buffer
 playlist.Grow(180*playback.segments)
 target:=int(math.Ceil(max(float64(hlsSegmentSeconds),playback.segmentDuration(playback.segments-1))))
 fmt.Fprintf(&playlist,"#EXTM3U\n#EXT-X-VERSION:3\n#EXT-X-TARGETDURATION:%d\n#EXT-X-MEDIA-SEQUENCE:0\n#EXT-X-PLAYLIST-TYPE:VOD\n",target)
 if start>0{fmt.Fprintf(&playlist,"#EXT-X-START:TIME-OFFSET=%.3f,PRECISE=YES\n",start)}
 for index:=range playback.segments{
  // Each independently encoded segment starts its own timestamp sequence.
  if index>0{playlist.WriteString("#EXT-X-DISCONTINUITY\n")}
  fmt.Fprintf(&playlist,"#EXTINF:%.6f,\n/api/playback/%s/hls/%s/%d.ts\n",playback.segmentDuration(index),hash,id,index)
 }
 playlist.WriteString("#EXT-X-ENDLIST\n")
 sendPlaylist(w,r,playlist.Bytes())
}

var errPlaylistBusy=errors.New("All playback slots are in use. Try again shortly.")

func playlistBusy(w http.ResponseWriter){
 w.Header().Set("Retry-After","5")
 fail(w,http.StatusServiceUnavailable,errPlaylistBusy.Error())
}

type hlsSegmentBuffer struct{data bytes.Buffer}

// A playback object identifies one source revision, audio track and quality.
// Only look here after the handler has rechecked ownership and the open file.
type hlsSegment struct{
 playback *hlsPlayback
 index int
 expires time.Time
 data []byte
 etag string
}

func (m *mkvManager) segmentETag(data []byte)string{
 m.mu.Lock()
 for _,s:=range m.segments{
  // Only immutable bytes from this exact allocation can share a validator.
  if len(s.data)==len(data) && len(data)>0 && &s.data[0]==&data[0]{
   m.mu.Unlock()
   return s.etag
  }
 }
 m.mu.Unlock()
 return fmt.Sprintf(`"%x"`,sha256.Sum256(data))
}

func (m *mkvManager) cachedSegment(playback *hlsPlayback,index int)[]byte{
 m.mu.Lock()
 defer m.mu.Unlock()
 for _,s:=range m.segments{
  if s.playback==playback && s.index==index && time.Now().Before(s.expires){return s.data}
 }
 return nil
}

func (m *mkvManager) rememberSegment(playback *hlsPlayback,index int,data []byte){
 if len(data)==0 || cap(data)>hlsCacheBytes{return}
 tag:=fmt.Sprintf(`"%x"`,sha256.Sum256(data))
 budget:=segmentCacheBudget(hostMemoryProfile())
 m.mu.Lock()
 defer m.mu.Unlock()
 if budget<cap(data){m.segments=nil;return}
 // A removal or eviction during encoding must not put the movie back.
 live:=false
 for _,stream:=range m.hls{if stream==playback{live=true;break}}
 if !live{return}
 now:=time.Now()
 remaining:=budget-cap(data)
 // Most recent first. Charge the full backing buffer, including spare capacity.
 next:=make([]hlsSegment,1,hlsCacheEntries)
 next[0]=hlsSegment{playback,index,now.Add(hlsCacheTTL),data,tag}
 for _,s:=range m.segments{
  if len(next)>=hlsCacheEntries{break}
  if !now.Before(s.expires) || cap(s.data)>remaining || (s.playback==playback && s.index==index){continue}
  remaining-=cap(s.data)
  next=append(next,s)
 }
 m.segments=next
}

func (b *hlsSegmentBuffer)Write(p []byte)(int,error){
 // A named field keeps bytes.Buffer.ReadFrom from bypassing the limit in io.Copy.
 if len(p)>hlsSegmentLimit-b.data.Len(){return 0,errors.New("HLS segment exceeds its output limit")}
 return b.data.Write(p)
}

func (a *application) compatibilitySegment(w http.ResponseWriter,r *http.Request){
 if !allowHLSRequest(w,r){return}
 if a.playback==nil{fail(w,503,"The media converter is unavailable.");return}
 playback:=a.playback.hlsPlayback(r.PathValue("session"),r.PathValue("hash"))
 raw,ok:=strings.CutSuffix(r.PathValue("segment"),".ts")
 index,err:=strconv.Atoi(raw)
 if playback==nil||!ok||err!=nil||index<0||index>=playback.segments{fail(w,404,"Playback segment is unavailable.");return}
 source,err:=a.verifiedVideoSource(playback.hash,playback.path)
 if err!=nil{fail(w,404,err.Error());return}
 info,err:=source.Stat()
 if err!=nil||!sameRevision(info,playback.source){
  source.Close()
  fail(w,404,"The movie has changed. Reopen the player.");return
 }
 if r.Method==http.MethodHead{
  source.Close()
  w.Header().Set("Content-Type","video/mp2t")
  return
 }

 data,status,err:=a.sharedSegment(r.Context(),source,playback,index)
 source.Close()
 if r.Context().Err()!=nil{return}
 if err!=nil{fail(w,status,err.Error());return}

 // The encoder slot has been released. A slow TV connection should only
 // delay delivery to that viewer, not future segment encodes.
 controller:=http.NewResponseController(w)
 if controller.SetWriteDeadline(time.Now().Add(30*time.Second))==nil{
  defer controller.SetWriteDeadline(time.Time{})
 }
 w.Header().Set("Content-Type","video/mp2t")
 w.Header().Set("Cache-Control","private, max-age=60")
 // Range validators must describe the generated bytes, since encoder
 // settings can change when the server's available resources change.
 w.Header().Set("ETag",a.playback.segmentETag(data))
 http.ServeContent(w,r,raw+".ts",time.Time{},bytes.NewReader(data))
}

// Keep common film and PAL cadences instead of encoding repeated frames.
// Integer rates divide the segment timeline exactly, including NTSC film
// rounded to 24 fps. FFmpeg reconciles PTS without changing playback speed.
func hlsFrameRate(rate string)string{
 fps:=playbackRate(rate)
 if fps>=24000.0/1001 && fps<=24{return "24"}
 if fps==25{return "25"}
 return "30"
}

func (a *application) encodeHLSSegment(parent context.Context,source *os.File,playback *hlsPlayback,index int)([]byte,int,error){
 if data:=a.playback.cachedSegment(playback,index);data!=nil{return data,200,nil}
 if playback.cuts!=nil{return a.copySegment(parent,source,playback,index)}
 ctx,cancel:=context.WithTimeout(parent,40*time.Second)
 defer cancel()
 plan,release,err:=a.playback.acquireEngine(ctx,playback.height)
 if err!=nil{return nil,503,err}
 defer release()
 if ctx.Err()!=nil{return nil,503,errors.New("The media converter is busy.")}
 // A concurrent request may have finished this segment while we waited.
 if data:=a.playback.cachedSegment(playback,index);data!=nil{return data,200,nil}
 ffmpeg,err:=mediatools.Resolve(a.dataDir,"ffmpeg")
 if err!=nil{return nil,503,errors.New("Built-in video conversion is unavailable.")}
 input:=[]string{"-nostdin","-v","error","-xerror","-threads",strconv.Itoa(min(2,plan.Threads))}
 start:=strconv.Itoa(index*hlsSegmentSeconds)
 args:=[]string{"-map","0:v:0","-sn","-dn",
  "-t",strconv.FormatFloat(playback.segmentDuration(index),'f',6,64),"-r",hlsFrameRate(playback.frameRate)}
 args=streamVideoArgs(args,plan.Threads,playback.quality)
 audioRate:="160k"
 if playback.quality==360 || playback.quality==480{audioRate="96k"}
 if playback.quality==240{audioRate="64k"}
 args=streamAudioArgs(args,playback.audio,0,false,audioRate)
 if playback.audio!=nil{args=append(args,"-ar","48000")}
 args=append(args,"-muxdelay","0","-muxpreload","0","-f","mpegts","pipe:1")
 var result []byte
 if playback.seekAtCue(ctx,source,index){
  // Seek inside the indexed GOP, then trim on the original timeline.
  // This avoids decoding the previous GOP just for B-frame preroll.
  fast:=append(input,"-noaccurate_seek","-copyts","-start_at_zero","-ss",start+".250","-i","/proc/self/fd/3","-ss",start)
  result,err=encodeEngineSegment(ctx,ffmpeg,source,append(fast,args...))
 }
 if result==nil && ctx.Err()==nil{
  normal:=append(input,"-ss",start,"-i","/proc/self/fd/3")
  result,err=encodeEngineSegment(ctx,ffmpeg,source,append(normal,args...))
 }
 if ctx.Err()!=nil{return nil,503,ctx.Err()}
 if err!=nil{return nil,422,err}
 a.playback.rememberSegment(playback,index,result)
 return result,200,nil
}
