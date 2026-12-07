package main

import (
 "bufio"
 "context"
 "encoding/binary"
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

 "github.com/devseckobz/cloudflix/internal/mediatools"
)

func TestCompatibleMKVStreamStartsAndReleasesConverter(t *testing.T){
 e,_,hash:=prewarmFixture(t,true)
 source:=e.torrentFilesLocked(e.entries[hash])[0]
 filename:=filepath.Join(e.downloads,filepath.FromSlash(source))
 if err:=os.MkdirAll(filepath.Dir(filename),0700);err!=nil{t.Fatal(err)}
 a:=&application{engine:e,dataDir:t.TempDir(),playback:newMKVManager()}
 ffmpeg,err:=mediatools.Resolve(a.dataDir,"ffmpeg")
 if err!=nil || !strings.Contains(ffmpeg,"runtime-tools"){t.Skip("release payload not generated")}
 // High 4:4:4 Predictive H.264 exercises the streaming encode, rather than
 // just copying compatible H.264 packets into a different container.
 args:=[]string{"-nostdin","-v","error","-f","lavfi","-i","color=size=64x64:rate=6",
  "-t","20","-pix_fmt","yuv444p","-c:v","libx264","-threads","1",filename}
 if out,err:=exec.CommandContext(t.Context(),ffmpeg,args...).CombinedOutput();err!=nil{t.Fatalf("fixture failed: %v: %s",err,out)}

 mux:=http.NewServeMux()
 mux.HandleFunc("GET /api/playback/{hash}/stream",a.streamCompatibleMKV)
 server:=httptest.NewServer(mux)
 defer server.Close()
 streamURL:=server.URL+"/api/playback/"+hash+"/stream?path="+url.QueryEscape(source)
 ctx,cancel:=context.WithTimeout(t.Context(),12*time.Second)
 defer cancel()
 req,err:=http.NewRequestWithContext(ctx,http.MethodGet,streamURL,nil)
 if err!=nil{t.Fatal(err)}
 res,err:=server.Client().Do(req)
 if err!=nil{t.Fatal(err)}
 defer res.Body.Close()
 if res.StatusCode!=http.StatusOK || res.Header.Get("Content-Type")!="video/mp4" || res.ContentLength!=-1{
  body,_:=io.ReadAll(io.LimitReader(res.Body,1024))
  t.Fatalf("expected a progressive MP4 stream, got %d %v %s",res.StatusCode,res.Header,body)
 }
 reader:=bufio.NewReader(res.Body)
 header:=make([]byte,8)
 for i,want:=range []string{"ftyp","moov","moof","mdat"}{
  if _,err:=io.ReadFull(reader,header);err!=nil{t.Fatalf("box %d: %v",i,err)}
  size:=binary.BigEndian.Uint32(header)
  if string(header[4:])!=want || size<=8 || size>1<<20{t.Fatalf("box %d: %q (%d)",i,header[4:],size)}
  if _,err:=io.CopyN(io.Discard,reader,int64(size)-8);err!=nil{t.Fatalf("read %s: %v",want,err)}
 }

 competing,err:=server.Client().Get(streamURL)
 if err!=nil{t.Fatal(err)}
 competing.Body.Close()
 if competing.StatusCode!=http.StatusServiceUnavailable{t.Fatalf("converter slot bypassed: %d",competing.StatusCode)}
 cancel()
 res.Body.Close()
 select{
 case a.playback.slot<-struct{}{}:
  <-a.playback.slot
 case <-time.After(3*time.Second):
  t.Fatal("converter slot was held after the viewer disconnected")
 }
 if _,err:=os.Stat(filename);err!=nil{t.Fatalf("original file disappeared: %v",err)}
}
