package main

import (
 "context"
 "errors"
 "fmt"
 "net/http"
 "net/http/httptest"
 "strings"
 "sync/atomic"
 "testing"
 "time"
)

func TestKnabenMovieLookup(t *testing.T){
 var calls atomic.Int32
 srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  q:=r.URL.Query()
  if r.Method!="GET" || q.Get("o")!="seeders" || !q.Has("dead") || q.Has("xxx") || q.Has("unsafe") || q.Has("apikey"){t.Error(q)}
  switch calls.Add(1){
  case 1:
   if q.Get("q")!="Sintel 2010"{t.Error(q)}
   fmt.Fprintf(w,`{"hits":[{"title":"Sintel 2010 teaser","hash":"%s"}]}`,sampleMovieHash)
  case 2:
   if q.Get("q")!="Sintel"{t.Error(q)}
   fmt.Fprintf(w,`{"hits":[
    {"title":"Sintel 2026","hash":"%s","seeders":500},
    {"title":"Sintel.1080p.x264.AAC.MP4","hash":"%s","magnetUrl":"magnet:?xt=urn:btih:%s&tr=http://untrusted&x.pe=127.0.0.1:1&xs=https://untrusted","seeders":500,"bytes":322667030,"date":"2024-06-15T08:48:29+00:00","categoryId":[3001000,3000000]},
    {"title":"Sintel 1080p","hash":"%s","seeders":0}
   ]}`,sampleMovieHash,sampleMovieHash,sampleMovieHash,sampleMovieHash)
  default:t.Error("extra provider request")
  }
 }))
 defer srv.Close()
 hits,err:=findMovies(context.Background(),"knaben",srv.URL,"Sintel 2010","")
 if err!=nil || len(hits)!=1 || calls.Load()!=2{t.Fatal(err,hits)}
 h:=hits[0]
 if h.Seeders!="500" || h.Size!=322667030 || h.Published!=time.Date(2024,6,15,8,48,29,0,time.UTC).Unix() || h.Playback!="direct" || h.Hash!=sampleMovieHash{t.Fatal(h)}
 if strings.Contains(h.Magnet,"untrusted") || strings.Contains(h.Magnet,"127.0.0.1"){t.Fatal(h.Magnet)}
}

func TestKnabenPlaybackAndMatching(t *testing.T){
 for _,tc:=range []struct{title,q,v,a,play string}{
  {"Film.2024.2160p.H.265.TrueHD","4K","HEVC","TrueHD","device"},
  {"Film_2024_720p_x264_AC3","720p","H.264","AC-3","audio"},
  {"Film 2024 480p AV1 OPUS","480p","AV1","Opus","device"},
  {"Film 2024 1080p AVC AAC MKV","1080p","H.264","AAC","remux"},
  {"Film_2024_1080p_AVC_AAC_MKV","1080p","H.264","AAC","remux"},
  {"Film 2024 1080p x264 AAC5.1.mp4","1080p","H.264","AAC","direct"},
  {"Film 2024","","","","unknown"},
 }{
  hits:=rankReleases([]searchHit{{Title:tc.title}},"Film (2024)")
  if len(hits)!=1{t.Fatal(tc)}
  h:=hits[0]
  if h.Quality!=tc.q || h.Codec!=tc.v || h.Audio!=tc.a || h.Playback!=tc.play || h.Score<=0 || h.Score>100{t.Error(h)}
 }
 for _,bad:=range []string{"Different 2024","Film 2023","Filming 2024","Film 2 2024","Film.2024.S01E03","Film 2024 soundtrack","Film 2024.mp4.exe","Film 2024 collection","Film 2024 trailer","Film 2024.webm"}{
  if len(rankReleases([]searchHit{{Title:bad}},"Film 2024"))!=0{t.Error("unexpected match",bad)}
 }
 for _,name:=range []string{"2001 A Space Odyssey 1968","Trailer Park 2020","1984 1984","千と千尋の神隠し 2001"}{
  if len(rankReleases([]searchHit{{Title:name+" 1080p"}},name))!=1{t.Error("missing match",name)}
 }
 best:=searchHit{Title:"Film 2024 1080p x264 AAC mp4",Seeders:"800",Published:time.Now().Unix(),Size:1<<30}
 hits:=rankReleases([]searchHit{{Title:"Film 2024",Seeders:"0"},{Title:"Film 2024 4K HEVC",Seeders:"25"},best},"Film 2024")
 if len(hits)!=3 || hits[0].Score!=100 || hits[0].Title!=best.Title || hits[2].Seeders!="0"{t.Fatal(hits)}
 best.Hash=sampleMovieHash
 best.Seeders="0"
 live:=searchHit{Title:"Film 2024",Seeders:"1",Hash:best.Hash}
 hits=rankReleases([]searchHit{best,live},"Film 2024")
 if len(hits)!=1 || hits[0].Seeders!="1"{t.Fatal(hits)}
}

