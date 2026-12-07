package main

import (
 "os"
 "os/exec"
 "path/filepath"
 "strings"
 "testing"

 "github.com/devseckobz/cloudflix/internal/mediatools"
)

func TestPermanentMKVUsesMappedStreamDuration(t *testing.T){
 dir:=t.TempDir()
 ffmpeg,err:=mediatools.Resolve(dir,"ffmpeg")
 if err!=nil || !strings.Contains(ffmpeg,"runtime-tools"){t.Skip("release payload not generated")}
 ffprobe,err:=mediatools.Resolve(dir,"ffprobe")
 if err!=nil{t.Fatal(err)}
 e,_,hash:=prewarmFixture(t,true)
 e.libraryDir=filepath.Join(dir,"library")
 item:=e.entries[hash]
 item.paused=true // Inspect the prepared file before the library removes its source.
 path:=e.torrentFilesLocked(item)[0]
 original:=filepath.Join(e.downloads,filepath.FromSlash(path))
 if err:=os.MkdirAll(filepath.Dir(original),0700);err!=nil{t.Fatal(err)}
 run:=func(args ...string){
  t.Helper()
  if out,err:=exec.Command(ffmpeg,append([]string{"-nostdin","-v","error"},args...)...).CombinedOutput();err!=nil{
   t.Fatalf("FFmpeg fixture: %v: %s",err,out)
  }
 }
 run("-f","lavfi","-i","color=size=64x64:rate=5:duration=4","-f","lavfi","-i","sine=duration=4",
  "-f","lavfi","-i","sine=duration=9","-map","0:v","-map","1:a","-map","2:a","-c:v","libx264","-c:a","aac",original)
 source,err:=os.Open(original)
 if err!=nil{t.Fatal(err)}
 measured,err:=mappedMKVDuration(t.Context(),ffprobe,source,[]int{0,1})
 if err!=nil || measured<4 || measured>4.1{t.Fatalf("mapped duration: %v %v",measured,err)}
 a:=&application{dataDir:dir,engine:e,playback:newMKVManager()}
 job:=&mkvJob{state:"queued"}
 a.convertMKV(source,hash,path,mkvKey(hash,path),job)
 if job.state!="ready"{t.Fatalf("conversion failed: %+v",job)}

 source,err=os.Open(original)
 if err!=nil{t.Fatal(err)}
 defer source.Close()
 duration,err:=commandFromMKV(t.Context(),ffprobe,source,"-v","error","-show_entries","format=duration","-of","csv=p=0","-i","/proc/self/fd/3")
 if err!=nil{t.Fatal(err)}
 truncated:=filepath.Join(dir,"truncated.mp4")
 run("-i",original,"-map","0:v:0","-map","0:a:0","-t","2","-c","copy","-movflags","+faststart",truncated)
 if verifyLibraryMP4(t.Context(),ffprobe,truncated,strings.TrimSpace(string(duration)),source,true,0,1){
  t.Fatal("a shortened MP4 passed verification")
 }
}
