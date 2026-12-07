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

func TestCompatibilityUsesAudibleDefaultTrack(t *testing.T){
 systemFFmpeg,err:=exec.LookPath("ffmpeg")
 if err!=nil{t.Skip("system FFmpeg needed to create an E-AC-3 fixture")}
 e,_,hash:=prewarmFixture(t,false)
 path:=e.torrentFilesLocked(e.entries[hash])[0]
 filename:=filepath.Join(e.downloads,filepath.FromSlash(path))
 if err:=os.MkdirAll(filepath.Dir(filename),0700);err!=nil{t.Fatal(err)}
 args:=[]string{"-nostdin","-v","error","-f","lavfi","-i","color=size=64x64:rate=10",
  "-f","lavfi","-i","anullsrc=r=48000:cl=stereo","-f","lavfi","-i","sine=frequency=440:sample_rate=48000",
  "-t","2","-map","0:v","-map","1:a","-map","2:a","-c:v","libx264","-pix_fmt","yuv420p",
  "-c:a:0","aac","-c:a:1","eac3","-disposition:a:0","0","-disposition:a:1","default",filename}
 if out,err:=exec.CommandContext(t.Context(),systemFFmpeg,args...).CombinedOutput();err!=nil{t.Fatalf("fixture: %v: %s",err,out)}

 a:=&application{engine:e,dataDir:t.TempDir(),playback:newMKVManager()}
 ffprobe,err:=mediatools.Resolve(a.dataDir,"ffprobe")
 if err!=nil{t.Fatal(err)}
 request:=func(endpoint string)*http.Request{
  r:=httptest.NewRequestWithContext(t.Context(),http.MethodGet,"/api/playback/"+hash+"/"+endpoint+"?path="+url.QueryEscape(path),nil)
  r.SetPathValue("hash",hash)
  return r
 }
 info:=httptest.NewRecorder()
 a.playbackAudioInfo(info,request("audio"))
 var audio playbackAudio
 if err:=json.Unmarshal(info.Body.Bytes(),&audio);err!=nil || info.Code!=http.StatusOK || !audio.Present || !audio.NeedsCompatibility{
  t.Fatalf("expected the default E-AC-3 track to trigger compatibility, got %d %s",info.Code,info.Body)
 }

 res:=httptest.NewRecorder()
 a.streamCompatibleMKV(res,request("stream"))
 if res.Code!=http.StatusOK{t.Fatalf("stream failed: %d %s",res.Code,res.Body)}
 outputPath:=filepath.Join(t.TempDir(),"compatibility.mp4")
 if err:=os.WriteFile(outputPath,res.Body.Bytes(),0600);err!=nil{t.Fatal(err)}
 output,err:=os.Open(outputPath)
 if err!=nil{t.Fatal(err)}
 defer output.Close()
 parsed,err:=probeVideo(t.Context(),ffprobe,output)
 converted:=parsed.defaultAudio()
 if err!=nil || converted==nil || converted.CodecName!="aac" || converted.Profile!="LC" || converted.Channels!=2{
  t.Fatalf("stream audio is not stereo AAC-LC: %+v (%v)",converted,err)
 }
 decoded,err:=exec.CommandContext(t.Context(),systemFFmpeg,"-nostdin","-v","error","-i",outputPath,"-vn","-f","s16le","pipe:1").Output()
 if err!=nil{t.Fatal(err)}
 for i:=0;i+1<len(decoded);i+=2{
  if sample:=int16(binary.LittleEndian.Uint16(decoded[i:]));sample>1024 || sample < -1024{return}
 }
 t.Fatal("stream selected the silent alternate track")
}

func TestPlaybackAudioInfoKeepsNativeAudioAndIdentifiesAbsentTracks(t *testing.T){
 if got:=audioForPlayback(nil);got.Present||got.NeedsCompatibility{t.Fatalf("video-only file reported audio: %+v",got)}
 for _,codec:=range []string{"aac","opus","flac"}{
  if got:=audioForPlayback(&ffStream{CodecName:codec});!got.Present||got.NeedsCompatibility{
   t.Fatalf("native %s audio forced to compatibility: %+v",codec,got)
  }
 }
}
