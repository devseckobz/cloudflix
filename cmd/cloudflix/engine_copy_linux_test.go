package main

import (
 "bytes"
 "context"
 "encoding/json"
 "math"
 "net/http"
 "net/http/httptest"
 "net/url"
 "os"
 "os/exec"
 "path/filepath"
 "strconv"
 "strings"
 "testing"

 "github.com/devseckobz/cloudflix/internal/mediatools"
)

func TestEngineKeyframeCopy(t *testing.T){
 if _,err:=exec.LookPath("ffmpeg");err!=nil{t.Skip("FFmpeg needed to generate fixtures")}
 if _,err:=exec.LookPath("ffprobe");err!=nil{t.Skip("FFprobe needed to inspect segments")}
 for _,fixture:=range []struct{ext,audio string}{{"mkv","ac3"},{"mp4","aac"},{"mkv","aac"}}{
  t.Run(fixture.ext+fixture.audio,func(t *testing.T){
   path:=filepath.Join(t.TempDir(),"source."+fixture.ext)
   cmd:=exec.CommandContext(t.Context(),"ffmpeg","-v","error","-f","lavfi","-i","testsrc2=size=160x96:rate=24",
    "-f","lavfi","-i","sine=frequency=440:sample_rate=48000","-t","8","-c:v","libx264","-threads","1",
    "-g","72","-keyint_min","72","-sc_threshold","0","-bf","3","-c:a",fixture.audio,"-ac","2",path)
   if out,err:=cmd.CombinedOutput();err!=nil{t.Fatalf("fixture: %v %s",err,out)}
   source,err:=os.Open(path)
   if err!=nil{t.Fatal(err)}
   defer source.Close()
   info,err:=source.Stat()
   if err!=nil{t.Fatal(err)}
   cuts:=copyCuts(t.Context(),source,info.Size(),path,8)
   if len(cuts)!=4 || math.Abs(cuts[1]-3)>0.05 || math.Abs(cuts[2]-6)>0.05{t.Fatalf("unexpected index %v",cuts)}
   a:=&application{dataDir:t.TempDir(),playback:newMKVManager()}
   audio:=&ffStream{CodecName:fixture.audio,Index:1,Channels:2,Profile:"LC"}
   p:=&hlsPlayback{audio:audio,cuts:cuts,source:info,segments:len(cuts)-1,quality:-1}
   a.playback.registerHLS("copy",p)
   // Request a seek target before the opening segment. No preceding transfer
   // may be required, even when DTS differs from PTS because of B frames.
   for _,index:=range []int{1,0,2}{
    data,status,err:=a.copySegment(t.Context(),source,p,index)
    if err!=nil{t.Fatalf("cuts %v segment %d status %d: %v",cuts,index,status,err)}
    if !bytes.Equal(data,a.playback.cachedSegment(p,index)){t.Fatal("segment was not cached")}
    output:=filepath.Join(t.TempDir(),"output.ts")
    if err:=os.WriteFile(output,data,0600);err!=nil{t.Fatal(err)}
    raw,err:=exec.CommandContext(t.Context(),"ffprobe","-v","error","-show_entries","stream=codec_name,start_time,duration","-of","json",output).Output()
    if err!=nil{t.Fatal(err)}
    var parsed struct{Streams []struct{
     Codec string `json:"codec_name"`
     Start string `json:"start_time"`
     Duration string `json:"duration"`
    } `json:"streams"`}
    if err:=json.Unmarshal(raw,&parsed);err!=nil || len(parsed.Streams)!=2 || parsed.Streams[0].Codec!="h264" || parsed.Streams[1].Codec!="aac"{t.Fatalf("stream info %s",raw)}
    for _,track:=range parsed.Streams{
     start,_:=strconv.ParseFloat(track.Start,64)
     length,_:=strconv.ParseFloat(track.Duration,64)
     if math.Abs(start-(1+cuts[index]))>0.05 || math.Abs(length-(cuts[index+1]-cuts[index]))>0.05{t.Fatalf("segment %d cuts %v timing %+v",index,cuts,track)}
    }
    if out,err:=exec.CommandContext(t.Context(),"ffmpeg","-v","error","-xerror","-i",output,"-f","null","-").CombinedOutput();err!=nil{t.Fatalf("segment %d decode: %v %s",index,err,out)}
   }
  })
 }
}

