package main

import (
 "context"
 "errors"
 "fmt"
 "net/http"
 "net/http/httptest"
 "sync/atomic"
 "testing"
 "time"
)

func TestSearchV2Coalescing(t *testing.T){
 var calls atomic.Int32
 release:=make(chan struct{})
 started:=make(chan struct{},2)
 stopped:=make(chan struct{},2)
 server:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  call:=calls.Add(1)
  started<-struct{}{}
  if call>1{<-r.Context().Done();stopped<-struct{}{};return}
  select{
  case <-release:fmt.Fprint(w,`{"results":[],"hits":[]}`)
  case <-r.Context().Done():stopped<-struct{}{}
  }
 }))
 defer server.Close()
 p:=searchProvider{ID:"tmdb",URL:server.URL}
 var s movieSearch
 start:=func(ctx context.Context)chan error{
  result:=make(chan error,1)
  go func(){_,err:=s.query(ctx,p,"Film 2008");result<-err}()
  return result
 }
 waitFor:=func(ch <-chan struct{}){
  t.Helper()
  select{case <-ch:case <-time.After(3*time.Second):t.Fatal("upstream did not respond")}
 }
 first,cancelFirst:=context.WithCancel(context.Background())
 defer cancelFirst()
 one:=start(first)
 waitFor(started)
 two:=start(context.Background())
 deadline:=time.Now().Add(3*time.Second)
 for{
  s.mu.Lock()
  f:=s.flights[providerSearchKey(p,"Film 2008")]
  ready:=f!=nil && f.waiters==2
  s.mu.Unlock()
  if ready{break}
  if time.Now().After(deadline){t.Fatal("search did not coalesce")}
  time.Sleep(time.Millisecond)
 }
 cancelFirst()
 if err:=<-one;!errors.Is(err,context.Canceled){t.Fatal(err)}
 close(release)
 if err:=<-two;err!=nil{t.Fatal(err)}
 if _,err:=s.query(context.Background(),p,"film 2008");err!=nil || calls.Load()!=1{t.Fatal("expected one shared request")}
 s.resetProviders()
 last,cancelLast:=context.WithCancel(context.Background())
 defer cancelLast()
 three:=start(last)
 waitFor(started)
 cancelLast()
 if err:=<-three;!errors.Is(err,context.Canceled){t.Fatal(err)}
 waitFor(stopped)
 if s.providerHealth(p.ID)!="unknown"{t.Fatal("canceled requests should not alter health")}
}

func TestSearchV2HealthAndInvalidation(t *testing.T){
 var calls atomic.Int32
 server:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  calls.Add(1)
  if r.Header.Get("Authorization")=="Bearer fail"{http.Error(w,"busy",500);return}
  fmt.Fprint(w,`{"results":[],"hits":[]}`)
 }))
 defer server.Close()
 var s movieSearch
 p:=searchProvider{ID:"tmdb",URL:server.URL}
 if _,err:=s.query(context.Background(),p,"Film");err!=nil || s.providerHealth("tmdb")!="healthy"{t.Fatal(err)}
 p.Key="fail"
 for i:=1;i<=3;i++{
  if _,err:=s.query(context.Background(),p,"Film");err==nil{t.Fatal("credential change reused cached results")}
  if i<3 && s.providerHealth("tmdb")!="degraded"{t.Fatal("expected degraded status")}
 }
 if _,err:=s.query(context.Background(),p,"Film");err!=errSearchCooldown || s.providerHealth("tmdb")!="cooldown" || calls.Load()!=4{t.Error("expected cooldown")}
 p.ID="knaben"
 p.Key="other"
 if _,err:=s.query(context.Background(),p,"Film");err!=nil || calls.Load()!=5{t.Error("unrelated provider was blocked")}
 s.resetProviders()
 if s.providerHealth("tmdb")!="unknown"{t.Fatal("provider state persisted after reset")}
 if _,err:=s.query(context.Background(),p,"Film");err!=nil || calls.Load()!=6{t.Error("cache retained after reset")}
}

func TestSearchV2BoundedCache(t *testing.T){
 s:=movieSearch{pages:make(map[searchKey]searchPage)}
 now:=time.Now()
 for i:=0;i<=searchCacheLimit;i++{
  key:=providerSearchKey(searchProvider{ID:"tmdb"},fmt.Sprint(i))
  s.remember(key,searchPage{created:now.Add(time.Duration(i)),cost:500})
 }
 if len(s.pages)!=searchCacheLimit{t.Fatal("search state not bounded")}
 if _,ok:=s.pages[providerSearchKey(searchProvider{ID:"tmdb"},"0")];ok{t.Fatal("oldest cache entry not evicted")}
 s.remember(searchKey{},searchPage{created:now,cost:searchMemoryBytes})
 if s.bytes!=searchMemoryBytes || len(s.pages)!=1{t.Fatal("memory limit not enforced")}
}

func TestSearchV2ProviderBudget(t *testing.T){
 started:=make(chan struct{},searchProviderLimit)
 server:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  started<-struct{}{}
  <-r.Context().Done()
 }))
 defer server.Close()
 ctx,cancel:=context.WithCancel(context.Background())
 defer cancel()
 var s movieSearch
 p:=searchProvider{ID:"tmdb",URL:server.URL}
 results:=make(chan error,searchProviderLimit)
 for i:=0;i<searchProviderLimit;i++{
  go func(){_,err:=s.query(ctx,p,fmt.Sprintf("Title %d",i));results<-err}()
 }
 for i:=0;i<searchProviderLimit;i++{
  select{case <-started:case <-time.After(3*time.Second):t.Fatal("provider lookup timed out")}
 }
 limited,stop:=context.WithTimeout(ctx,30*time.Millisecond)
 defer stop()
 if _,err:=s.query(limited,p,"Canceled");err!=context.DeadlineExceeded{t.Fatal("queued request ignored cancellation")}
 if _,err:=s.query(ctx,p,"Extra");err!=errSearchBusy{t.Fatal("per-provider limit not enforced")}
 if s.providerHealth(p.ID)!="unknown"{t.Fatal("queue timeout affected upstream health")}
 s.resetProviders()
 for i:=0;i<searchProviderLimit;i++{
  if err:=<-results;!errors.Is(err,context.Canceled){t.Fatal(err)}
 }
 if s.providerHealth(p.ID)!="unknown"{t.Fatal("canceled work polluted provider status")}
}

func TestSearchV2DistinctBurst(t *testing.T){
 var active,peak atomic.Int32
 server:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  n:=active.Add(1)
  defer active.Add(-1)
  for old:=peak.Load();n>old;old=peak.Load(){if peak.CompareAndSwap(old,n){break}}
  time.Sleep(80*time.Millisecond)
  fmt.Fprint(w,`{"results":[],"hits":[]}`)
 }))
 defer server.Close()
 var s movieSearch
 p:=searchProvider{ID:"tmdb",URL:server.URL}
 results:=make(chan error,48)
 for i:=0;i<cap(results);i++{
  go func(){_,err:=s.query(context.Background(),p,fmt.Sprintf("Distinct %d",i));results<-err}()
 }
 for i:=0;i<cap(results);i++{
  if err:=<-results;err!=nil{t.Fatal(err)}
 }
 if peak.Load()>searchProviderLimit{t.Fatalf("peak %d exceeded limit",peak.Load())}
}
