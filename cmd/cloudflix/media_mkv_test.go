package main

import (
 "net/http"
 "net/http/httptest"
 "net/url"
 "os"
 "path/filepath"
 "testing"
)

func TestStreamVerifiedMKVRanges(t *testing.T){
 e,_,hash:=prewarmFixture(t,true)
 item:=e.entries[hash]
 path:=e.torrentFilesLocked(item)[0]
 original:=filepath.Join(e.downloads,filepath.FromSlash(path))
 if err:=os.MkdirAll(filepath.Dir(original),0700);err!=nil{t.Fatal(err)}
 const fixture="original MKV bytes"
 if err:=os.WriteFile(original,[]byte(fixture),0600);err!=nil{t.Fatal(err)}
 a:=&application{engine:e,playback:newMKVManager()}
 get:=func()*httptest.ResponseRecorder{
  req:=httptest.NewRequest(http.MethodGet,"/api/media/"+hash+"?path="+url.QueryEscape(path),nil)
  req.SetPathValue("hash",hash)
  req.Header.Set("Range","bytes=2-7")
  res:=httptest.NewRecorder()
  a.streamMedia(res,req)
  return res
 }
 item.validated=false
 if res:=get();res.Code!=http.StatusNotFound{t.Fatalf("unverified source returned %d",res.Code)}
 item.validated=true
 res:=get()
 if res.Code!=http.StatusPartialContent || res.Body.String()!=fixture[2:8]{
  t.Fatalf("original MKV range returned %d with body %q",res.Code,res.Body.String())
 }
 if res.Header().Get("Content-Type")!="video/x-matroska" || res.Header().Get("Content-Disposition")!="inline"{
  t.Fatalf("original MKV streaming headers %v",res.Header())
 }
 if len(a.playback.jobs)!=0{t.Fatal("streaming the original started a conversion")}
}
