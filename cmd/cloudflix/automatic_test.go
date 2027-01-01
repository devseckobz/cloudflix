package main

import (
 "context"
 "database/sql"
 "errors"
 "fmt"
 "net/http"
 "net/http/httptest"
 "os"
 "path/filepath"
 "slices"
 "strings"
 "sync/atomic"
 "testing"
 "time"
)

type fixtureSources struct{
 definitions,current []indexerDefinition
 bad map[string]bool
 active,max atomic.Int32
 added,updated int
}
func (f *fixtureSources) list(context.Context)([]indexerDefinition,error){return slices.Clone(f.current),nil}
func (f *fixtureSources) discover(context.Context)([]indexerDefinition,error){return slices.Clone(f.definitions),nil}
func (f *fixtureSources) test(ctx context.Context,d indexerDefinition)error{
 n:=f.active.Add(1)
 defer f.active.Add(-1)
 for old:=f.max.Load();n>old;old=f.max.Load(){if f.max.CompareAndSwap(old,n){break}}
 if f.bad[d.Definition]{return errors.New("unavailable")}
 delay:=2*time.Millisecond
 if d.Definition=="slow"{delay=50*time.Millisecond}
 select{
 case <-time.After(delay):return nil
 case <-ctx.Done():return ctx.Err()
 }
}
func (f *fixtureSources) add(_ context.Context,d indexerDefinition)(indexerDefinition,error){
 f.added++
 d.Name="[Cloudflix] "+d.Name
 d.ID=f.added
 d.Enabled=true
 f.current=append(f.current,d)
 return d,nil
}
func (f *fixtureSources) setEnabled(_ context.Context,d indexerDefinition,b bool)error{
 for i,v:=range f.current{
  if v.ID==d.ID{f.current[i].Enabled=b;f.updated++;return nil}
 }
 return errors.New("missing")
}
func newFixtureSources(names ...string)*fixtureSources{
 f:=&fixtureSources{bad:map[string]bool{}}
 for _,name:=range names{f.definitions=append(f.definitions,indexerDefinition{Name:name,Definition:name})}
 return f
}

func TestAutomaticSelectionAndRecovery(t *testing.T){
 f:=newFixtureSources("slow","one","two","three","four","five","broken","manual")
 f.current=[]indexerDefinition{{ID:41,Definition:"manual",Name:"Configured manually",Enabled:false}}
 f.bad["broken"]=true
 m:=automaticManager{plan:automaticPlan{Discovery:true,Recovery:true}}
 now:=time.Now()
 check:=func(force bool)automaticView{
  t.Helper()
  if _,err:=m.plan.reconcile(context.Background(),f,now,force);err!=nil{t.Fatal(err)}
  return m.view()
 }
 v:=check(false)
 if f.max.Load()!=2 || f.added!=5 || v.Active!=5 || v.Standby!=1 || v.Unavailable!=1{t.Fatal(v,f.max.Load(),f.added)}
 for _,d:=range f.current{if d.Definition=="slow"{t.Fatal("slow source should be standby")}}
 key:=f.current[1].Definition
 f.bad[key]=true
 for i:=0;i<2;i++{
  check(true)
  if f.updated!=0{t.Fatal("disabled after transient failure")}
 }
 v=check(false)
 if f.updated!=0{t.Fatal("ignored backoff")}
 v=check(true)
 if f.current[1].Enabled || f.updated!=1 || f.added!=6 || v.Active!=5{t.Fatal(v,f.current)}
 delete(f.bad,key)
 f.current[2].Enabled=false
 v=check(true)
 if !f.current[1].Enabled || f.current[2].Enabled || f.updated!=2 || f.added!=6 || v.Active!=5{t.Fatal("automatic recovery or manual override failed",v)}
 f.current=slices.Delete(f.current,3,4)
 check(true)
 if f.added!=6 || f.current[0].Enabled{t.Fatal("recreated deleted indexer or modified manual definition")}
}

