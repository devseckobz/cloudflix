package main

import (
 "encoding/json"
 "math"
 "os"
 "os/exec"
 "path/filepath"
 "strconv"
 "testing"
)

func TestHLSCadence(t *testing.T){
 for input,want:=range map[string]string{
  "24/1":"24","24000/1001":"24","25/1":"25","50/2":"25",
  "30000/1001":"30","60/1":"30","25/0":"30","":"30","12/1":"30","24001/1000":"30",
 }{
  if got:=hlsFrameRate(input);got!=want{t.Fatalf("%s became %s fps, want %s",input,got,want)}
 }
}

func TestHLSFilmSegmentTiming(t *testing.T){
 for _,name:=range []string{"ffmpeg","ffprobe"}{
  if _,err:=exec.LookPath(name);err!=nil{t.Skip("system media tools needed for fixture")}
 }
 dir:=t.TempDir()
 file:=filepath.Join(dir,"film.mkv")
 cmd:=exec.CommandContext(t.Context(),"ffmpeg","-v","error","-f","lavfi","-i","testsrc2=size=160x96:rate=24000/1001",
  "-f","lavfi","-i","sine=frequency=440:sample_rate=48000","-t","9.5","-threads","1","-c:v","libx264",
  "-g","72","-sc_threshold","0","-bf","2","-c:a","ac3","-ac","2",file)
 if out,err:=cmd.CombinedOutput();err!=nil{t.Fatalf("fixture %v %s",err,out)}
 source,err:=os.Open(file)
 if err!=nil{t.Fatal(err)}
 defer source.Close()
 a:=&application{playback:newMKVManager(),dataDir:dir}
 p:=&hlsPlayback{frameRate:"24000/1001",height:96,duration:9.5,segments:3,quality:720,audio:&ffStream{Index:1,CodecName:"ac3"}}
 for _,index:=range []int{1,2}{
  data,_,err:=a.encodeHLSSegment(t.Context(),source,p,index)
  if err!=nil{t.Fatal(err)}
  output:=filepath.Join(dir,"seek.ts")
  if err:=os.WriteFile(output,data,0600);err!=nil{t.Fatal(err)}
  raw,err:=exec.CommandContext(t.Context(),"ffprobe","-v","error","-show_entries","stream=codec_name,start_time,duration,r_frame_rate","-of","json",output).Output()
  if err!=nil{t.Fatal(err)}
  var info struct{Streams []struct{
   Codec string `json:"codec_name"`
   Start string `json:"start_time"`
   Length string `json:"duration"`
   Rate string `json:"r_frame_rate"`
  } `json:"streams"`}
  if json.Unmarshal(raw,&info)!=nil || len(info.Streams)!=2 || info.Streams[0].Rate!="24/1" || info.Streams[0].Codec!="h264" || info.Streams[1].Codec!="aac"{t.Fatal(string(raw))}
  for _,stream:=range info.Streams{
   start,e1:=strconv.ParseFloat(stream.Start,64)
   length,e2:=strconv.ParseFloat(stream.Length,64)
   if e1!=nil || e2!=nil || math.Abs(start)>0.05 || math.Abs(length-p.segmentDuration(index))>0.05{t.Fatalf("segment %d timing %+v",index,stream)}
  }
 }
}
