package main

import (
 "context"
 "net"
 "net/http"
 "net/http/httptest"
 "os"
 "path/filepath"
 "strings"
 "testing"
 "time"
)

func TestSessionIssuanceRequiresCurrentPIN(t *testing.T){
 a,db:=testSessionApp(t)
 if err:=ensurePINSchema(db);err!=nil{t.Fatal(err)}
 if _,err:=db.Exec("INSERT INTO users(id,password_hash,pin_enabled) VALUES(1,'new',1)");err!=nil{t.Fatal(err)}
 old:=insertSession(t,db,"","",1,1)
 if _,err:=db.Exec("UPDATE sessions SET expires_at=1");err!=nil{t.Fatal(err)}
 for _,tc:=range []struct{hash string;code int}{{"old",401},{"new",200}}{
  w:=httptest.NewRecorder()
  a.issueSession(w,httptest.NewRequest("POST","/api/auth/login",nil),tc.hash)
  if w.Code!=tc.code || (len(w.Result().Cookies())==1)!=(tc.code==200){t.Fatalf("hash %s: %d",tc.hash,w.Code)}
 }
 var count int
 if err:=db.QueryRow("SELECT count(*) FROM sessions WHERE token_hash<>?",hashToken(old)).Scan(&count);err!=nil || count!=1{t.Fatalf("issued %d sessions: %v",count,err)}
 if err:=db.QueryRow("SELECT count(*) FROM sessions").Scan(&count);err!=nil || count!=1{t.Fatalf("expired sessions retained: %d, %v",count,err)}
}

func TestLogoutFailureDoesNotClaimSuccess(t *testing.T){
 a,db:=testSessionApp(t)
 now:=time.Now().Unix()
 token:=insertSession(t,db,"","",now,now)
 if _,err:=db.Exec("CREATE TRIGGER deny_delete BEFORE DELETE ON sessions BEGIN SELECT RAISE(ABORT,'busy'); END");err!=nil{t.Fatal(err)}
 w:=httptest.NewRecorder()
 a.logout(w,sessionRequest(t,"POST","/api/auth/logout","{}",token))
 if w.Code!=500 || len(w.Result().Cookies())!=0{t.Fatalf("revocation error hidden: %d",w.Code)}
}

func TestRequestMediaType(t *testing.T){
 handler:=securityHeaders(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){w.WriteHeader(204)}))
 for kind,code:=range map[string]int{"application/jsonp":415,"application/json; bad":415,"Application/JSON; charset=utf-8":204}{
  req:=httptest.NewRequest("POST","/",strings.NewReader("{}"))
  req.Header.Set("Content-Type",kind)
  w:=httptest.NewRecorder()
  handler.ServeHTTP(w,req)
  if w.Code!=code{t.Errorf("%q: %d",kind,w.Code)}
 }
}

func TestChunkedRemovalPreservesFiles(t *testing.T){
 for _,tc:=range []struct{body string;code int}{{`{"keepFiles":true}`,200},{`{"keepFiles":`,400},{`{"unknown":true}`,400}}{
  e,_,dir:=deleteTestEngine(t,testMovieHash,[]string{"video.mkv"})
  req:=httptest.NewRequest("POST","/",strings.NewReader(tc.body))
  req.ContentLength=-1
  req.SetPathValue("hash",testMovieHash)
  req.SetPathValue("action","remove")
  w:=httptest.NewRecorder()
  (&application{engine:e}).torrentAction(w,req)
  if w.Code!=tc.code || !exists(filepath.Join(dir,"video.mkv")){t.Fatalf("body %q code %d",tc.body,w.Code)}
  if (e.entries[testMovieHash]==nil)!=(tc.code==200){t.Fatal("wrong queue state")}
 }
}