func TestAutomaticControlsAndLimits(t *testing.T){
 f:=newFixtureSources()
 for i:=0;i<20;i++{
  name:=fmt.Sprintf("source-%02d",i)
  f.definitions=append(f.definitions,indexerDefinition{Name:name,Definition:name})
 }
 p:=automaticPlan{Recovery:false}
 if _,err:=p.reconcile(context.Background(),f,time.Now(),true);err!=nil || f.added!=0{t.Fatal("discovery off")}
 p.Discovery=true
 if _,err:=p.reconcile(context.Background(),f,time.Now(),true);err!=nil || f.added!=5 || len(p.Sources)!=10{t.Fatal(err,p)}
 p.Discovery=false
 for _,d:=range f.current{f.bad[d.Definition]=true}
 for i:=0;i<4;i++{if _,err:=p.reconcile(context.Background(),f,time.Now(),true);err!=nil{t.Fatal(err)}}
 if f.updated!=0 || f.added!=5{t.Fatal("changed sources with automation disabled")}
 ctx,cancel:=context.WithCancel(context.Background())
 cancel()
 if _,err:=p.reconcile(ctx,f,time.Now(),true);!errors.Is(err,context.Canceled){t.Fatal("ignored cancellation")}
}

func TestAutomaticPreferences(t *testing.T){
 db,err:=sql.Open("sqlite",":memory:")
 if err!=nil{t.Fatal(err)}
 defer db.Close()
 db.SetMaxOpenConns(1)
 if err:=ensureSettingsSchema(db);err!=nil{t.Fatal(err)}
 a:=&application{db:db,dataDir:t.TempDir()}
 a.initSearchProviders()
 request:=func(body string,code int){
  t.Helper()
  r:=providerCall(a.setAutomatic,body)
  if r.Code!=code || strings.Contains(r.Body.String(),strings.Repeat("ab",16)){t.Fatal(body,r.Code)}
 }
 request(`{"refresh":true}`,409)
 for _,body:=range []string{`{}`,`{"url":"http://example.org"}`,`{"refresh":false}`,`{"recovery":true,"discovery":false}`}{request(body,400)}
 dir:=t.TempDir()
 file:=func(name,value string)string{
  path:=filepath.Join(dir,name)
  if err:=os.WriteFile(path,[]byte(value),0600);err!=nil{t.Fatal(err)}
  return path
 }
 a.providers.helper=prowlarrHelper{file("unit",""),file("worker",""),dir}
 file("status.json",`{"state":"success","enabled":true}`)
 file("api-key",strings.Repeat("ab",16))
 a.automatic.wake=make(chan struct{},1)
 a.automatic.plan=automaticPlan{Discovery:true,Recovery:true}
 request(`{"discovery":false}`,200)
 request(`{"recovery":false}`,200)
 b:=&application{db:db,dataDir:t.TempDir()}
 b.initSearchProviders()
 ctx,cancel:=context.WithCancel(context.Background())
 defer cancel()
 b.startAutomatic(ctx)
 if v:=b.automatic.view();v.Discovery || v.Recovery{t.Fatal("lost opt-outs",v)}
 request(`{"refresh":true}`,200)
 request(`{"refresh":true}`,409)
 a.automatic.pending=false
 request(`{"refresh":true}`,429)
}

func TestAutomaticPartialSearch(t *testing.T){
 m:=automaticManager{plan:automaticPlan{
  Sources:[]automaticSource{{ID:1,State:"active"},{ID:2,State:"active"},{ID:3,State:"disabled"},{ID:4,State:"unavailable",Paused:true}},
  OtherIDs:[]int{5,6},
 }}
 groups:=m.searchGroups()
 if !slices.Equal(groups,[]string{"indexerIds=1","indexerIds=2","indexerIds=5&indexerIds=6"}){t.Fatal(groups)}
 slow:=make(chan struct{})
 canceled:=make(chan struct{})
 server:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  q:=r.URL.Query()
  switch q.Get("indexerIds"){
  case "1":
   close(slow)
   <-r.Context().Done()
   close(canceled)
   return
  case "2","5":
   if q.Get("indexerIds")=="5" && len(q["indexerIds"])!=2{t.Error("missing other sources")}
   select{case <-slow:case <-r.Context().Done():return}
   fmt.Fprint(w,`[{"title":"Sintel 2010","indexer":"[Cloudflix] Fixture","infoHash":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"}]`)
  default:t.Error("unexpected source")
  }
 }))
 defer server.Close()
 p:=searchProvider{ID:"managed",Kind:"prowlarr",Name:"Managed",URL:server.URL,Key:"fixture",groups:groups}
 ctx,cancel:=context.WithTimeout(context.Background(),3*time.Second)
 defer cancel()
 var search movieSearch
 hits,err:=search.query(ctx,p,"Sintel 2010")
 if err!=nil || len(hits)!=1 || hits[0].Provider!="Managed · Fixture"{t.Fatal(err,hits)}
 select{case <-canceled:case <-ctx.Done():t.Fatal("slow source not canceled")}
}
