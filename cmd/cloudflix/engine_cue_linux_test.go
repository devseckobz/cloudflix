package main

import (
 "bytes"
 "math"
 "os"
 "os/exec"
 "path/filepath"
 "strconv"
 "strings"
 "testing"
)

// The first and last frames of the second GOP are white. A late seek,
// duplicate or missing frame is visible even if MPEG-TS timing looks right.
func TestEngineMatroskaCueBoundaries(t *testing.T){
 for _,tool:=range []string{"ffmpeg","ffprobe"}{
  if _,err:=exec.LookPath(tool);err!=nil{t.Skip("system media tools needed for fixture")}
 }
 t.Run("aligned",func(t *testing.T){testCueBoundaries(t,false)})
 t.Run("nearby keyframe",func(t *testing.T){testCueBoundaries(t,true)})
}

func testCueBoundaries(t *testing.T,dense bool){
 dir:=t.TempDir()
 path:=filepath.Join(dir,"markers.mkv")
 keys:="4,8"
 if dense{keys="4,4.083,8"}
 cmd:=exec.CommandContext(t.Context(),"ffmpeg","-v","error","-f","lavfi","-i","color=black:size=160x96:rate=24",
  "-f","lavfi","-i","sine=frequency=440:sample_rate=48000","-t","10",
  "-vf","drawbox=color=white:t=fill:enable='eq(n,96)+eq(n,191)'","-c:v","libx264","-threads","1",
  "-force_key_frames",keys,"-g","96","-sc_threshold","0","-bf","2","-c:a","ac3","-ac","2",path)
 if out,err:=cmd.CombinedOutput();err!=nil{t.Fatalf("fixture %v %s",err,out)}
 f,err:=os.Open(path)
 if err!=nil{t.Fatal(err)}
 defer f.Close()
 info,err:=f.Stat()
 if err!=nil{t.Fatal(err)}
 a:=&application{dataDir:dir,playback:newMKVManager()}
 for _,copyVideo:=range []bool{false,true}{
  p:=&hlsPlayback{path:path,source:info,frameRate:"24/1",height:96,duration:10,segments:3,quality:480,
   audio:&ffStream{Index:1,CodecName:"ac3"},seek:&hlsSeekIndex{}}
  if p.seekAtCue(t.Context(),f,0) || p.seekAtCue(t.Context(),f,1)==dense{t.Fatalf("unexpected cue map %v",p.seek.aligned)}
  if copyVideo{
   p.quality=-1
   p.cuts=copyCuts(t.Context(),f,info.Size(),path,p.duration)
   if len(p.cuts)!=4{t.Fatal(p.cuts)}
  }
  for _,index:=range []int{1,0,2}{
   data,_,err:=a.encodeHLSSegment(t.Context(),f,p,index)
   if err!=nil{t.Fatal(err)}
   decode:=exec.CommandContext(t.Context(),"ffmpeg","-v","error","-xerror","-i","pipe:0","-vf","scale=1:1","-pix_fmt","gray","-fps_mode","passthrough","-f","rawvideo","-")
   decode.Stdin=bytes.NewReader(data)
   frames,err:=decode.Output()
   duration:=p.segmentDuration(index)
   if err!=nil || len(frames)!=int(duration*24){t.Fatalf("copy=%v segment %d got %d frames, %v",copyVideo,index,len(frames),err)}
   for i,v:=range frames{
    white:=index==1 && (i==0 || i==len(frames)-1)
    if (v>128)!=white{t.Fatalf("copy=%v segment %d frame %d luma %d",copyVideo,index,i,v)}
   }
   file:=filepath.Join(dir,"out.ts")
   if err:=os.WriteFile(file,data,0600);err!=nil{t.Fatal(err)}
   raw,err:=exec.CommandContext(t.Context(),"ffprobe","-v","error","-select_streams","a:0","-show_entries","stream=start_time,duration","-of","csv=p=0",file).Output()
   if err!=nil{t.Fatal(err)}
   fields:=strings.Split(strings.SplitN(string(raw),"\n",2)[0],",")
   if len(fields)<2{t.Fatal(string(raw))}
   start,e1:=strconv.ParseFloat(fields[0],64)
   length,e2:=strconv.ParseFloat(fields[1],64)
   want:=0.0
   if copyVideo{want=1+p.cuts[index]}
   if e1!=nil || e2!=nil || math.Abs(start-want)>0.05 || math.Abs(length-duration)>0.05{
    t.Fatalf("copy=%v segment %d audio %s",copyVideo,index,raw)
   }
  }
 }
}
