package main

import "testing"

func TestPlaybackAudioCompatibilityFollowsEachTrack(t *testing.T){
 parsed:=ffProbe{Streams:[]ffStream{
  {Index:0,CodecType:"video",CodecName:"h264"},
  {Index:1,CodecType:"audio",CodecName:"aac"},
  {Index:3,CodecType:"audio",CodecName:"ac3"},
 }}
 for _,primary:=range []int{1,2}{
  parsed.Streams[primary].Disposition.Default=1
  info:=playbackAudioInfoFor(parsed)
  if !info.Present || info.NeedsCompatibility!=(primary==2) || len(info.Tracks)!=2{
   t.Fatalf("wrong default for stream %d: %+v",primary,info)
  }
  if info.Tracks[0].NeedsCompatibility || !info.Tracks[1].NeedsCompatibility ||
   info.Tracks[1].Index!=3 || !info.Tracks[primary-1].Default{
   t.Fatalf("wrong per-track compatibility: %+v",info.Tracks)
  }
  parsed.Streams[primary].Disposition.Default=0
 }
}
