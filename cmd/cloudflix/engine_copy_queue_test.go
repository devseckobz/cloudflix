package main

import (
 "bytes"
 "context"
 "os"
 "testing"
 "time"
)

func TestEngineCopyRechecksIndexAfterWaiting(t *testing.T){
 m:=newMKVManager()
 f,err:=os.CreateTemp(t.TempDir(),"source")
 if err!=nil{t.Fatal(err)}
 defer f.Close()
 info,err:=f.Stat()
 if err!=nil{t.Fatal(err)}
 p:=&hlsPlayback{hash:"film",path:"film.mkv",source:info,duration:8,quality:-1}
 indexed:=*p
 indexed.cuts=[]float64{0,4,8}
 indexed.segments=2
 ctx,cancel:=context.WithTimeout(t.Context(),3*time.Second)
 defer cancel()
 m.slot<-struct{}{}
 done:=make(chan error,1)
 go func(){
  _,_,err:=m.prepareCopy(ctx,f,p,false)
  done<-err
 }()
 for{
  m.scheduler.mu.Lock()
  waiting:=m.scheduler.opening
  m.scheduler.mu.Unlock()
  if waiting{break}
  select{
  case err:=<-done:t.Fatalf("index finished before capacity was released: %v",err)
  case <-ctx.Done():t.Fatal(ctx.Err())
  case <-time.After(time.Millisecond):
  }
 }
 // The placeholder is empty. Reading it again cannot yield valid cuts.
 m.registerHLS("first",&indexed)
 <-m.slot
 if err:=<-done;err!=nil{t.Fatal(err)}
 if p.segments!=2 || len(m.slot)!=0{t.Fatal("missing shared index or leaked permit")}
}

func TestEngineCopyTransportSplitPackets(t *testing.T){
 stream:=make([]byte,tsSize*5)
 for i:=0;i<len(stream);i+=tsSize{
  stream[i]=0x47
  stream[i+2]=0x11
  stream[i+7]=byte(i/tsSize)
 }
 for split:=0;split<=tsSize;split++{
  var out copyTransport
  for _,chunk:=range [][]byte{stream[:split],stream[split:]}{
   n,err:=out.Write(chunk)
   if n!=len(chunk) || err!=nil{t.Fatalf("split %d: n=%d err=%v",split,n,err)}
  }
  if out.n!=0 || !bytes.Equal(out.data.Bytes(),stream){t.Fatalf("changed packets at split %d",split)}
 }
}
