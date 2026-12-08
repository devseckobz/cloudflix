package main

import (
 "io"
 "net/http"
 "net/http/httptest"
 "net/url"
 "os"
 "os/exec"
 "path/filepath"
 "strings"
 "testing"
)

func TestHLSSegmentCopyHonorsOutputLimit(t *testing.T){
 var buffer hlsSegmentBuffer
 // A limited reader drives io.Copy's destination fast path when present.
 input:=io.LimitReader(strings.NewReader(strings.Repeat("x",hlsSegmentLimit+1)),hlsSegmentLimit+1)
 if written,err:=io.Copy(&buffer,input);err==nil||written>hlsSegmentLimit{
  t.Fatalf("segment exceeded its output cap: %d bytes (%v)",written,err)
 }
}

type hlsWriteProbe struct{
 *httptest.ResponseRecorder
 beforeWrite func()
}

func (probe hlsWriteProbe)Write(data []byte)(int,error){
 probe.beforeWrite()
 return probe.ResponseRecorder.Write(data)
}

func TestCompatibilityPlaylistGeneratesRequestedSegmentOnly(t *testing.T){
 ffmpeg,err:=exec.LookPath("ffmpeg")
 if err!=nil{t.Skip("system FFmpeg is needed to generate a HEVC fixture")}
 ffprobe,err:=exec.LookPath("ffprobe")
 if err!=nil{t.Skip("system ffprobe is needed to inspect transport streams")}
 e,_,hash:=prewarmFixture(t,true)
 e.libraryDir=t.TempDir()
 path:=e.torrentFilesLocked(e.entries[hash])[0]
 original:=filepath.Join(e.downloads,filepath.FromSlash(path))
 if err:=os.MkdirAll(filepath.Dir(original),0700);err!=nil{t.Fatal(err)}
 args:=[]string{"-nostdin","-v","error","-f","lavfi","-i","color=size=64x64:rate=10:duration=10",
  "-f","lavfi","-i","sine=frequency=440:duration=12","-c:v","libx265","-pix_fmt","yuv420p10le",
  "-x265-params","pools=1:frame-threads=1:log-level=error","-c:a","ac3","-ac","6",original}
 if out,err:=exec.CommandContext(t.Context(),ffmpeg,args...).CombinedOutput();err!=nil{t.Fatalf("fixture: %v: %s",err,out)}
 a:=&application{engine:e,dataDir:t.TempDir(),playback:newMKVManager()}
 mux:=http.NewServeMux()
 mux.HandleFunc("GET /api/playback/{hash}/hls.m3u8",a.compatibilityPlaylist)
 mux.HandleFunc("GET /api/playback/{hash}/hls/{session}/{segment}",a.compatibilitySegment)
 get:=func(method,path string)*httptest.ResponseRecorder{
  t.Helper()
  res:=httptest.NewRecorder()
  mux.ServeHTTP(res,httptest.NewRequestWithContext(t.Context(),method,path,nil))
  return res
 }
 manifestURL:="/api/playback/"+hash+"/hls.m3u8?path="+url.QueryEscape(path)+"&start=8&audio=1"
 // The playlist is ready even if another encoder holds the only slot.
 a.playback.slot<-struct{}{}
 manifest:=get(http.MethodGet,manifestURL)
 <-a.playback.slot
 if manifest.Code!=http.StatusOK||manifest.Header().Get("Content-Type")!="application/vnd.apple.mpegurl"{
  t.Fatalf("playlist returned %d %s",manifest.Code,manifest.Body)
 }
 playlist:=manifest.Body.String()
 if repeated:=get(http.MethodGet,manifestURL);repeated.Code!=http.StatusOK||repeated.Body.String()!=playlist{
  t.Fatalf("reloading the VOD playlist changed its segment URLs: %s",repeated.Body)
 }
 if !strings.Contains(playlist,"#EXT-X-PLAYLIST-TYPE:VOD")||!strings.Contains(playlist,"TIME-OFFSET=8.000")||!strings.Contains(playlist,"#EXTINF:2.000000,"){
  t.Fatalf("playlist does not describe the full video duration: %s",playlist)
 }
 var segments []string
 for _,line:=range strings.Split(playlist,"\n"){
  if strings.HasPrefix(line,"/api/"){segments=append(segments,line)}
 }
 if len(segments)!=3{t.Fatalf("expected three segments, got %q",segments)}
 // A seek can request the tail before any preceding segment is generated.
 segment:=httptest.NewRecorder()
 mux.ServeHTTP(hlsWriteProbe{segment,func(){
  if len(a.playback.slot)!=0{t.Fatal("writing segment while holding the encoder slot")}
 }},httptest.NewRequestWithContext(t.Context(),http.MethodGet,segments[2],nil))
 if segment.Code!=http.StatusOK||segment.Header().Get("Content-Type")!="video/mp2t"||segment.Body.Len()%188!=0{
  t.Fatalf("unexpected segment response: %d (%d bytes)",segment.Code,segment.Body.Len())
 }
 filename:=filepath.Join(t.TempDir(),"seek.ts")
 if err:=os.WriteFile(filename,segment.Body.Bytes(),0600);err!=nil{t.Fatal(err)}
 out,err:=exec.CommandContext(t.Context(),ffprobe,"-v","error","-show_entries","stream=codec_name,channels","-of","compact",filename).CombinedOutput()
 if err!=nil||!strings.Contains(string(out),"codec_name=h264")||!strings.Contains(string(out),"codec_name=aac|channels=2"){
  t.Fatalf("unexpected segment codecs: %v: %s",err,out)
 }
 rangeRequest:=httptest.NewRequestWithContext(t.Context(),http.MethodGet,segments[2],nil)
 rangeRequest.Header.Set("Range","bytes=0-187")
 partial:=httptest.NewRecorder()
 mux.ServeHTTP(partial,rangeRequest)
 if partial.Code!=http.StatusPartialContent||partial.Body.Len()!=188||!strings.HasPrefix(partial.Header().Get("Content-Range"),"bytes 0-187/"){
  t.Fatalf("unexpected segment range response: %d (%d bytes) %v",partial.Code,partial.Body.Len(),partial.Header())
 }
 if partial.Header().Get("ETag")==""{t.Fatal("segment range is missing a representation validator")}
 rangeRequest=httptest.NewRequestWithContext(t.Context(),http.MethodGet,segments[2],nil)
 rangeRequest.Header.Set("Range","bytes=0-187")
 rangeRequest.Header.Set("If-Range",`"old-segment"`)
 fresh:=httptest.NewRecorder()
 mux.ServeHTTP(fresh,rangeRequest)
 if fresh.Code!=http.StatusOK||fresh.Body.Len()<=188{t.Fatalf("stale validator returned a partial segment: %d",fresh.Code)}
 if count:=len(a.playback.jobs);count!=0{t.Fatalf("segment started %d full conversions",count)}
 if files,err:=os.ReadDir(e.libraryDir);err!=nil||len(files)!=0{t.Fatalf("segment wrote to the library: %v (%v)",files,err)}
 if err:=os.Remove(original);err!=nil{t.Fatal(err)}
 if result:=get(http.MethodGet,segments[0]);result.Code!=http.StatusNotFound{t.Fatalf("deleted video served a segment: %d",result.Code)}
}