func TestKnabenShortTitles(t *testing.T){
 for _,tc:=range []struct{query,release string;want bool}{
  {"Up 2009","Up in the Air (2009) 1080p",false},
  {"Up 2009","Never Give Up 2009",false},
  {"It 2017","It Comes at Night 2017",false},
  {"Up 2009","Up.2009.1080p.AAC",true},
  {"It 2017","[Group] It 2017",true},
  {"Her 2013","Her 1080p BluRay",true},
  {"Up 2009","Up",true},
 }{
  hits:=rankReleases([]searchHit{{Title:tc.release}},tc.query)
  if (len(hits)==1)!=tc.want{t.Error(tc)}
 }
}

func TestKnabenInvalidRows(t *testing.T){
 hash:=sampleMovieHash
 for _,test:=range [][2]string{
  {"","https://example.org"},{"","magnet:?xt=urn:btih:bad"},{hash,"magnet:?xt=urn:btih:"+strings.Repeat("a",40)},
  {"bad","magnet:?xt=urn:btih:"+hash},{strings.Repeat("0",40),""},
  {"","magnet:?xt=urn:btih:"+hash+"&xt=urn:btih:"+strings.Repeat("a",40)},
 }{
  if knabenHash(test[0],test[1])!=""{t.Error(test)}
 }
 if knabenHash("","magnet:?xt=urn:btih:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAB")!="0000000000000000000000000000000000000001"{t.Fatal("base32 hash")}
 for _,bad:=range []string{`null`,`{}`,`{"hits":null}`,`{"hits":[]}{}`,`{"hits":[]}`+strings.Repeat(" ",1<<20)}{
  if _,err:=readSearch("knaben",strings.NewReader(bad));err==nil{t.Error("invalid response accepted")}
 }
 for _,row:=range []string{`"title":"Film","bytes":-1`,`"title":"Film","seeders":-1`,`"title":"Film https://bad"`,`"title":"Film\u202e"`}{
  hits,err:=readSearch("knaben",strings.NewReader(`{"hits":[{`+row+`,"hash":"`+hash+`"}]}`))
  if err!=nil || len(hits)!=0{t.Error(row,hits,err)}
 }
}

func TestKnabenFallbackThrottle(t *testing.T){
 var count atomic.Int32
 srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  if count.Add(1)==1{fmt.Fprint(w,`{"hits":[]}`);return}
  w.Header().Set("Retry-After","59")
  http.Error(w,"private",429)
 }))
 defer srv.Close()
 _,err:=findMovies(context.Background(),"knaben",srv.URL,"Film 2008","")
 var upstream *searchHTTPError
 if !errors.As(err,&upstream) || upstream.status!=429 || upstream.retryAfter!="59" || count.Load()!=2{t.Fatal(err)}
}

func TestKnabenTMDBOriginalTitle(t *testing.T){
 hits,err:=readSearch("tmdb",strings.NewReader(`{"results":[{"title":"Spirited Away","original_title":"千と千尋の神隠し"},{"title":"Bunny","original_title":"Bunny"}]}`))
 if err!=nil || len(hits)!=2 || hits[0].OriginalTitle!="千と千尋の神隠し" || hits[1].OriginalTitle!=""{t.Fatal(hits,err)}
}
