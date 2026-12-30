package main

import (
 "context"
 "encoding/json"
 "net/http"
 "net/http/httptest"
 "os"
 "path/filepath"
 "testing"
 "time"
)

func TestTranscodeHeadroomBoundaries(t *testing.T){
 const limit=2<<30
 for _,tc:=range []struct{
  name string
  available uint64
  known bool
  used,want uint64
 }{
  {"missing reading",0,false,0,limit},
  {"missing reading with usage",0,false,limit/2,limit/2},
  {"measured zero",0,true,1,0},
  {"exhausted cgroup",limit,true,limit,0},
  {"over limit",limit,true,limit+1,0},
  {"one byte left",limit,true,limit-1,1},
 }{
  t.Run(tc.name,func(t *testing.T){
   total,free:=boundedMemory(4<<30,tc.available,tc.known,limit,tc.used)
   if total!=limit || free!=tc.want{t.Fatalf("got %d of %d free, expected %d of %d",free,total,tc.want,limit)}
   plan:=planTranscode(hostProfile{Cores:2,TotalBytes:total,AvailableBytes:free},720,true)
   if (plan.Refuse!="")!=(free<=1){t.Fatalf("unexpected decision %+v",plan)}
  })
 }
 required:=memoryReserve(limit)+max(minTranscodeBudget,memoryEstimate(720,1))
 for _,free:=range []uint64{required-1,required}{
  plan:=planTranscode(hostProfile{Cores:1,TotalBytes:limit,AvailableBytes:free},720,true)
  if (plan.Refuse!="")!=(free<required){t.Fatalf("boundary %d: %+v",free,plan)}
 }
}

func TestProgressWriteMembershipAndSessionID(t *testing.T){
 a,db:=testSessionApp(t)
 a.movieInfo=nil
 a.engine=&engine{entries:map[string]*entry{
  testMovieHash:{hash:testMovieHash,library:&libraryMovie{},title:"Movie"},
  testDownloadingHash:{hash:testDownloadingHash},
  "rejected":{rejectionReason:"No video"},
 }}
 for hash,want:=range map[string]bool{testMovieHash:true,testDownloadingHash:true,"rejected":false,"absent":false}{
  if a.movieKnown(hash)!=want{t.Errorf("wrong membership for %s",hash)}
 }
 now:=time.Now().Unix()
 token:=insertSession(t,db,"192.0.2.1","Browser",now,now)
 for _,hash:=range []string{testDownloadingHash,testMovieHash}{
  post:=httptest.NewRecorder()
  a.sessionWatching(post,sessionRequest(t,http.MethodPost,"/api/session/watching",`{"hash":"`+hash+`","position":12}`,token))
  if post.Code!=200{t.Fatal(post.Body.String())}
  res:=httptest.NewRecorder()
  a.sessionResume(res,sessionRequest(t,http.MethodGet,"/api/session","",token))
  var data struct{SessionID string `json:"sessionId"`;Resume *resumeState `json:"resume"`}
  if err:=json.Unmarshal(res.Body.Bytes(),&data);err!=nil{t.Fatal(err)}
  if data.SessionID!=shortSessionID(hashToken(token)) || (data.Resume!=nil)!=(hash==testMovieHash){
   t.Fatal("unexpected session or resume state")
  }
 }
}

func TestPlaybackInspectionSharesRevisionAcrossCancellation(t *testing.T){
 path:=filepath.Join(t.TempDir(),"movie.mp4")
 stat:=func(content string)os.FileInfo{
  t.Helper()
  if err:=os.WriteFile(path,[]byte(content),0600);err!=nil{t.Fatal(err)}
  s,err:=os.Stat(path)
  if err!=nil{t.Fatal(err)}
  return s
 }
 m:=newMKVManager()
 first:=stat("version one")
 join:=func(source os.FileInfo,start bool)*playbackInspection{
  t.Helper()
  m.mu.Lock()
  defer m.mu.Unlock()
  job,started:=m.inspectionLocked("movie",source)
  if job==nil || started!=start{t.Fatalf("started=%t wanted %t, job present=%t",started,start,job!=nil)}
  return job
 }
 leader:=join(first,true)
 follower:=join(first,false)
 if follower!=leader || len(m.audioProbes)!=1{t.Fatal("duplicate inspection")}
 disconnected,cancel:=context.WithCancel(t.Context())
 cancel()
 if m.waitInspection(disconnected,leader) || leader.ctx.Err()!=nil{t.Fatal("first viewer canceled shared work")}
 result:=ffProbe{Streams:[]ffStream{{CodecType:"audio",CodecName:"aac"}}}
 go m.finishInspection(leader,result,0,"")
 if !m.waitInspection(t.Context(),follower) || follower.status!=0 || len(follower.parsed.Streams)!=1{
  t.Fatal("remaining viewer lost the result")
 }
 if len(m.audioProbes)!=0 || len(m.inspections)!=0 || len(m.probes)!=1{t.Fatal("probe not cached or released")}

 other:=join(stat("changed"),true)
 current:=join(stat("new"),true)
 if join(current.source,false)!=current || other==current{t.Fatal("inspection mixed file revisions")}
 if m.waitInspection(disconnected,other) || other.ctx.Err()==nil{t.Fatal("last viewer did not cancel inspection")}
 m.finishInspection(other,result,0,"")
 e:=&engine{playback:m}
 e.cancelPlaybackLocked(&entry{hash:"movie"},nil)
 m.finishInspection(current,result,0,"")
 if current.status==0 || len(m.probes)!=0 || len(m.inspections)!=0 || len(m.audioProbes)!=0{
  t.Fatal("removed movie retained inspection work")
 }
}

func BenchmarkProgressWriteMembership(b *testing.B){
 e:=perfEngine(b,1,2000)
 a:=&application{engine:e}
 hash:=orderedEntries(e.entries)[0].hash
 b.ReportAllocs()
 b.ResetTimer()
 for b.Loop(){a.movieKnown(hash)}
}
