package main

import (
 "context"
 "encoding/json"
 "errors"
 "fmt"
 "net/http"
 "net/http/httptest"
 "strings"
 "sync/atomic"
 "testing"
 "time"
)

func TestHybridSearchProwlarr(t *testing.T){
 server:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  q:=r.URL.Query()
  if r.URL.Path!="/base/api/v1/search" || r.Header.Get("X-Api-Key")!="fixture-key" || q.Get("type")!="search" || q.Get("categories")!="2000" || q.Get("query")!="Big Buck Bunny 2008" || q.Get("limit")!="50" || strings.Contains(r.URL.String(),"fixture-key"){
   t.Error("incorrect Prowlarr request")
  }
  fmt.Fprintf(w,`[
   {"title":"Big Buck Bunny 2008 teaser 4K","indexer":"Clips","infoHash":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb","seeders":199},
   {"title":"Big.Buck.Bunny.2008.1080p.x264.AAC","protocol":"torrent","magnetUrl":"magnet:?xt=urn:btih:%s&xs=https://ignored.invalid/fixture-key","size":1000000,"seeders":10,"indexer":"Movies"},
   {"title":"Same release","infoHash":"%s","seeders":11,"indexer":"Movies Two"},
   {"title":"Hidden","protocol":"usenet","infoHash":"cccccccccccccccccccccccccccccccccccccccc"},
   {"title":"Hidden","downloadUrl":"https://ignored.invalid/fixture-key"},
   {"title":"Hidden fixture-key","infoHash":"dddddddddddddddddddddddddddddddddddddddd"}
  ]`,sampleMovieHash,strings.ToUpper(sampleMovieHash))
 }))
 defer server.Close()
 var s movieSearch
 p:=searchProvider{ID:"managed",Name:"Prowlarr",Kind:"prowlarr",Key:"fixture-key",URL:server.URL+"/base/"}
 hits,err:=s.query(context.Background(),p,"Big Buck Bunny 2008")
 if err!=nil || len(hits)!=2{t.Fatalf("unexpected results %d %v",len(hits),err)}
 h:=hits[0]
 if h.Hash!=sampleMovieHash || h.Provider!="Prowlarr · Movies Two" || h.Seeders!="11" || h.Size!=1000000 || h.Quality!="1080p" || h.Codec!="H.264" || h.Audio!="AAC" || h.Score<=hits[1].Score || hits[1].Score!=0{t.Error(h)}
 result,_:=json.Marshal(hits)
 for _,bad:=range []string{"ignored.invalid","fixture-key","Hidden","apikey="}{
  if strings.Contains(string(result),bad){t.Errorf("unexpected output %q",bad)}
 }
}

func TestHybridSearchReleaseLabels(t *testing.T){
 for _,tc:=range []struct{title,q,v,a string}{
  {"Film.2024.2160p.H.265.TrueHD","4K","HEVC","TrueHD"},
  {"Film_2024_720p_x264_AC3","720p","H.264","AC-3"},
  {"Film 2024 480p AV1 OPUS","480p","AV1","Opus"},
  {"Film 2024","","",""},
 }{
  h:=rankReleases([]searchHit{{Title:tc.title}},"indexer","Film (2024)","")[0]
  if h.Quality!=tc.q || h.Codec!=tc.v || h.Audio!=tc.a || h.Score<=0{t.Error(h)}
 }
 hits:=rankReleases([]searchHit{{Title:"Different 2024"},{Title:"Film 2023"},{Title:"Film 2024"}},"open","Film 2024","")
 if hits[0].Title!="Film 2024" || hits[0].Score<90 || hits[1].Score!=0 || hits[2].Score!=0{t.Fatal(hits)}
 rss:=`<rss><channel><item><title>Film</title><enclosure url="magnet:?xt=urn:btih:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAB"/></item></channel></rss>`
 hits,err:=readSearch("indexer",strings.NewReader(rss))
 if err!=nil || len(hits)!=1 || hits[0].Hash!="0000000000000000000000000000000000000001"{t.Fatal(hits,err)}
}

