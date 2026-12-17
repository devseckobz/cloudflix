package main

import (
 "context"
 "net/http/httptest"
 "os"
 "path/filepath"
 "testing"
 "time"
)

func TestCachedSegmentStillVerifiesMovie(t *testing.T){
 e,_,hash:=prewarmFixture(t,true)
 path:=e.torrentFilesLocked(e.entries[hash])[0]
 file:=filepath.Join(e.downloads,filepath.FromSlash(path))
 if err:=os.MkdirAll(filepath.Dir(file),0700);err!=nil{t.Fatal(err)}
 if err:=os.WriteFile(file,[]byte("source"),0600);err!=nil{t.Fatal(err)}
 info,err:=os.Stat(file)
 if err!=nil{t.Fatal(err)}
 m:=newMKVManager()
 e.playback=m
 a:=&application{engine:e,playback:m}
 p:=&hlsPlayback{hash:hash,path:path,source:info,segments:1}
 id:=m.registerHLS("test",p)
 m.rememberSegment(p,0,[]byte("segment"))
 // A full converter queue should never delay a retry for cached bytes.
 m.slot<-struct{}{}
 get:=func(hash string,want int){
  t.Helper()
  ctx,cancel:=context.WithTimeout(t.Context(),time.Second)
  defer cancel()
  r:=httptest.NewRequestWithContext(ctx,"GET","/",nil)
  r.SetPathValue("hash",hash)
  r.SetPathValue("session",id)
  r.SetPathValue("segment","0.ts")
  r.Header.Set("Range","bytes=1-3")
  w:=httptest.NewRecorder()
  a.compatibilitySegment(w,r)
  if w.Code!=want || want==206 && w.Body.String()!="egm"{t.Fatalf("got %d %q, want %d",w.Code,w.Body.String(),want)}
 }
 get(hash,206)
 get("another-movie",404)
 if err:=os.WriteFile(file,[]byte("different source"),0600);err!=nil{t.Fatal(err)}
 get(hash,404)
 if err:=os.Remove(file);err!=nil{t.Fatal(err)}
 get(hash,404)
 e.cancelPlaybackLocked(e.entries[hash],nil)
 m.rememberSegment(p,0,[]byte("late result"))
 if len(m.hls)!=0 || len(m.segments)!=0{t.Fatal("deleted movie retained in playback cache")}
}

func TestHLSSegmentCacheLimits(t *testing.T){
 m:=newMKVManager()
 p:=&hlsPlayback{}
 m.hls["test"]=p
 for i:=0;i<=hlsCacheEntries;i++{m.rememberSegment(p,i,[]byte{1})}
 if len(m.segments)!=hlsCacheEntries || m.cachedSegment(p,0)!=nil{t.Fatal("oldest entry was not evicted")}
 if m.cachedSegment(&hlsPlayback{},1)!=nil{t.Fatal("segment crossed playback sessions")}
 m.segments[0].expires=time.Now().Add(-time.Second)
 if m.cachedSegment(p,hlsCacheEntries)!=nil{t.Fatal("returned expired entry")}
 m.rememberSegment(p,0,make([]byte,1,hlsCacheBytes))
 if len(m.segments)!=1{t.Fatal("budget must include unused slice capacity")}
 m.rememberSegment(p,0,[]byte("replacement"))
 if len(m.segments)!=1 || string(m.cachedSegment(p,0))!="replacement"{t.Fatal("duplicate entry")}
}
