package main

import (
 "context"
 "errors"
 "net/http"
 "sync/atomic"
 "testing"
)

func TestCanceledReleaseCheckDoesNotStartBackoff(t *testing.T){
 ctx,cancel:=context.WithCancel(context.Background())
 defer cancel()
 var first atomic.Bool
 hits:=stubReleaseServer(t,func(w http.ResponseWriter,r *http.Request){
  if first.CompareAndSwap(false,true){
   cancel()
   return
  }
  writeRelease(w,"v0.1.22")
 })

 if _,err:=checkLatestRelease(ctx,true);!errors.Is(err,context.Canceled){
  t.Errorf("canceled check returned %v, want context.Canceled",err)
 }
 if tag,err:=checkLatestRelease(context.Background(),true);err!=nil || tag!="v0.1.22"{
  t.Errorf("next manual check: tag=%q err=%v",tag,err)
 }
 if got:=atomic.LoadInt32(hits);got!=2{
  t.Errorf("GitHub requests = %d, want 2",got)
 }
}
