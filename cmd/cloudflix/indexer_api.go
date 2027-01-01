package main

import (
 "bytes"
 "context"
 "encoding/json"
 "errors"
 "io"
 "net/http"
 "net/url"
 "slices"
 "strconv"
 "strings"
 "time"
)

// Only the managed loopback instance receives configuration requests. Never
// use operator-supplied search endpoints, credentials or browser parameters.
type indexerAPI struct{url,key string}
type indexerDefinition struct{
 ID int
 Definition,Name string
 Enabled bool
 body json.RawMessage
}

const indexerPrefix="[Cloudflix] "
func (d indexerDefinition) owned()bool{return strings.HasPrefix(d.Name,indexerPrefix)}

var errIndexerAPI=errors.New("managed indexer request failed")

// An explicit definition and origin pair avoids silently enrolling mirrors,
// local services, private trackers or unrelated sources added to the feed.
// Definitions are supplied by Prowlarr, never downloaded by Cloudflix.
var publicIndexers=map[string]string{
 "internetarchive":"https://archive.org/",
 "Knaben":"https://knaben.org/",
 "SubsPlease":"https://subsplease.org/",
 "bangumi-moe":"https://bangumi.moe/",
 "nyaasi":"https://nyaa.si/",
 "limetorrents":"https://www.limetorrents.fun/",
 "magnetcat":"https://magnetcatcat.com/",
 "rutor":"https://rutor.info/",
 "zamundalife":"https://zamunda.life/",
}

func (api indexerAPI) call(ctx context.Context,method,path string,body []byte,read func(*json.Decoder)error)error{
 u,err:=url.Parse(api.url)
 if err!=nil || u.Scheme!="http" || u.Hostname()!="127.0.0.1" || u.User!=nil || u.Path!="" || u.RawQuery!="" || u.Fragment!="" || api.key==""{return errIndexerAPI}
 ctx,cancel:=context.WithTimeout(ctx,12*time.Second)
 defer cancel()
 req,err:=http.NewRequestWithContext(ctx,method,api.url+"/api/v1/"+path,bytes.NewReader(body))
 if err!=nil{return errIndexerAPI}
 req.Header.Set("X-Api-Key",api.key)
 if body!=nil{req.Header.Set("Content-Type","application/json")}
 // searchHTTP rejects redirects. Don't propagate upstream errors or response
 // bodies, which may contain settings for unrelated, authenticated sources.
 res,err:=searchHTTP.Do(req)
 if err!=nil{return errIndexerAPI}
 defer res.Body.Close()
 if res.StatusCode<200 || res.StatusCode>=300{return errIndexerAPI}
 limit:=int64(1<<20)
 if path=="indexer/schema" || (path=="indexer" && method=="GET"){limit=16<<20}
 r:=&io.LimitedReader{R:res.Body,N:limit+1}
 dec:=json.NewDecoder(r)
 if read(dec)!=nil || dec.Decode(new(json.RawMessage))!=io.EOF || r.N==0{return errIndexerAPI}
 return nil
}

type indexerResource struct{
 ID int
 Name,DefinitionName,Implementation,ConfigContract string
 Enable,SupportsSearch bool
 Privacy,Protocol string
 IndexerUrls []string
 Capabilities struct{Categories []struct{ID int}}
 Fields []struct{
  Name,Type,Privacy string
  Value json.RawMessage
 }
}

func (r *indexerResource) compatible()bool{
 base,ok:=publicIndexers[r.DefinitionName]
 if !ok || r.Privacy!="public" || r.Protocol!="torrent" || !r.SupportsSearch || !slices.Contains(r.IndexerUrls,base){return false}
 movies:=false
 for _,c:=range r.Capabilities.Categories{if c.ID>=2000 && c.ID<3000{movies=true}}
 if !movies{return false}
 native:=r.DefinitionName=="Knaben" || r.DefinitionName=="SubsPlease"
 if native{
  if r.Implementation!=r.DefinitionName || r.ConfigContract!="NoAuthTorrentBaseSettings"{return false}
 }else if r.Implementation!="Cardigann" || r.ConfigContract!="CardigannSettings"{return false}
 baseSeen,fileSeen:=false,false
 for _,f:=range r.Fields{
  if f.Privacy!="" && f.Privacy!="normal"{return false}
  switch f.Name{
  case "baseUrl":
   var selected string
   if baseSeen || (len(f.Value)>0 && json.Unmarshal(f.Value,&selected)!=nil) || (selected!="" && selected!=base) || (r.ID!=0 && selected==""){return false}
   baseSeen=true
  case "definitionFile":
   var file string
   if native || fileSeen || json.Unmarshal(f.Value,&file)!=nil || file!=r.DefinitionName{return false}
   fileSeen=true
  case "torrentBaseSettings.preferMagnetUrl","prefer_magnet_links","noMagnet",
    "baseSettings.queryLimit","baseSettings.grabLimit","baseSettings.limitsUnit","baseSettings.queryTimeout",
    "torrentBaseSettings.appMinimumSeeders","torrentBaseSettings.seedRatio","torrentBaseSettings.seedTime","torrentBaseSettings.packSeedTime",
    "addrussiantotitle","cat-id","fallbackdownloadlink","filter-id","info_category_8000","info_download","primarydownloadlink",
    "radarr_compatibility","sonarr_compatibility","sort","strip_s01","stripcyrillic","titleOnly","type":
   switch f.Type{case "checkbox","select","number","info":default:return false}
  default:return false
  }
 }
 return baseSeen && (native || fileSeen)
}