func TestPartialFileOwnership(t *testing.T){
 e,_,dir:=deleteTestEngine(t,testMovieHash,[]string{"folder/movie.mkv","other.mp4"})
 for _,name:=range []string{"folder/movie.mkv","other.mp4"}{
  path:=filepath.Join(dir,name)
  if err:=os.Rename(path,path+partSuffix);err!=nil{t.Fatal(err)}
 }
 e.entries[testDownloadingHash]=&entry{hash:testDownloadingHash,fileManifest:&torrentFileManifest{Files:[]manifestFile{{Path:"other.mp4"}}}}
 if err:=e.action(testMovieHash,"remove",true);err!=nil{t.Fatal(err)}
 if exists(filepath.Join(dir,"folder")) || !exists(filepath.Join(dir,"other.mp4.part")){t.Fatal("incorrect partial file cleanup")}
}

func TestDuplicateMagnetDoesNotRegisterTorrent(t *testing.T){
 e:=&engine{tmdbKey:"configured",entries:map[string]*entry{testMovieHash:{hash:testMovieHash,rejectionReason:"rejected"}}}
 for i:=1;i<100;i++{e.entries[string(rune(i))]=&entry{}}
 hash,err:=e.add("magnet:?xt=urn:btih:"+testMovieHash)
 if err!=nil || hash!=testMovieHash{t.Fatalf("duplicate at capacity: %q %v",hash,err)}
 delete(e.entries,string(rune(1)))
 e.entries[testMovieHash]=&entry{hash:testMovieHash,library:&libraryMovie{}}
 hash,err=e.add("magnet:?xt=urn:btih:"+testMovieHash)
 if err!=nil || hash!=testMovieHash{t.Fatalf("published duplicate: %q %v",hash,err)}
}

func TestPeerAddressPolicy(t *testing.T){
 for _,ip:=range []string{"127.0.0.1","::ffff:10.0.0.1","fd00::5","64:ff9b::a00:1","2002:a00:1::1","169.254.169.254"}{
  if _,blocked:=(peerBlocklist{}).Lookup(net.ParseIP(ip));!blocked{t.Errorf("accepted %s",ip)}
 }
 if _,blocked:=(peerBlocklist{}).Lookup(net.ParseIP("1.1.1.1"));blocked{t.Fatal("public IP blocked")}
 spec,err:=metadataSpec("magnet:?xt=urn:btih:"+testMovieHash+"&x.pe=127.0.0.1:1000&x.pe=example.org:80&x.pe=1.1.1.1:1234&x.pe=8.8.8.8:0")
 if err!=nil{t.Fatal(err)}
 if len(spec.PeerAddrs)!=1 || spec.PeerAddrs[0]!="1.1.1.1:1234" || !spec.DisallowDataDownload || !spec.DisallowDataUpload{t.Fatal("unexpected metadata spec")}
}

func TestMovieToolsRestrictInput(t *testing.T){
 file,err:=os.CreateTemp(t.TempDir(),"movie")
 if err!=nil{t.Fatal(err)}
 defer file.Close()
 cmd,err:=mkvCommand(context.Background(),"ffprobe",file,"-i","/proc/self/fd/3")
 if err!=nil{t.Fatal(err)}
 if !strings.Contains(strings.Join(cmd.Args," "),"-protocol_whitelist file -format_whitelist matroska,webm,mov,mp4,m4a,3gp,3g2,mj2 -i /proc/self/fd/3"){t.Fatal(cmd.Args)}
}

// Compare the old attachment check with the shared range-request verifier.
// Both paths hold the engine lock and resolve the same completed file.
func BenchmarkDownloadVerification(b *testing.B){
 e:=perfEngine(b,1,4096)
 a:=&application{engine:e}
 for hash,item:=range e.entries{
  path:=filepath.ToSlash(item.torrent.Files()[0].Path())
  if _,_,ok:=a.verifiedMediaLocation(hash,path);!ok{b.Fatal("fixture unverified")}
  b.Run("walk",func(b *testing.B){
   for b.Loop(){
    e.mu.Lock()
    valid:=false
    for _,file:=range e.entries[hash].torrent.Files(){
     if file.Path()==path && allowedMediaPath(path) && verifiedFile(file){valid=true;break}
    }
    e.mu.Unlock()
    if !valid{b.Fatal("verification failed")}
   }
  })
  b.Run("cached",func(b *testing.B){
   for b.Loop(){
    if _,_,ok:=a.verifiedMediaLocation(hash,path);!ok{b.Fatal("verification failed")}
   }
  })
 }
}