func TestHybridSearchCoalescing(t *testing.T){
 var calls atomic.Int32
 release:=make(chan struct{})
 started:=make(chan struct{},2)
 stopped:=make(chan struct{},2)
 server:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  call:=calls.Add(1)
  started<-struct{}{}
  if call>1{<-r.Context().Done();stopped<-struct{}{};return}
  select{
  case <-release:fmt.Fprint(w,`[]`)
  case <-r.Context().Done():stopped<-struct{}{}
  }
 }))
 defer server.Close()
 p:=searchProvider{ID:"one",Kind:"prowlarr",URL:server.URL}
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

func TestHybridSearchHealthAndInvalidation(t *testing.T){
 var calls atomic.Int32
 server:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  calls.Add(1)
  if r.Header.Get("X-Api-Key")=="fail"{http.Error(w,"busy",503);return}
  fmt.Fprint(w,`[]`)
 }))
 defer server.Close()
 var s movieSearch
 p:=searchProvider{ID:"one",Kind:"prowlarr",URL:server.URL}
 if _,err:=s.query(context.Background(),p,"Film");err!=nil || s.providerHealth("one")!="healthy"{t.Fatal(err)}
 p.Key="fail"
 for i:=1;i<=3;i++{
  if _,err:=s.query(context.Background(),p,"Film");err==nil{t.Fatal("credential change reused cached results")}
  if i<3 && s.providerHealth("one")!="degraded"{t.Fatal("expected degraded status")}
 }
 if _,err:=s.query(context.Background(),p,"Film");err!=errSearchCooldown || s.providerHealth("one")!="cooldown" || calls.Load()!=4{t.Error("expected cooldown")}
 p.ID="two"
 p.Key="other"
 if _,err:=s.query(context.Background(),p,"Film");err!=nil || calls.Load()!=5{t.Error("unrelated provider was blocked")}
 s.resetProviders()
 if s.providerHealth("one")!="unknown"{t.Fatal("provider state persisted after reset")}
 if _,err:=s.query(context.Background(),p,"Film");err!=nil || calls.Load()!=6{t.Error("cache retained after reset")}
}

func TestHybridSearchBoundedCacheAndFallback(t *testing.T){
 var s movieSearch
 ctx:=context.Background()
 local:=searchProvider{ID:"open",Name:"Open Movies",Kind:"open"}
 if _,err:=s.query(ctx,local,"Initial");err!=nil{t.Fatal(err)}
 for i:=0;i<searchRequestLimit;i++{s.network<-struct{}{}}
 hits,err:=s.query(ctx,local,"Sintel 2010")
 if err!=nil || len(hits)==0 || hits[0].Provider!=local.Name || hits[0].Score<90{t.Fatal("local catalog starved by network load")}
 for i:=0;i<searchCacheLimit;i++{
  if _,err:=s.query(ctx,local,fmt.Sprintf("Example %d",i));err!=nil{t.Fatal(err)}
 }
 s.mu.Lock()
 defer s.mu.Unlock()
 if len(s.pages)!=searchCacheLimit || len(s.flights)!=0{t.Fatal("search state not bounded")}
 if _,ok:=s.pages[providerSearchKey(local,"Sintel 2010")];ok{t.Fatal("oldest cache entry not evicted")}
}

func TestHybridSearchProviderBudget(t *testing.T){
 started:=make(chan struct{},searchProviderLimit)
 server:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  started<-struct{}{}
  <-r.Context().Done()
 }))
 defer server.Close()
 ctx,cancel:=context.WithCancel(context.Background())
 defer cancel()
 var s movieSearch
 p:=searchProvider{ID:"remote",Kind:"prowlarr",URL:server.URL}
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

func TestHybridSearchDistinctBurst(t *testing.T){
 var active,peak atomic.Int32
 server:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  n:=active.Add(1)
  defer active.Add(-1)
  for old:=peak.Load();n>old;old=peak.Load(){if peak.CompareAndSwap(old,n){break}}
  time.Sleep(80*time.Millisecond)
  fmt.Fprint(w,`[]`)
 }))
 defer server.Close()
 var s movieSearch
 p:=searchProvider{ID:"remote",Kind:"prowlarr",URL:server.URL}
 results:=make(chan error,48)
 for i:=0;i<cap(results);i++{
  go func(){_,err:=s.query(context.Background(),p,fmt.Sprintf("Distinct %d",i));results<-err}()
 }
 for i:=0;i<cap(results);i++{
  if err:=<-results;err!=nil{t.Fatal(err)}
 }
 if peak.Load()>searchProviderLimit{t.Fatalf("peak %d exceeded limit",peak.Load())}
}
