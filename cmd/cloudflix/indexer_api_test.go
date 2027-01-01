package main

import (
 "context"
 "encoding/json"
 "fmt"
 "net/http"
 "net/http/httptest"
 "strings"
 "sync/atomic"
 "testing"
)

const indexerFixture=`{
 "definitionName":"internetarchive","name":"Internet Archive",
 "implementation":"Cardigann","configContract":"CardigannSettings",
 "protocol":"torrent","privacy":"public","supportsSearch":true,
 "indexerUrls":["https://archive.org/"],
 "capabilities":{"categories":[{"id":2000}]},
 "fields":[{"name":"definitionFile","value":"internetarchive"},
 {"name":"baseUrl","type":"select"},{"name":"torrentBaseSettings.preferMagnetUrl","type":"checkbox","value":false}],
 "tags":[3]
}`

func TestAutomaticIndexerSchema(t *testing.T){
 for _,pair:=range [][2]string{
  {"public","private"},{"torrent\"","usenet\""},{"2000","5000"},{"true","false"},
  {"archive.org","archive.org.invalid"},{"https://","http://"},{"CardigannSettings","OtherSettings"},
  {"\"value\":\"internetarchive\"","\"value\":\"other\""},
  {`"name":"baseUrl"`,`"name":"baseUrl","value":"http://127.0.0.1/"`},
  {`"name":"baseUrl"`,`"name":"baseUrl","privacy":"password"`},
  {`"fields":[`,`"fields":[{"name":"apiKey","type":"textbox"},`},
  {`"fields":[`,`"fields":[{"name":"info_flaresolverr","type":"info"},`},
  {`"fields":[`,`"fields":[{"name":"baseUrl"},`},
 }{
  bad:=strings.Replace(indexerFixture,pair[0],pair[1],1)
  if bad==indexerFixture{t.Fatal("bad test",pair)}
  if d,err:=indexerFromJSON(json.RawMessage(bad),4);err!=nil || d.body!=nil{t.Fatal(pair,err)}
 }
 const native=`{"name":"Knaben","definitionName":"Knaben","implementation":"Knaben","configContract":"NoAuthTorrentBaseSettings","indexerUrls":["https://knaben.org/"],"protocol":"torrent","privacy":"public","supportsSearch":true,"capabilities":{"categories":[{"id":2040}]},"fields":[{"name":"baseUrl"}]}`
 if d,err:=indexerFromJSON(json.RawMessage(native),4);err!=nil || d.body==nil{t.Fatal("rejected compatible native definition",err)}
}

func TestAutomaticIndexerLifecycle(t *testing.T){
 var calls atomic.Int32
 server:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  if r.Header.Get("X-Api-Key")!="local-secret" || strings.Contains(r.URL.String(),"local-secret"){t.Error("missing or leaked key")}
  calls.Add(1)
  switch r.Method+" "+r.URL.Path{
  case "GET /api/v1/appprofile":
   fmt.Fprint(w,`[{"id":1,"enableInteractiveSearch":false},{"id":4,"enableInteractiveSearch":true}]`)
  case "GET /api/v1/indexer/schema":
   fmt.Fprintf(w,`[{"definitionName":"other"},%s]`,indexerFixture)
  case "GET /api/v1/indexer":
   fmt.Fprint(w,`[{"name":"Existing","definitionName":"internetarchive","id":7,"enable":false},{"name":"[Cloudflix] Foreign","id":8,"definitionName":"private","enable":true}]`)
  case "POST /api/v1/indexer/test","POST /api/v1/indexer","PUT /api/v1/indexer/9":
   var data map[string]any
   if err:=json.NewDecoder(r.Body).Decode(&data);err!=nil{t.Error(err);w.WriteHeader(400);return}
   if data["name"]!="[Cloudflix] Internet Archive" || data["appProfileId"]!=float64(4) || data["enable"]!=(r.Method=="POST") || fmt.Sprint(data["tags"])!="[3]"{t.Error("unexpected settings")}
   fields:=data["fields"].([]any)
   if fields[1].(map[string]any)["value"]!="https://archive.org/" || fields[2].(map[string]any)["value"]!=true{t.Error("missing settings")}
   if strings.HasSuffix(r.URL.Path,"/test"){fmt.Fprint(w,"{}");return}
   if r.Method=="POST"{data["id"]=9;w.WriteHeader(201)}else{w.WriteHeader(202)}
   json.NewEncoder(w).Encode(data)
  default:t.Error("unexpected endpoint",r.URL.Path);w.WriteHeader(404)
  }
 }))
 defer server.Close()
 ctx:=context.Background()
 api:=indexerAPI{server.URL,"local-secret"}
 existing,err:=api.list(ctx)
 if err!=nil || len(existing)!=2 || existing[0].Enabled || existing[0].Definition!="internetarchive"{t.Fatal("missing manual sources",err)}
 for _,d:=range existing{
  if d.owned() || api.test(ctx,d)==nil || api.setEnabled(ctx,d,false)==nil{t.Fatal("managed an unowned indexer")}
 }
 candidates,err:=api.discover(ctx)
 if err!=nil || len(candidates)!=1{t.Fatal("expected a single candidate",err)}
 d:=candidates[0]
 if err=api.test(ctx,d);err!=nil{t.Fatal(err)}
 added,err:=api.add(ctx,d)
 if err!=nil || added.ID!=9 || !added.owned() || !added.Enabled{t.Fatal("creation failed",err)}
 if err=api.setEnabled(ctx,added,false);err!=nil{t.Fatal(err)}
 if calls.Load()!=6{t.Fatal("unexpected API call count",calls.Load())}
}

func TestAutomaticIndexerRejectsRedirects(t *testing.T){
 var followed atomic.Bool
 dest:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){followed.Store(true)}))
 defer dest.Close()
 ctx:=context.Background()
 for _,response:=range []string{"redirect","secret","null","[]{}",`[{"id":1},`}{
  source:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
   switch response{
   case "redirect":http.Redirect(w,r,dest.URL,307)
   case "secret":http.Error(w,"private details",500)
   default:fmt.Fprint(w,response)
   }
  }))
  rows,err:=(indexerAPI{source.URL,"secret"}).list(ctx)
  source.Close()
  if err!=errIndexerAPI || len(rows)>0 || followed.Load(){t.Fatal("unexpected indexer response",response)}
 }
}
