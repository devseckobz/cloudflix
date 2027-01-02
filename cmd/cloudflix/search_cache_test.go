package main

import (
 "context"
 "encoding/json"
 "errors"
 "fmt"
 "net/http"
 "net/http/httptest"
 "path/filepath"
 "strings"
 "sync/atomic"
 "testing"
 "time"
)

const v2Fixture=`{"hits":[{"title":"Sintel 2010 1080p H264 AAC MP4","hash":"1234567890abcdef1234567890abcdef12345678","seeders":8}]}`

func TestSearchV2CacheLifetimes(t *testing.T){
 now:=time.Now()
 for _,c:=range []struct{source string;ttl time.Duration}{{"tmdb",30*time.Minute},{"knaben",15*time.Minute}}{
  k:=searchKey{provider:c.source}
  page:=newSearchPage(k,[]searchHit{{Title:"Sintel"}},now)
  if page.expires.Sub(now)!=c.ttl || !page.usable(now.Add(23*time.Hour)) || page.usable(now.Add(24*time.Hour)){t.Fatal("incorrect lifetime",c.source)}
  empty:=newSearchPage(k,nil,now)
  if empty.hits==nil || !empty.usable(now.Add(time.Minute)) || empty.usable(now.Add(2*time.Minute)){t.Fatal("empty result cannot be served stale")}
 }
}

func TestSearchV2PersistentCache(t *testing.T){
 var calls atomic.Int32
 server:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  if calls.Add(1)>1{w.Header().Set("Retry-After","75");w.WriteHeader(429);return}
  fmt.Fprint(w,v2Fixture)
 }))
 defer server.Close()
 path:=filepath.Join(t.TempDir(),"search.db")
 p:=searchProvider{ID:"knaben",URL:server.URL}
 query:="Sintel 2010"
 ctx:=context.Background()
 var first movieSearch
 if err:=first.openDisk(path);err!=nil{t.Fatal(err)}
 if page,err:=first.query(ctx,p,query);err!=nil || len(page.hits)!=1{t.Fatal(err)}
 first.writes.Lock()
 if err:=first.disk.Close();err!=nil{t.Fatal(err)}
 first.writes.Unlock()
 var s movieSearch
 if err:=s.openDisk(path);err!=nil{t.Fatal(err)}
 defer s.disk.Close()
 if page,err:=s.query(ctx,p,query);err!=nil || len(page.hits)!=1 || calls.Load()!=1{t.Fatal("cache did not survive restart",err)}
 if s.entryCount()!=1{t.Fatal("missing entry")}
 s.mu.Lock()
 clear(s.pages)
 s.bytes=0
 s.mu.Unlock()
 if _,err:=s.disk.Exec("UPDATE pages SET created=?",time.Now().Add(-time.Hour).UnixMilli());err!=nil{t.Fatal(err)}
 page,err:=s.query(ctx,p,query)
 if err!=nil || len(page.hits)!=1 || time.Now().Before(page.expires) || s.providerHealth("knaben")!="cooldown"{t.Fatal("stale fallback",err)}
 if _,err=s.query(ctx,p,query);err!=nil || calls.Load()!=2{t.Fatal("cooldown missed saved page")}
 if err=s.clearCache();err!=nil || s.entryCount()!=0{t.Fatal("clear failed",err)}
 if _,err=s.query(ctx,p,query);err!=errSearchCooldown || calls.Load()!=2{t.Fatal("clear bypassed cooldown")}
}

func TestSearchV2RetryAfter(t *testing.T){
 now:=time.Now().UTC().Truncate(time.Second)
 for _,c:=range []struct{status int;header string;seconds int}{{403,"",300},{429,"1",30},{429,"80",80},{503,now.Add(time.Hour).Format(http.TimeFormat),3600}}{
  e:=&searchHTTPError{c.status,c.header}
  if e.pause(now).Sub(now)!=time.Duration(c.seconds)*time.Second || retrySearch(e){t.Fatal(c)}
 }
}

func TestSearchV2OriginalAndRetry(t *testing.T){
 var calls atomic.Int32
 terms:=[]string{"Short Movie 2010","Short Movie","Short Movie","Sintel 2010"}
 server:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  i:=int(calls.Add(1))-1
  if i>=len(terms) || r.URL.Query().Get("q")!=terms[i]{t.Error("unexpected lookup",r.URL);w.WriteHeader(400);return}
  switch i{
  case 0,2:fmt.Fprint(w,`{"hits":[]}`)
  case 1:w.WriteHeader(502)
  case 3:fmt.Fprint(w,v2Fixture)
  }
 }))
 defer server.Close()
 var s movieSearch
 p:=searchProvider{ID:"knaben",URL:server.URL,Original:"Sintel"}
 page,err:=s.query(context.Background(),p,terms[0])
 if err!=nil || len(page.hits)!=1 || calls.Load()!=4{t.Fatal(err,calls.Load())}
}

func TestSearchV2ClearInflight(t *testing.T){
 started:=make(chan struct{})
 server:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  close(started)
  <-r.Context().Done()
 }))
 defer server.Close()
 var s movieSearch
 done:=make(chan error,1)
 go func(){_,err:=s.query(context.Background(),searchProvider{ID:"knaben",URL:server.URL},"Sintel");done<-err}()
 select{case <-started:case <-time.After(2*time.Second):t.Fatal("request missing")}
 if err:=s.clearCache();err!=nil{t.Fatal(err)}
 if !errors.Is(<-done,context.Canceled) || s.entryCount()!=0{t.Fatal("request survived clear")}
}

func TestSearchV2Preferences(t *testing.T){
 db:=testPINDB(t)
 if err:=ensureSettingsSchema(db);err!=nil{t.Fatal(err)}
 dir:=t.TempDir()
 a:=&application{db:db,dataDir:dir}
 if err:=a.initSearch();err!=nil{t.Fatal(err)}
 if a.search.disk==nil{t.Fatal("cache missing")}
 post:=func(body string,want int){
  t.Helper()
  w:=httptest.NewRecorder()
  a.setSearchProvider(w,httptest.NewRequest("POST","/api/search-providers",strings.NewReader(body)))
  if w.Code!=want || strings.Contains(w.Body.String(),"secret"){t.Fatalf("preferences %d %s",w.Code,w.Body.String())}
 }
 post(`{"url":"https://example.invalid/","key":"secret"}`,400)
 post(`{"clearCache":true,"enabled":true}`,400)
 post(`{"enabled":true,"preferredQuality":"invalid","preferDirect":false,"hideUnseeded":false}`,400)
 post(`{"clearCache":true}`,200)
 post(`{"enabled":false,"preferredQuality":"4K","preferDirect":false,"hideUnseeded":false}`,200)
 a.search.disk.Close()
 a=&application{db:db,dataDir:dir}
 if err:=a.initSearch();err!=nil{t.Fatal(err)}
 defer a.search.disk.Close()
 if a.preferences.get()!=(searchOptions{false,"4K",false,false}){t.Fatal("preferences reset")}
 for _,id:=range []string{"tmdb","knaben"}{
  r:=httptest.NewRequest("GET","/?q=Sintel",nil)
  r.SetPathValue("source",id)
  w:=httptest.NewRecorder()
  a.searchMovies(w,r)
  var out map[string]bool
  if w.Code!=200 || json.Unmarshal(w.Body.Bytes(),&out)!=nil || !out["unconfigured"]{t.Fatal("disabled search",id)}
 }
 if safeMovieQuery("Sintel\x00original") || safeMovieQuery("https://example.org/") || safeMovieQuery("magnet:?xt=urn:btih:"){t.Fatal("unsafe query accepted")}
}
