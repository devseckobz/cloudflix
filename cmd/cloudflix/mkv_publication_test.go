package main

import (
 "encoding/json"
 "net/http"
 "net/http/httptest"
 "net/url"
 "os"
 "path/filepath"
 "testing"
)

func TestMKVPlaybackURLsSurviveLibraryPublication(t *testing.T){
 e,_,hash:=prewarmFixture(t,true)
 e.libraryDir=t.TempDir()
 a:=&application{engine:e,playback:newMKVManager()}
 item:=e.entries[hash]
 path:=e.torrentFilesLocked(item)[0]
 key:=mkvKey(hash,path)
 source:=filepath.Join(e.downloads,filepath.FromSlash(path))
 if err:=os.MkdirAll(filepath.Dir(source),0700);err!=nil{t.Fatal(err)}
 write:=func(path,data string){
  t.Helper()
  if err:=os.WriteFile(path,[]byte(data),0600);err!=nil{t.Fatal(err)}
 }
 write(source,"source")
 info,err:=os.Stat(source)
 if err!=nil{t.Fatal(err)}
 const video="fake mp4 payload"
 const captions="WEBVTT\n\n00:00:00.000 --> 00:00:02.000\nTest\n"
 prepared:=preparedLibraryFile{
  Source:libraryOriginal{Path:path,Size:info.Size(),Modified:info.ModTime().UnixNano()},
  Tracks:[]mkvTrack{{Index:2,Language:"en",Label:"English"}},
 }
 manifest,err:=json.Marshal(prepared)
 if err!=nil{t.Fatal(err)}
 write(filepath.Join(e.libraryDir,key+".mp4"),video)
 write(filepath.Join(e.libraryDir,key+".2.vtt"),captions)
 write(filepath.Join(e.libraryDir,key+".json"),string(manifest))
 query:="?path="+url.QueryEscape(path)
 get:=func(target,rangeHeader string,handler http.HandlerFunc)*httptest.ResponseRecorder{
  t.Helper()
  request:=httptest.NewRequest(http.MethodGet,target,nil)
  request.SetPathValue("hash",hash)
  if rangeHeader!=""{request.Header.Set("Range",rangeHeader)}
  result:=httptest.NewRecorder()
  handler(result,request)
  return result
 }
 status:=func()mkvResult{
  t.Helper()
  res:=get("/status"+query,"",a.mkvStatus)
  var playback mkvResult
  if err:=json.Unmarshal(res.Body.Bytes(),&playback);err!=nil || res.Code!=http.StatusOK || playback.State!="ready" || len(playback.Subtitles)!=1{
   t.Fatalf("status %d: %s (%v)",res.Code,res.Body,err)
  }
  return playback
 }
 before:=status()
 movie:=e.preparedLibraryLocked(item)
 if movie==nil{t.Fatal("verified fixture could not be published")}
 movie.Originals=nil
 item.library=movie
 item.torrent=nil
 if err:=os.Remove(source);err!=nil{t.Fatal(err)}
 after:=status()
 if before.VideoURL!=after.VideoURL || before.Subtitles[0]!=after.Subtitles[0]{t.Fatal("publication changed the playback URLs")}
 if prepared,err:=a.startPrepare(hash,path,"");err!=nil || prepared.State!="ready"{t.Fatalf("prepare after publication: %+v, %v",prepared,err)}
 serveVideo:=func(w http.ResponseWriter,r *http.Request){a.serveMKVCache(w,r,false)}
 if result:=get(before.VideoURL,"bytes=5-7",serveVideo);result.Code!=http.StatusPartialContent || result.Body.String()!=video[5:8]{
  t.Fatalf("video range %d: %s",result.Code,result.Body)
 }
 serveSubtitle:=func(w http.ResponseWriter,r *http.Request){a.serveMKVCache(w,r,true)}
 if result:=get(before.Subtitles[0].URL,"",serveSubtitle);result.Code!=http.StatusOK || result.Body.String()!=captions{
  t.Fatalf("subtitle %d: %s",result.Code,result.Body)
 }
 if result:=get("/status?path=unowned.mkv","",a.mkvStatus);result.Code!=http.StatusNotFound{
  t.Fatalf("unowned path returned %d",result.Code)
 }
 item.library=&libraryMovie{}
 if result:=get(before.VideoURL,"",serveVideo);result.Code!=http.StatusNotFound{
  t.Fatalf("uncatalogued output was served: %d %s",result.Code,result.Body)
 }
}
