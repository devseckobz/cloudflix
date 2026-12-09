package main

import (
 "bufio"
 "io"
 "net/http"
 "net/http/httptest"
 "strings"
 "testing"
 "time"
)

func TestLiveEventsEndWithSession(t *testing.T){
 for _,reason:=range []string{"revoked","expired"}{
  t.Run(reason,func(t *testing.T){
   a,db:=testSessionApp(t)
   a.engine=&engine{downloads:t.TempDir()}
   if err:=ensurePINSchema(db);err!=nil{t.Fatal(err)}
   if _,err:=db.Exec("INSERT INTO users(id,password_hash,pin_enabled) VALUES(1,'test',1)");err!=nil{t.Fatal(err)}
   now:=time.Now().Unix()
   viewer:=insertSession(t,db,"","viewer",now,now)
   owner:=insertSession(t,db,"","owner",now,now)
   mux:=http.NewServeMux()
   mux.HandleFunc("GET /api/events",a.require(a.events))
   mux.HandleFunc("DELETE /api/sessions/{id}",a.require(a.sessionRevoke))
   srv:=httptest.NewServer(mux)
   defer srv.Close()
   client:=srv.Client()
   client.Timeout=10*time.Second
   request:=func(method,path,token string)*http.Response{
    t.Helper()
    req,err:=http.NewRequest(method,srv.URL+path,nil)
    if err!=nil{t.Fatal(err)}
    req.AddCookie(&http.Cookie{Name:"cloudflix_session",Value:token})
    res,err:=client.Do(req)
    if err!=nil{t.Fatal(err)}
    return res
   }
   open:=func(token string)(*http.Response,*bufio.Reader){
    t.Helper()
    res:=request(http.MethodGet,"/api/events",token)
    t.Cleanup(func(){res.Body.Close()})
    if res.StatusCode!=http.StatusOK{res.Body.Close();t.Fatalf("open live events: got %s",res.Status)}
    return res,bufio.NewReader(res.Body)
   }
   readFrame:=func(r *bufio.Reader)string{
    t.Helper()
    var frame strings.Builder
    for{
     line,err:=r.ReadString('\n')
     if err!=nil{t.Fatalf("read event: %v",err)}
     if line=="\n"{return frame.String()}
     frame.WriteString(line)
    }
   }
   watched,viewerEvents:=open(viewer)
   defer watched.Body.Close()
   watching,ownerEvents:=open(owner)
   defer watching.Body.Close()
   if frame:=readFrame(viewerEvents);!strings.HasPrefix(frame,"data: {"){t.Fatalf("initial viewer snapshot: %q",frame)}
   if frame:=readFrame(ownerEvents);!strings.HasPrefix(frame,"data: {"){t.Fatalf("initial owner snapshot: %q",frame)}

   if reason=="revoked"{
    res:=request(http.MethodDelete,"/api/sessions/"+shortSessionID(hashToken(viewer)),owner)
    res.Body.Close()
    if res.StatusCode!=http.StatusOK{t.Fatalf("revoke: got %s",res.Status)}
   }else if _,err:=db.Exec("UPDATE sessions SET expires_at=? WHERE token_hash=?",now,hashToken(viewer));err!=nil{t.Fatal(err)}

   if frame:=readFrame(viewerEvents);frame!="event: session-ended\ndata: {}\n"{t.Fatalf("ended session received %q rather than a session-ended event",frame)}
   if _,err:=viewerEvents.ReadByte();err!=io.EOF{t.Errorf("ended stream stayed open: %v",err)}
   if frame:=readFrame(ownerEvents);!strings.HasPrefix(frame,"data: {"){t.Errorf("owner stream stopped receiving snapshots: %q",frame)}
   retry:=request(http.MethodGet,"/api/events",viewer)
   defer retry.Body.Close()
   if retry.StatusCode!=http.StatusUnauthorized{t.Errorf("ended session reconnected: got %s",retry.Status)}
  })
 }
}
