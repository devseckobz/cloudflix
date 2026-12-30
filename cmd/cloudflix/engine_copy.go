package main

import (
 "bytes"
 "context"
 "errors"
 "fmt"
 "math"
 "net/http"
 "os"
 "strconv"
 "strings"
 "time"

 "github.com/devseckobz/cloudflix/internal/mediatools"
)

// Keep original H.264 and either copy browser-compatible stereo AAC or
// convert only the selected audio stream. Never advertise lower bitrates on
// this playlist. Bandwidth recovery goes to the adaptive encoder.
func (a *application) copyPlaylist(w http.ResponseWriter,r *http.Request){
 if !allowHLSRequest(w,r){return}
 if a.playback==nil{fail(w,503,"The media converter is unavailable.");return}
 q:=r.URL.Query()
 hash,path:=r.PathValue("hash"),q.Get("path")
 source,err:=a.verifiedVideoSource(hash,path)
 if err!=nil{fail(w,404,err.Error());return}
 defer source.Close()
 stat,err:=source.Stat()
 if err!=nil || stat.Size()>maxMKVFileSize{fail(w,422,"The video exceeds the streaming limit.");return}
 parsed,ok:=a.inspectPlayback(w,r,source,stat,3*time.Second)
 if !ok{return}
 video:=parsed.firstVideo()
 duration:=parsed.videoDuration()
 if video==nil || !video.browserH264() || !(duration>0 && duration<=86400){
  fail(w,422,"This video needs adaptive playback.")
  return
 }
 audio:=parsed.defaultAudio()
 if raw:=q.Get("audio");raw!=""{
  index,err:=strconv.Atoi(raw)
  if err!=nil{fail(w,400,"Invalid audio track.");return}
  audio=parsed.audioByIndex(index)
  if audio==nil{fail(w,400,"Audio track is unavailable for this file.");return}
 }
 start:=0.0
 if raw:=q.Get("start");raw!=""{
  start,err=strconv.ParseFloat(raw,64)
  if err!=nil || !(start>=0 && start<duration){fail(w,400,"Invalid playback position.");return}
 }
 playback:=&hlsPlayback{hash:hash,path:path,source:stat,duration:duration,audio:audio,height:video.Height,quality:-1}
 id,status,err:=a.playback.prepareCopy(r.Context(),source,playback,r.Method==http.MethodHead)
 if err==errPlaylistBusy{playlistBusy(w);return}
 if err!=nil{fail(w,status,err.Error());return}
 if r.Method==http.MethodHead{sendPlaylist(w,r,nil);return}
 cuts:=playback.cuts
 var playlist bytes.Buffer
 target:=1
 for i:=0;i<playback.segments;i++{target=max(target,int(math.Ceil(cuts[i+1]-cuts[i])))}
 fmt.Fprintf(&playlist,"#EXTM3U\n#EXT-X-VERSION:3\n#EXT-X-TARGETDURATION:%d\n#EXT-X-MEDIA-SEQUENCE:0\n#EXT-X-PLAYLIST-TYPE:VOD\n#EXT-X-INDEPENDENT-SEGMENTS\n",target)
 if start>0{fmt.Fprintf(&playlist,"#EXT-X-START:TIME-OFFSET=%.3f,PRECISE=YES\n",start)}
 for i:=0;i<playback.segments;i++{
  if i>0{playlist.WriteString("#EXT-X-DISCONTINUITY\n")}
  fmt.Fprintf(&playlist,"#EXTINF:%.6f,\n/api/playback/%s/hls/%s/%d.ts\n",cuts[i+1]-cuts[i],hash,id,i)
 }
 playlist.WriteString("#EXT-X-ENDLIST\n")
 sendPlaylist(w,r,playlist.Bytes())
}

func (m *mkvManager) prepareCopy(parent context.Context,source *os.File,p *hlsPlayback,head bool)(string,int,error){
 p.cuts=m.cachedCuts(p.hash,p.path,p.source)
 if p.cuts==nil{
  ctx,cancel:=context.WithTimeout(parent,2*time.Second)
  defer cancel()
  release,err:=m.acquireCopy(ctx)
  if err!=nil{return "",503,errors.New("Video indexing is busy.")}
  defer release()
  // A viewer ahead of us may have indexed this revision while we queued.
  // Publish our index before releasing capacity to the next viewer.
  p.cuts=m.cachedCuts(p.hash,p.path,p.source)
  if p.cuts==nil{p.cuts=copyCuts(ctx,source,p.source.Size(),p.path,p.duration)}
  if len(p.cuts)<2 || ctx.Err()!=nil{return "",422,errors.New("This video needs adaptive playback.")}
 }
 if head{return "",200,nil}
 id,err:=randomToken()
 if err!=nil{return "",500,errors.New("Unable to open a playback playlist.")}
 p.segments=len(p.cuts)-1
 id=m.registerHLS(id,p)
 if id==""{return "",503,errPlaylistBusy}
 return id,200,nil
}

func (m *mkvManager) cachedCuts(hash,path string,stat os.FileInfo)[]float64{
 m.mu.Lock()
 defer m.mu.Unlock()
 for _,p:=range m.hls{
  if p.hash==hash && p.path==path && p.cuts!=nil && sameRevision(p.source,stat){return p.cuts}
 }
 return nil
}

