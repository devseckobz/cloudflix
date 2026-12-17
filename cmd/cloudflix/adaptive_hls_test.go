package main

import (
 "bytes"
 "compress/gzip"
 "io"
 "net/http"
 "net/http/httptest"
 "net/url"
 "os"
 "os/exec"
 "path/filepath"
 "strings"
 "testing"
 "time"
)

func TestAdaptivePlaybackUnderProbeLoad(t *testing.T){
 ffmpeg,err:=exec.LookPath("ffmpeg")
 if err!=nil{t.Skip("FFmpeg is needed for the playback fixture")}
 e,_,hash:=prewarmFixture(t,true)
 path:=e.torrentFilesLocked(e.entries[hash])[0]
 file:=filepath.Join(e.downloads,filepath.FromSlash(path))
 if err:=os.MkdirAll(filepath.Dir(file),0700);err!=nil{t.Fatal(err)}
 args:=[]string{"-v","error","-f","lavfi","-i","testsrc2=size=640x360:rate=24:duration=6",
  "-f","lavfi","-i","sine=duration=6","-c:v","libx264","-threads","2","-preset","ultrafast","-c:a","aac",file}
 if out,err:=exec.CommandContext(t.Context(),ffmpeg,args...).CombinedOutput();err!=nil{t.Fatalf("%s: %s",err,out)}
 m:=newMKVManager()
 e.playback=m
 a:=&application{engine:e,playback:m,dataDir:t.TempDir()}
 mux:=http.NewServeMux()
 mux.HandleFunc("GET /api/playback/{hash}/audio",a.playbackAudioInfo)
 mux.HandleFunc("GET /api/playback/{hash}/hls.m3u8",a.compatibilityPlaylist)
 mux.HandleFunc("GET /api/playback/{hash}/hls/{session}/{segment}",a.compatibilitySegment)
 get:=func(target string,want int)string{
  t.Helper()
  res:=httptest.NewRecorder()
  mux.ServeHTTP(res,httptest.NewRequestWithContext(t.Context(),"GET",target,nil))
  if res.Code!=want{t.Fatalf("GET %s: %d %.180s",target,res.Code,res.Body.String())}
  return res.Body.String()
 }
 base:="/api/playback/"+hash+"/"
 get(base+"audio?path="+url.QueryEscape(path),200)
 // Quality changes must work without a new probe, even under load.
 for range cap(m.audioProbes){m.audioProbes<-struct{}{}}
 target:=base+"hls.m3u8?path="+url.QueryEscape(path)+"&quality=auto&initial=240&audio=1&start=4.5"
 master:=get(target,200)
 var dataSaver string
 for line:=range strings.SplitSeq(master,"\n"){
  if !strings.HasPrefix(line,"hls.m3u8?"){continue}
  body:=get(base+line,200)
  if strings.Count(body,"#EXTINF:")!=2 || !strings.Contains(body,"TIME-OFFSET=4.500"){t.Fatal("variant timelines differ")}
  if strings.Contains(line,"quality=240"){dataSaver=base+line}
 }
 if dataSaver=="" || len(m.hls)!=4 || len(m.segments)!=0{t.Fatal("expected four unencoded variants")}
 for line:=range strings.SplitSeq(get(dataSaver,200),"\n"){
  if strings.HasSuffix(line,"/1.ts"){get(line,200)}
 }
 if len(m.segments)!=1 || m.segments[0].playback.quality!=240 || m.segments[0].index!=1{t.Fatal("expected one data saver segment after seek")}
 m.probes[0].expires=time.Now().Add(-time.Second)
 get(dataSaver,503)
 m.probes[0].expires=time.Now().Add(time.Minute)
 if err:=os.WriteFile(file,[]byte("replacement"),0600);err!=nil{t.Fatal(err)}
 get(dataSaver,503)
 if err:=os.Remove(file);err!=nil{t.Fatal(err)}
 get(target,404)
 get(dataSaver,404)
 e.cancelPlaybackLocked(e.entries[hash],nil)
 if len(m.probes)!=0{t.Fatal("removed movie retained in probe cache")}
}

func TestAdaptiveHLSVariantURLs(t *testing.T){
 for _,tc:=range []struct{initial,first string}{
  {"240","240"},{"360","360"},{"480","480"},{"720","720"},{"","360"},{"999","360"},
 }{
  path:="The film #1/a & b+?%2F.mkv"
  params:=url.Values{"initial":{tc.initial},"path":{path},"audio":{"2"},"start":{"82.5"},"quality":{"auto"},"other":{"ignored"}}
  body:=string(hlsMaster(params))
  if !strings.HasPrefix(body,"#EXTM3U\n") || strings.Count(body,"#EXT-X-STREAM-INF:BANDWIDTH=")!=4{t.Fatalf("invalid master: %s",body)}
  seen:=map[string]bool{}
  for line:=range strings.SplitSeq(body,"\n"){
   if line=="" || strings.HasPrefix(line,"#"){continue}
   u,err:=url.Parse(line)
   if err!=nil || u.IsAbs() || u.Host!="" || u.Path!="hls.m3u8"{t.Fatalf("invalid variant: %s",line)}
   q:=u.Query()
   quality:=q.Get("quality")
   if len(seen)==0 && quality!=tc.first{t.Fatalf("first variant %s, expected %s",quality,tc.first)}
   if len(q)!=4 || q.Get("path")!=path || q.Get("audio")!="2" || q.Get("start")!="82.5"{t.Fatalf("lost playback parameters: %v",q)}
   seen[quality]=true
  }
  if len(seen)!=4 || !seen["240"] || !seen["360"] || !seen["480"] || !seen["720"]{t.Fatalf("invalid variants: %v",seen)}
 }
}

func TestHLSPlaylistCompression(t *testing.T){
 data:=bytes.Repeat([]byte("#EXTINF:4.000000,\n/api/playback/movie/hls/session/0.ts\n"),1800)
 for _,accept:=range []string{"","gzip;q=0, br","br, gzip"}{
  w:=httptest.NewRecorder()
  r:=httptest.NewRequest("GET","/hls.m3u8",nil)
  r.Header.Set("Accept-Encoding",accept)
  sendPlaylist(w,r,data)
  if w.Header().Get("Vary")!="Accept-Encoding" || w.Header().Get("Cache-Control")!="private, no-store"{t.Fatal("unsafe playlist caching")}
  raw:=w.Body.Bytes()
  if accept=="br, gzip"{
   if w.Header().Get("Content-Encoding")!="gzip" || len(raw)>=len(data){t.Fatal("playlist was not compressed")}
   z,err:=gzip.NewReader(w.Body)
   if err!=nil{t.Fatal(err)}
   raw,err=io.ReadAll(z)
   if err!=nil{t.Fatal(err)}
   if err=z.Close();err!=nil{t.Fatal(err)}
  }else if w.Header().Get("Content-Encoding")!=""{t.Fatal("unexpected compression")}
  if !bytes.Equal(data,raw){t.Fatal("playlist changed in transit")}
 }
}