// Preserve the local API's full field descriptions and defaults. A managed
// update changes only enable, preserving existing settings and tags.
func indexerFromJSON(raw json.RawMessage,profile int)(indexerDefinition,error){
 var r indexerResource
 if json.Unmarshal(raw,&r)!=nil{return indexerDefinition{},errIndexerAPI}
 d:=indexerDefinition{ID:r.ID,Definition:r.DefinitionName,Name:r.Name,Enabled:r.Enable}
 if profile==0{
  if r.ID<=0{return indexerDefinition{},errIndexerAPI}
  if d.owned(){
   if !r.compatible(){d.Name=""}else{d.body=raw}
  }
  return d,nil
 }
 if r.ID!=0 || !indexerLabel.MatchString(r.Name) || !r.compatible(){return indexerDefinition{},nil}
 var data map[string]any
 if json.Unmarshal(raw,&data)!=nil{return indexerDefinition{},errIndexerAPI}
 data["enable"]=true
 data["name"]=indexerPrefix+d.Name
 data["appProfileId"]=profile
 data["redirect"]=false
 fields,ok:=data["fields"].([]any)
 if !ok || len(fields)!=len(r.Fields){return indexerDefinition{},errIndexerAPI}
 for i,field:=range fields{
  f,ok:=field.(map[string]any)
  if !ok || f["name"]!=r.Fields[i].Name{return indexerDefinition{},errIndexerAPI}
  switch f["name"]{
  case "baseUrl":f["value"]=publicIndexers[d.Definition]
  case "torrentBaseSettings.preferMagnetUrl","prefer_magnet_links":f["value"]=true
  case "noMagnet":f["value"]=false
  }
 }
 d.body,_=json.Marshal(data)
 return d,nil
}

func (api indexerAPI) definitions(ctx context.Context,profile int)([]indexerDefinition,error){
 path:="indexer"
 if profile>0{path+="/schema"}
 var out []indexerDefinition
 err:=api.call(ctx,"GET",path,nil,func(dec *json.Decoder)error{
  tok,err:=dec.Token()
  if err!=nil || tok!=json.Delim('['){return errIndexerAPI}
  // The schema can contain hundreds of entries and several MB of metadata.
  // Decode a single resource at a time and retain only trusted profiles.
  for n:=0;dec.More();n++{
   var raw json.RawMessage
   if n>=2048 || dec.Decode(&raw)!=nil || len(raw)>1<<20{return errIndexerAPI}
   d,err:=indexerFromJSON(raw,profile)
   if err!=nil{return err}
   if profile==0 || d.body!=nil{out=append(out,d)}
  }
  _,err=dec.Token()
  return err
 })
 if err!=nil{return nil,err}
 return out,nil
}

func (api indexerAPI) list(ctx context.Context)([]indexerDefinition,error){
 return api.definitions(ctx,0)
}

func (api indexerAPI) discover(ctx context.Context)([]indexerDefinition,error){
 var profiles []struct{ID int;EnableInteractiveSearch bool}
 if err:=api.call(ctx,"GET","appprofile",nil,func(dec *json.Decoder)error{return dec.Decode(&profiles)});err!=nil{return nil,err}
 for _,p:=range profiles{
  if p.ID>0 && p.EnableInteractiveSearch{return api.definitions(ctx,p.ID)}
 }
 return nil,errIndexerAPI
}

func (d indexerDefinition) enabledBody(enabled bool)([]byte,error){
 if d.ID==0 && d.body!=nil{return d.body,nil}
 if !d.owned() || d.body==nil{return nil,errIndexerAPI}
 var data map[string]json.RawMessage
 if json.Unmarshal(d.body,&data)!=nil{return nil,errIndexerAPI}
 data["enable"]=json.RawMessage(strconv.FormatBool(enabled))
 return json.Marshal(data)
}

func (api indexerAPI) test(ctx context.Context,d indexerDefinition)error{
 body,err:=d.enabledBody(true)
 if err!=nil{return err}
 return api.call(ctx,"POST","indexer/test",body,func(dec *json.Decoder)error{
  var result map[string]json.RawMessage
  if dec.Decode(&result)!=nil || result==nil || len(result)!=0{return errIndexerAPI}
  return nil
 })
}

func (api indexerAPI) add(ctx context.Context,d indexerDefinition)(indexerDefinition,error){
 if d.ID!=0 || d.body==nil{return indexerDefinition{},errIndexerAPI}
 var added indexerDefinition
 err:=api.call(ctx,"POST","indexer",d.body,func(dec *json.Decoder)error{
  var raw json.RawMessage
  if dec.Decode(&raw)!=nil{return errIndexerAPI}
  item,err:=indexerFromJSON(raw,0)
  if err!=nil || item.Definition!=d.Definition || item.Name!=indexerPrefix+d.Name || !item.Enabled{return errIndexerAPI}
  added=item
  return nil
 })
 return added,err
}

func (api indexerAPI) setEnabled(ctx context.Context,d indexerDefinition,enable bool)error{
 if d.ID<=0{return errIndexerAPI}
 body,err:=d.enabledBody(enable)
 if err!=nil{return err}
 return api.call(ctx,"PUT","indexer/"+strconv.Itoa(d.ID),body,func(dec *json.Decoder)error{
  var updated indexerResource
  if dec.Decode(&updated)!=nil || updated.ID!=d.ID || updated.Name!=d.Name || updated.DefinitionName!=d.Definition || updated.Enable!=enable{return errIndexerAPI}
  return nil
 })
}
