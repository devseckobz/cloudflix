package main

import (
 "encoding/json"
 "net/http"
 "net/http/httptest"
 "testing"
 "time"
)

func TestSessionPauseKeepsPositionAndStopsWatchingImmediately(t *testing.T){
 a,db:=testSessionApp(t)
 now:=time.Now().Unix()
 token:=insertSession(t,db,"203.0.113.9","Browser",now,now)
 for _,step:=range []struct{body,status string;position float64}{
  {`"position":11`,"watching",11},
  {`"position":12,"paused":true`,"idle",12},
  {`"position":36,"paused":true`,"idle",36},
  {`"position":37`,"watching",37},
  {`"position":0`,"idle",0},
 }{
  w:=httptest.NewRecorder()
  a.sessionWatching(w,sessionRequest(t,http.MethodPost,"/api/session/watching",`{"hash":"`+testMovieHash+`",`+step.body+`}`,token))
  if w.Code!=http.StatusOK{t.Fatalf("save %s: %s",step.body,w.Body.String())}
  w=httptest.NewRecorder()
  a.sessionList(w,sessionRequest(t,http.MethodGet,"/api/sessions","",token))
  var list struct{Sessions []sessionView `json:"sessions"`}
  if err:=json.Unmarshal(w.Body.Bytes(),&list);err!=nil || len(list.Sessions)!=1{t.Fatalf("sessions: %s",w.Body.String())}
  view:=list.Sessions[0]
  if view.Status!=step.status{t.Fatalf("%s: expected %s, got %s",step.body,step.status,view.Status)}
  w=httptest.NewRecorder()
  a.sessionResume(w,sessionRequest(t,http.MethodGet,"/api/session","",token))
  var result struct{Resume *resumeState `json:"resume"`}
  if err:=json.Unmarshal(w.Body.Bytes(),&result);err!=nil{t.Fatal(err)}
  if step.position==0{
   if result.Resume!=nil || view.Watching!=nil{t.Fatal("finished movie remained active")}
  }else if result.Resume==nil || result.Resume.Position!=step.position || view.Watching==nil || view.Watching.Position!=step.position{
   t.Fatalf("%s: wrong saved position: %s",step.body,w.Body.String())
  }
 }
}
