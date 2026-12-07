package main

import (
 "encoding/binary"
 "encoding/json"
 "net/http"
 "net/http/httptest"
 "net/url"
 "os"
 "os/exec"
 "path/filepath"
 "testing"

 "github.com/devseckobz/cloudflix/internal/mediatools"
)

func writeDualAudioFixture(t *testing.T,path string)string{
 t.Helper()
 ffmpeg,err:=exec.LookPath("ffmpeg")
 if err!=nil{t.Skip("system FFmpeg needed to create an E-AC-3 fixture")}
 if err:=os.MkdirAll(filepath.Dir(path),0700);err!=nil{t.Fatal(err)}
 args:=[]string{"-nostdin","-v","error","-f","lavfi","-i","color=size=64x64:rate=10",
  "-f","lavfi","-i","sine=frequency=440:sample_rate=48000","-f","lavfi","-i","sine=frequency=880:sample_rate=48000",
  "-t","2","-map","0:v","-map","1:a","-map","2:a","-c:v","libx264","-pix_fmt","yuv420p",
  "-c:a:0","aac","-c:a:1","eac3","-ac:a:1","6","-disposition:a:0","0","-disposition:a:1","default",
  "-metadata:s:a:0","language=eng","-metadata:s:a:0","title=Dub","-metadata:s:a:1","language=jpn",path}
 if out,err:=exec.CommandContext(t.Context(),ffmpeg,args...).CombinedOutput();err!=nil{t.Fatalf("fixture: %v: %s",err,out)}
 return ffmpeg
}

func TestPlaybackAudioListsAndSwitchesTracks(t *testing.T){
 e,_,hash:=prewarmFixture(t,true)
 path:=e.torrentFilesLocked(e.entries[hash])[0]
 ffmpeg:=writeDualAudioFixture(t,filepath.Join(e.downloads,filepath.FromSlash(path)))
 a:=&application{engine:e,dataDir:t.TempDir(),playback:newMKVManager()}
 request:=func(endpoint,query string)*http.Request{
  r:=httptest.NewRequestWithContext(t.Context(),http.MethodGet,"/api/playback/"+hash+"/"+endpoint+"?path="+url.QueryEscape(path)+query,nil)
  r.SetPathValue("hash",hash)
  return r
 }
 res:=httptest.NewRecorder()
 a.playbackAudioInfo(res,request("audio",""))
 var info playbackAudio
 if err:=json.Unmarshal(res.Body.Bytes(),&info);err!=nil||res.Code!=http.StatusOK||len(info.Tracks)!=2{
  t.Fatalf("unexpected audio info: %d %s",res.Code,res.Body)
 }
 first,second:=info.Tracks[0],info.Tracks[1]
 if first.Index!=1||first.Language!="en"||first.Title!="Dub"||first.Default||second.Index!=2||second.Language!="ja"||!second.Default||second.Channels!=6{
  t.Fatalf("incorrect track order or tags: %+v",info.Tracks)
 }
 for _,query:=range []string{"&audio=-1","&audio=0","&audio=99"}{
  rejected:=httptest.NewRecorder()
  a.streamCompatibleMKV(rejected,request("stream",query))
  if rejected.Code!=http.StatusBadRequest{t.Fatalf("invalid selection was accepted: %s (%d)",query,rejected.Code)}
 }
 frequency:=func(query string)int{
  t.Helper()
  output:=httptest.NewRecorder()
  a.streamCompatibleMKV(output,request("stream",query))
  if output.Code!=http.StatusOK{t.Fatalf("stream failed: %d %s",output.Code,output.Body)}
  path:=filepath.Join(t.TempDir(),"stream.mp4")
  if err:=os.WriteFile(path,output.Body.Bytes(),0600);err!=nil{t.Fatal(err)}
  samples,err:=exec.CommandContext(t.Context(),ffmpeg,"-v","error","-ss","0.2","-i",path,"-t","0.5","-ac","1","-vn","-f","s16le","pipe:1").Output()
  if err!=nil||len(samples)<10000{t.Fatalf("decode failed: %v (%d bytes)",err,len(samples))}
  crossings:=0
  for i:=2;i+1<len(samples);i+=2{
   start:=int16(binary.LittleEndian.Uint16(samples[i-2:]))
   end:=int16(binary.LittleEndian.Uint16(samples[i:]))
   if start<=0&&end>0{crossings++}
  }
  return crossings*2
 }
 if got:=frequency("");got<860||got>900{t.Fatalf("default audio was %d Hz, want 880 Hz",got)}
 if got:=frequency("&start=0.5&audio=1");got<420||got>460{t.Fatalf("selected audio was %d Hz, want 440 Hz",got)}
}

func TestPermanentMKVRetainsDualAudio(t *testing.T){
 e,_,hash:=prewarmFixture(t,true)
 e.libraryDir=t.TempDir()
 e.entries[hash].paused=true
 path:=e.torrentFilesLocked(e.entries[hash])[0]
 filename:=filepath.Join(e.downloads,filepath.FromSlash(path))
 writeDualAudioFixture(t,filename)
 a:=&application{engine:e,dataDir:t.TempDir(),playback:newMKVManager()}
 source,err:=os.Open(filename)
 if err!=nil{t.Fatal(err)}
 key:=mkvKey(hash,path)
 job:=&mkvJob{state:"queued"}
 a.convertMKV(source,hash,path,key,job)
 if job.state!="ready"{t.Fatalf("conversion failed: %+v",job)}
 ffprobe,err:=mediatools.Resolve(a.dataDir,"ffprobe")
 if err!=nil{t.Fatal(err)}
 output,err:=os.Open(filepath.Join(e.libraryDir,key+".mp4"))
 if err!=nil{t.Fatal(err)}
 defer output.Close()
 parsed,err:=probeVideo(t.Context(),ffprobe,output)
 tracks:=parsed.audioStreams()
 if err!=nil||len(tracks)!=2||mkvLanguage(tracks[0].Tags.Language)!="en"||tracks[0].audioTitle()!="Dub"||mkvLanguage(parsed.defaultAudio().Tags.Language)!="ja"{
  t.Fatalf("conversion lost audio tracks or metadata: %+v (%v)",parsed,err)
 }
}
