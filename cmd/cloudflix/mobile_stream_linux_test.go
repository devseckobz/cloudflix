package main

import (
 "net/http/httptest"
 "os"
 "strings"
 "testing"
)

func TestStreamQualityIsPartOfSession(t *testing.T){
 file,err:=os.Stat("mobile_stream_linux_test.go")
 if err!=nil{t.Fatal(err)}
 m:=newMKVManager()
 for _,tc:=range []struct{id string;quality int;want string}{
  {"a",720,"a"},{"b",360,"b"},{"c",480,"c"},{"d",360,"b"},
 }{
  id:=m.registerHLS(tc.id,&hlsPlayback{hash:testMovieHash,path:"film.mp4",source:file,quality:tc.quality})
  if id!=tc.want{t.Errorf("quality %d got session %s",tc.quality,id)}
 }
 a:=&application{playback:m}
 w:=httptest.NewRecorder()
 a.compatibilityPlaylist(w,httptest.NewRequest("GET","/hls.m3u8?quality=1080",nil))
 if w.Code!=400{t.Fatalf("invalid quality: got %d",w.Code)}
}

func TestStreamQualityBounds(t *testing.T){
 for _,tc:=range []struct{quality int;scale,rate string}{
  {720,"min(1280,iw)","3M"},{480,"min(854,iw)","1050k"},{360,"min(640,iw)","520k"},
 }{
  args:=strings.Join(streamVideoArgs(nil,2,tc.quality)," ")
  if !strings.Contains(args,tc.scale)||!strings.Contains(args,"-maxrate "+tc.rate+" -bufsize "+tc.rate){t.Errorf("bad %dp arguments: %s",tc.quality,args)}
 }
}