func TestEngineCopyPlaylist(t *testing.T){
 if _,err:=exec.LookPath("ffmpeg");err!=nil{t.Skip("FFmpeg needed to generate fixtures")}
 e,_,hash:=prewarmFixture(t,true)
 e.libraryDir=t.TempDir()
 path:=e.torrentFilesLocked(e.entries[hash])[0]
 file:=filepath.Join(e.downloads,filepath.FromSlash(path))
 if err:=os.MkdirAll(filepath.Dir(file),0700);err!=nil{t.Fatal(err)}
 cmd:=exec.CommandContext(t.Context(),"ffmpeg","-v","error","-f","lavfi","-i","color=size=96x64:rate=10:duration=7",
  "-c:v","libx264","-threads","1","-g","30",file)
 if out,err:=cmd.CombinedOutput();err!=nil{t.Fatalf("fixture: %v %s",err,out)}
 a:=&application{engine:e,dataDir:t.TempDir(),playback:newMKVManager()}
 // Keep first-use decompression outside the manifest inspection deadline.
 // The normal player has already inspected the source to choose this route.
 if _,err:=mediatools.Resolve(a.dataDir,"ffprobe");err!=nil{t.Fatal(err)}
 mux:=http.NewServeMux()
 mux.HandleFunc("GET /api/playback/{hash}/copy.m3u8",a.copyPlaylist)
 mux.HandleFunc("GET /api/playback/{hash}/hls/{session}/{segment}",a.compatibilitySegment)
 get:=func(path string)*httptest.ResponseRecorder{
  w:=httptest.NewRecorder()
  mux.ServeHTTP(w,httptest.NewRequestWithContext(t.Context(),"GET",path,nil))
  return w
 }
 base:="/api/playback/"+hash+"/copy.m3u8?path="+url.QueryEscape(path)
 for _,opt:=range []string{"&audio=42","&start=NaN"}{
  if w:=get(base+opt);w.Code!=400{t.Fatalf("option %s status %d: %s",opt,w.Code,w.Body)}
 }
 res:=get(base+"&start=4")
 if res.Code!=200 || !strings.Contains(res.Body.String(),"TIME-OFFSET=4.000") || strings.Count(res.Body.String(),"#EXTINF:")!=3{t.Fatalf("playlist %d %s",res.Code,res.Body)}
 var segment string
 for _,line:=range strings.Split(res.Body.String(),"\n"){if strings.HasSuffix(line,"/1.ts"){segment=line}}
 if segment==""{t.Fatal("missing seek segment")}
 if w:=get(segment);w.Code!=200{t.Fatalf("segment %d %s",w.Code,w.Body)}
 if err:=os.Truncate(file,4);err!=nil{t.Fatal(err)}
 if get(segment).Code!=404{t.Fatal("source replacement did not invalidate cached segment")}
}

func TestEngineCopyIndexRefusesMissingAndInvalidTables(t *testing.T){
 for _,raw:=range []string{"","not an index",strings.Repeat("\xff",64),strings.Repeat("\x00",512)}{
  for _,path:=range []string{"a.mkv","a.mp4"}{
   if cuts:=copyCuts(t.Context(),strings.NewReader(raw),int64(len(raw)),path,60);cuts!=nil{t.Fatal(cuts)}
  }
 }
 var out copyTransport
 if _,err:=out.Write(make([]byte,tsSize));err==nil{t.Fatal("accepted malformed transport")}
 ctx,cancel:=context.WithCancel(t.Context())
 defer cancel()
 index:=&indexReader{ctx,strings.NewReader("abcd"),3}
 if got:=readIndex(index,0,2);string(got)!="ab"{t.Fatal("valid index read failed")}
 if readIndex(index,0,2)!=nil{t.Fatal("repeated reads exceeded budget")}
 cancel()
 if readIndex(index,0,1)!=nil{t.Fatal("read after cancellation")}
}
