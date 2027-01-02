package main

import (
 "context"
 "fmt"
 "net/http"
 "net/http/httptest"
 "strings"
 "sync/atomic"
 "testing"
)

const sampleMovieHash="0123456789abcdef0123456789abcdef01234567"

func TestOnlineSearchSources(t *testing.T){
 server:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  q:=r.URL.Query()
  switch r.URL.Path{
  case "/tmdb":
   if q.Get("year")!="2008" || q.Get("query")!="Big Buck Bunny" || q.Get("include_adult")!="false" || r.Header.Get("Authorization")!="Bearer fixture"{t.Error("incorrect TMDB request")}
   fmt.Fprint(w,`{"results":[{"title":"Big Buck Bunny","poster_path":"/bunny.jpg","release_date":"2008-04-10","vote_average":7.5,"genre_ids":[16]}]}`)
  case "/knaben":
   if q.Get("q")!="Big Buck Bunny 2008" || q.Get("c")!="3000000" || q.Get("o")!="seeders" || r.Header.Get("Authorization")!=""{t.Error(q)}
   fmt.Fprintf(w,`{"hits":[
    {"title":["Unexpected metadata"]},
    {"title":"Big Buck Bunny trailer","hash":"abcdef0123456789abcdef0123456789abcdef01"},
    {"title":"Big Buck Bunny 2008","hash":"%s"}
   ]}`,sampleMovieHash)
  case "/fail":http.Error(w,"private upstream message",429)
  case "/redirect":http.Redirect(w,r,"/tmdb",302)
  }
 }))
 defer server.Close()
 for _,source:=range []string{"tmdb","knaben"}{
  hits,err:=findMovies(context.Background(),source,server.URL+"/"+source,"Big Buck Bunny (2008)","fixture")
  want:="Big Buck Bunny"
  if source=="knaben"{want+=" 2008"}
  if err!=nil || len(hits)==0 || hits[0].Year!="2008" || hits[0].Title!=want{t.Fatalf("%s: %+v %v",source,hits,err)}
  if source=="knaben" && len(hits)!=1{t.Fatal(hits)}
  hit:=hits[0]
  if source=="tmdb"{
   if hit.Magnet!="" || hit.Poster!="/bunny.jpg" || hit.Rating!=7.5{t.Fatal(hit)}
  }else{
   spec,err:=metadataSpec(hit.Magnet)
   if err!=nil || spec.InfoHash.HexString()!=sampleMovieHash || !spec.DisallowDataDownload || len(spec.Sources)!=0{t.Fatal(hit,err)}
  }
 }
 for _,path:=range []string{"/redirect","/fail"}{
  if _,err:=findMovies(context.Background(),"tmdb",server.URL+path,"Bunny","fixture");err==nil || strings.Contains(err.Error(),"private"){t.Fatal(err)}
 }
}

func TestOnlineSearchIndexerAndCache(t *testing.T){
 var calls atomic.Int32
 server:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  calls.Add(1)
  q:=r.URL.Query()
  if q.Get("apikey")!="" || q.Get("c")!="3000000" || q.Get("q")!="Big Bunny"{t.Error("incorrect Knaben request")}
  fmt.Fprintf(w,`{"hits":[
   {"title":"Big Bunny","bytes":123,"seeders":15,"magnetUrl":"magnet:?xt=urn:btih:%s&xs=https://ignored.invalid/fixture"},
   {"title":"Big Bunny","hash":"%s","seeders":1},
   {"title":"Big Bunny","magnetUrl":"https://ignored.invalid"}
  ]}`,sampleMovieHash,sampleMovieHash)
 }))
 defer server.Close()
 a:=&application{}
 a.search.endpoint=server.URL
 for _,query:=range []string{"Big++Bunny","big+bunny"}{
  r:=httptest.NewRequest("GET","/api/search/knaben?q="+query,nil)
  r.SetPathValue("source","knaben")
  w:=httptest.NewRecorder()
  a.searchMovies(w,r)
  body:=w.Body.String()
  if w.Code!=200 || !strings.Contains(body,`"seeders":"15"`) || strings.Count(body,`"magnet":`)!=1 || strings.Contains(body,"fixture"){t.Fatal(body)}
 }
 if calls.Load()!=1{t.Fatal("cache miss")}
}

func TestOnlineSearchBadInputs(t *testing.T){
 a:=&application{engine:&engine{}}
 for _,query:=range []string{"ab","...","magnet:?xt=urn:btih:","https://example.org",strings.Repeat("a",401)}{
  r:=httptest.NewRequest("GET","/api/search/tmdb?q="+query,nil)
  r.SetPathValue("source","tmdb")
  w:=httptest.NewRecorder()
  a.searchMovies(w,r)
  if w.Code!=400{t.Fatal(w.Code)}
 }
 hits,err:=readSearch("knaben",strings.NewReader(`{"hits":[{"title":"Bad category","categoryId":[2000000],"hash":"`+sampleMovieHash+`"},{"title":"Invalid","hash":"1234"}]}`))
 if err!=nil || len(hits)!=0{t.Fatal(hits,err)}
 for _,source:=range []string{"tmdb","knaben"}{
  if _,err:=readSearch(source,strings.NewReader("not a search response"));err==nil{t.Fatal(source)}
 }
}
