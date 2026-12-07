package main

import (
 "encoding/json"
 "net/http"
 "net/http/httptest"
 "net/url"
 "os"
 "os/exec"
 "path/filepath"
 "testing"
)

func TestCompatibilityStreamSeeksPastTheOriginalKeyframe(t *testing.T){
 ffmpeg,err:=exec.LookPath("ffmpeg")
 if err!=nil{t.Skip("system FFmpeg needed to create a two-scene fixture")}
 e,_,hash:=prewarmFixture(t,false)
 path:=e.torrentFilesLocked(e.entries[hash])[0]
 filename:=filepath.Join(e.downloads,filepath.FromSlash(path))
 if err:=os.MkdirAll(filepath.Dir(filename),0700);err!=nil{t.Fatal(err)}
 // Keep both scenes in one GOP so a seek using stream copy would keep the
 // red frames before the requested position.
 args:=[]string{"-nostdin","-v","error","-f","lavfi","-i","color=red:size=64x64:rate=6:duration=5",
  "-f","lavfi","-i","color=blue:size=64x64:rate=6:duration=5","-filter_complex","concat=n=2:v=1:a=0",
  "-c:v","libx264","-g","120","-sc_threshold","0","-pix_fmt","yuv420p",filename}
 if out,err:=exec.CommandContext(t.Context(),ffmpeg,args...).CombinedOutput();err!=nil{t.Fatalf("fixture: %v: %s",err,out)}
 a:=&application{engine:e,dataDir:t.TempDir(),playback:newMKVManager()}
 request:=func(endpoint,query string)*http.Request{
  r:=httptest.NewRequestWithContext(t.Context(),http.MethodGet,"/api/playback/"+hash+"/"+endpoint+"?path="+url.QueryEscape(path)+query,nil)
  r.SetPathValue("hash",hash)
  return r
 }
 info:=httptest.NewRecorder()
 a.playbackAudioInfo(info,request("audio",""))
 var metadata playbackAudio
 if err:=json.Unmarshal(info.Body.Bytes(),&metadata);err!=nil || info.Code!=http.StatusOK || metadata.Duration!=10{
  t.Fatalf("expected the full source duration, got %d %s",info.Code,info.Body)
 }
 for _,position:=range []string{"-1","NaN","10"}{
  rejected:=httptest.NewRecorder()
  a.streamCompatibleMKV(rejected,request("stream","&start="+position))
  if rejected.Code!=http.StatusBadRequest{t.Fatalf("start=%s returned %d",position,rejected.Code)}
 }
 res:=httptest.NewRecorder()
 a.streamCompatibleMKV(res,request("stream","&start=6"))
 if res.Code!=http.StatusOK{t.Fatalf("seek returned %d: %s",res.Code,res.Body)}
 output:=filepath.Join(t.TempDir(),"seek.mp4")
 if err:=os.WriteFile(output,res.Body.Bytes(),0600);err!=nil{t.Fatal(err)}
 pixel,err:=exec.CommandContext(t.Context(),ffmpeg,"-nostdin","-v","error","-i",output,"-vf","scale=1:1",
  "-frames:v","1","-pix_fmt","rgb24","-f","rawvideo","pipe:1").Output()
 if err!=nil || len(pixel)!=3 || pixel[2]<180 || pixel[0]>70{
  t.Fatalf("expected the first seek frame to be blue, got RGB %v (%v)",pixel,err)
 }
}
