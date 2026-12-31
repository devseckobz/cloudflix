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
  case "/archive":
   if !strings.Contains(q.Get("q"),`title:("Big" AND "Buck" AND "Bunny")`) || !strings.Contains(q.Get("q"),"year:2008") || q.Get("output")!="json"{t.Error(q)}
   fmt.Fprintf(w,`{"response":{"docs":[
    {"title":["Unexpected metadata"]},
    {"title":"Big Buck Bunny trailer","year":"2008","btih":"abcdef0123456789abcdef0123456789abcdef01","licenseurl":"https://creativecommons.org/licenses/by/3.0/","identifier":"trailer"},
    {"title":"Big Buck Bunny","year":2008,"btih":"%s","licenseurl":"https://creativecommons.org/licenses/by/3.0/","identifier":"bunny"}
   ]}}`,sampleMovieHash)
  case "/fail":http.Error(w,"private upstream message",429)
  case "/redirect":http.Redirect(w,r,"/tmdb",302)
  }
 }))
 defer server.Close()
 for _,source:=range []string{"tmdb","archive"}{
  hits,err:=findMovies(context.Background(),source,server.URL+"/"+source,"Big Buck Bunny (2008)","fixture")
  if err!=nil || len(hits)==0 || hits[0].Year!="2008" || hits[0].Title!="Big Buck Bunny"{t.Fatalf("%s: %+v %v",source,hits,err)}
  if source=="archive" && len(hits)!=2{t.Fatal(hits)}
  hit:=hits[0]
  if source=="tmdb"{
   if hit.Magnet!="" || hit.Poster!="/bunny.jpg" || hit.Rating!=7.5{t.Fatal(hit)}
  }else{
   spec,err:=metadataSpec(hit.Magnet)
   if err!=nil || spec.InfoHash.HexString()!=sampleMovieHash || !spec.DisallowDataDownload || !strings.Contains(hit.Magnet,"bunny_archive.torrent"){t.Fatal(hit,err)}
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
  if q.Get("apikey")!="fixture" || q.Get("cat")!="2000" || q.Get("q")!="Big Bunny"{t.Error("incorrect Torznab request")}
  fmt.Fprintf(w,`<rss xmlns:torznab="http://torznab.com/schemas/2015/feed"><channel>
   <item><title>Bunny</title><size>123</size><torznab:attr name="seeders" value="15"/><torznab:attr name="magneturl" value="magnet:?xt=urn:btih:%s&amp;xs=https://ignored.invalid/fixture"/></item>
   <item><title>Duplicate</title><torznab:attr name="infohash" value="%s"/></item>
   <item><title>Bad</title><link>https://ignored.invalid</link></item>
  </channel></rss>`,sampleMovieHash,sampleMovieHash)
 }))
 defer server.Close()
 t.Setenv("CLOUDFLIX_TORZNAB_URL",server.URL)
 t.Setenv("CLOUDFLIX_TORZNAB_KEY","fixture")
 a:=&application{}
 for _,query:=range []string{"Big++Bunny","big+bunny"}{
  r:=httptest.NewRequest("GET","/api/search/indexer?q="+query,nil)
  r.SetPathValue("source","indexer")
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
 hits,err:=readSearch("archive",strings.NewReader(`{"response":{"docs":[{"identifier":"bunny","title":"Unlicensed","btih":"`+sampleMovieHash+`"},{"identifier":"bunny","title":"Invalid","btih":"1234","licenseurl":"https://creativecommons.org/licenses/by/3.0/"}]}}`))
 if err!=nil || len(hits)!=0{t.Fatal(hits,err)}
 for _,source:=range []string{"tmdb","archive","indexer"}{
  if _,err:=readSearch(source,strings.NewReader("not a search response"));err==nil{t.Fatal(source)}
 }
}
