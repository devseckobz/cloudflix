package main

import (
 "context"
 "database/sql"
 "net/http"
 "net/http/httptest"
 "os"
 "path/filepath"
 "strings"
 "testing"
)

func providerCall(handler http.HandlerFunc,body string)*httptest.ResponseRecorder{
 method:="POST"
 if body==""{method="GET"}
 w:=httptest.NewRecorder()
 handler(w,httptest.NewRequest(method,"/",strings.NewReader(body)))
 return w
}

func TestSearchProviderRegistry(t *testing.T){
 t.Setenv("CLOUDFLIX_TORZNAB_URL","https://private.invalid/api")
 t.Setenv("CLOUDFLIX_TORZNAB_KEY","private-key")
 t.Setenv("CLOUDFLIX_PROWLARR_URL","http://private.invalid:9696")
 t.Setenv("CLOUDFLIX_PROWLARR_KEY","private-token")
 t.Setenv("CLOUDFLIX_SEARCH_PROVIDERS",`[
  {"id":"one","kind":"indexer","url":"http://private.invalid/1","name":"Films","key":"private-extra"},
  {"id":"two","kind":"indexer","url":"https://private.invalid/api","name":"Duplicate"},
  {"id":"../bad","kind":"indexer","url":"https://private.invalid","name":"Invalid"},
  {"id":"file","kind":"indexer","url":"file:///tmp/example","name":"Local"}
 ]`)
 db,err:=sql.Open("sqlite",":memory:")
 if err!=nil{t.Fatal(err)}
 defer db.Close()
 db.SetMaxOpenConns(1)
 if err=ensureSettingsSchema(db);err!=nil{t.Fatal(err)}
 a:=&application{db:db}
 w:=providerCall(a.searchProviders,"")
 if w.Code!=200 || strings.Contains(w.Body.String(),"private") || len(a.providers.list)!=5{t.Fatal("unexpected settings or exposed credentials")}
 for _,id:=range []string{"open","archive","indexer","prowlarr","custom-one"}{
  if p,ok:=a.lookupSearchProvider(id);!ok || !p.Enabled{t.Fatal(id)}
 }
 for req,want:=range map[string]int{
  `{"id":"archive"}`:400,
  `{"id":"archive","enabled":false,"url":"http://localhost"}`:400,
  `{"id":"managed","enabled":true}`:404,
  `{"id":"unknown","enabled":false}`:404,
 }{
  if got:=providerCall(a.setSearchProvider,req);got.Code!=want{t.Fatal(req,got.Code)}
 }
 p,_:=a.lookupSearchProvider("open")
 if _,err:=a.search.query(context.Background(),p,"Sintel");err!=nil{t.Fatal(err)}
 w=providerCall(a.setSearchProvider,`{"id":"open","enabled":false}`)
 if w.Code!=200 || len(a.search.pages)!=0{t.Fatal(w.Code,"did not clear cache")}
 b:=&application{db:db}
 if p,ok:=b.lookupSearchProvider("open");!ok || p.Enabled{t.Fatal("lost saved setting")}
}

func TestManagedSearchLifecycle(t *testing.T){
 a:=&application{dataDir:t.TempDir()}
 a.initSearchProviders()
 action:=func(name string,want int){
  t.Helper()
  w:=providerCall(a.manageProwlarr,`{"action":"`+name+`"}`)
  if w.Code!=want{t.Fatal(name,w.Code,w.Body.String())}
 }
 action("enable",503)
 dir:=t.TempDir()
 file:=func(name,value string)string{
  path:=filepath.Join(dir,name)
  if err:=os.WriteFile(path,[]byte(value),0600);err!=nil{t.Fatal(err)}
  return path
 }
 a.providers.helper=prowlarrHelper{file("unit",""),file("worker",""),dir}
 action("install",400)
 action("update",409)
 action("enable",200)
 action("disable",409)
 path:=a.prowlarrRequestPath()
 raw,err:=os.ReadFile(path)
 if err!=nil || string(raw)!="enable\n"{t.Fatal("missing request",err)}
 if f,err:=os.Stat(path);err!=nil || f.Mode().Perm()!=0600{t.Fatal("bad request mode")}
 if err:=os.Remove(path);err!=nil{t.Fatal(err)}
 file("status.json","{")
 if info,_:=a.managedStatus();info.State!="error"{t.Fatal(info)}
 file("status.json",`{"state":"success","enabled":true,"version":"3","message":"private"}`)
 if _,ok:=a.lookupSearchProvider("managed");ok{t.Fatal("missing key accepted")}
 key:=strings.Repeat("ab",16)
 file("api-key",key+"\n")
 if p,ok:=a.lookupSearchProvider("managed");!ok || p.Key!=key || !p.Enabled{t.Fatal("expected active provider")}
 view:=providerCall(a.searchProviders,"").Body.String()
 if strings.Contains(view,key)||strings.Contains(view,"private")||!strings.Contains(view,`"id":"managed"`){t.Fatal("invalid managed view")}
 action("update",200)
}

func TestOpenFilmMetadata(t *testing.T){
 for _,film:=range openFilms{
  hits:=openMovieHits(film.title+" ("+film.year+")")
  if len(hits)!=1 || hits[0].Size<=0{t.Fatal(film.title)}
  spec,err:=metadataSpec(hits[0].Magnet)
  if err!=nil || spec.InfoHash.HexString()!=film.hash || !spec.DisallowDataDownload{t.Fatal("invalid metainfo",film.title,err)}
 }
 if len(openMovieHits("Sintel 2023"))!=0 || len(openMovieHits("Big"))!=0 || len(openMovieHits("Cosmos Laundromat: First Cycle 2015"))!=1{t.Fatal("unexpected catalog match")}
}