func (a *application) copySegment(parent context.Context,source *os.File,p *hlsPlayback,index int)([]byte,int,error){
 ctx,cancel:=context.WithTimeout(parent,15*time.Second)
 defer cancel()
 release,err:=a.playback.acquireCopy(ctx)
 if err!=nil{return nil,503,err}
 defer release()
 if data:=a.playback.cachedSegment(p,index);data!=nil{return data,200,nil}
 ffmpeg,err:=mediatools.Resolve(a.dataDir,"ffmpeg")
 if err!=nil{return nil,503,errors.New("Built-in video conversion is unavailable.")}
 start,end:=p.cuts[index],p.cuts[index+1]
 seconds:=func(t float64)string{return strconv.FormatFloat(t,'f',6,64)}
 // Preserve source timestamps. A Matroska seek can return packets from the
 // preceding GOP. MP4 with B frames can deliver the next GOP before -to.
 // Trim on actual presentation times and retain a second for negative DTS.
 // Matroska seeks can back up a full GOP before a cue. Ask for the
 // containing cluster and keep its audio preroll for packet-level trimming.
 // Retry the conservative seek if the muxer misses either track's start.
 if start>0 && end-start>=0.5 && strings.HasSuffix(strings.ToLower(p.path),".mkv"){
  data,status,err:=a.muxCopy(ctx,source,p,index,ffmpeg,[]string{"-noaccurate_seek","-ss",seconds(start+0.25)})
  if err==nil || ctx.Err()!=nil{return data,status,err}
 }
 return a.muxCopy(ctx,source,p,index,ffmpeg,[]string{"-ss",seconds(max(0,start-0.08))})
}

func (a *application) muxCopy(ctx context.Context,source *os.File,p *hlsPlayback,index int,ffmpeg string,seek []string)([]byte,int,error){
 start,end:=p.cuts[index],p.cuts[index+1]
 args:=append([]string{"-nostdin","-v","error","-xerror","-threads","1"},seek...)
 args=append(args,"-copyts","-i","/proc/self/fd/3","-map","0:v:0","-sn","-dn","-to",strconv.FormatFloat(end+0.02,'f',6,64),"-c:v","copy")
 args=compatibilityAudioArgs(args,p.audio,0,true)
 args=append(args,"-muxdelay","0","-muxpreload","0","-output_ts_offset","1","-avoid_negative_ts","disabled",
  "-mpegts_copyts","1","-f","mpegts","pipe:1")
 cmd,err:=mkvCommand(ctx,ffmpeg,source,args...)
 if err!=nil{return nil,422,err}
 out:=copyTransport{start:int64(math.Round((start+1)*90000)),end:int64(math.Round((end+1)*90000))}
 // Estimate from the file's average byte rate plus transport overhead.
 // Bound speculative allocation even for long GOPs or oversized inputs.
 if p.duration>0{
  estimate:=float64(p.source.Size())*(end-start)/p.duration
  out.data.Grow(int(min(2<<20,estimate*1.125)))
 }
 cmd.Stdout=&out
 if err=cmd.Run();err!=nil || out.n!=0 || !out.started[0] || p.audio!=nil && !out.started[1]{
  return nil,422,errors.New("The original video cannot be streamed at this position.")
 }
 data:=out.data.Bytes()
 a.playback.rememberSegment(p,index,data)
 return data,200,nil
}

const tsSize=188
var errTransport=errors.New("Invalid video segment")

// Only parse the fixed MPEG-TS layout generated by the bundled muxer.
// Each video frame and (with zero mux delay) each AAC unit starts a PES.
// Keep stream headers, dropping complete units outside the requested GOPs.
type copyTransport struct{
 data bytes.Buffer
 packet [tsSize]byte
 n int
 start,end int64
 keep,started [2]bool
}

func (t *copyTransport)Write(p []byte)(int,error){
 written:=len(p)
 for len(p)>0{
  if t.n==0 && len(p)>=tsSize{
   if err:=t.consume(p[:tsSize]);err!=nil{return 0,err}
   p=p[tsSize:]
   continue
  }
  count:=copy(t.packet[t.n:],p)
  p=p[count:]
  t.n+=count
  if t.n<tsSize{break}
  t.n=0
  if err:=t.consume(t.packet[:]);err!=nil{return 0,err}
 }
 return written,nil
}

func (t *copyTransport)consume(b []byte)error{
 if b[0]!=0x47{return errTransport}
 pid:=int(b[1]&31)<<8|int(b[2])
 if pid==256 || pid==257{
  track:=pid-256
  if b[1]&0x40!=0{
   offset:=4
   if b[3]&0x20!=0{offset+=1+int(b[4])}
   if offset+14>len(b) || b[offset]!=0 || b[offset+1]!=0 || b[offset+2]!=1 || b[offset+7]&0x80==0{return errTransport}
   p:=b[offset+9:]
   pts:=int64(p[0]&14)<<29|int64(p[1])<<22|int64(p[2]>>1)<<15|int64(p[3])<<7|int64(p[4]>>1)
   t.keep[track]=pts>=t.start-90 && pts<t.end-90
   if t.keep[track] && !t.started[track]{
    if pts-t.start>4500{return errTransport}
    if track==0 && (offset<6 || b[5]&0x40==0){return errTransport}
    t.started[track]=true
   }
  }
  if !t.keep[track]{return nil}
 }
 if t.data.Len()+len(b)>12<<20{return errTransport}
 _,err:=t.data.Write(b)
 return err
}
