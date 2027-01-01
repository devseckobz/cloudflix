package main

import (
 "database/sql"
 "encoding/json"
 "errors"
 "log"
 "net/http"
 "net/url"
 "os"
 "path/filepath"
 "regexp"
 "strings"
 "sync"
 "time"
)

// Endpoints and credentials come exclusively from the operator's environment
// or the managed service. The browser can only select a known source by ID.
type searchProvider struct{
 ID string `json:"id"`
 Name string `json:"name"`
 Kind string `json:"kind"`
 Enabled bool `json:"enabled"`
 Managed bool `json:"managed"`
 URL,Key string `json:"-"`
 groups []string
}
type providerRegistry struct{
 once sync.Once
 mu sync.RWMutex
 list []searchProvider
 helper prowlarrHelper
}
type prowlarrHelper struct{unit,worker,dir string}
type managedInfo struct{
 Available bool `json:"available"`
 Enabled bool `json:"enabled"`
 State string `json:"state"`
 Message string `json:"message"`
 Version string `json:"version"`
 UpdatedAt int64 `json:"updatedAt"`
}
var customSourceID=regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)
var managedAPIKey=regexp.MustCompile(`^[a-fA-F0-9]{32}$`)

func (a *application) initSearchProviders(){
 a.providers.once.Do(func(){
  reg:=&a.providers
  reg.helper=prowlarrHelper{"/etc/systemd/system/cloudflix-prowlarr.path","/usr/local/libexec/cloudflix/prowlarr-worker.sh","/var/lib/cloudflix-prowlarr"}
  reg.list=[]searchProvider{
   {ID:"open",Kind:"open",Name:"Open Movies",Enabled:true},
   {ID:"archive",Kind:"archive",Name:"Internet Archive",URL:"https://archive.org/advancedsearch.php",Enabled:true},
  }
  add:=func(p searchProvider){
   u,err:=url.Parse(p.URL)
   if err!=nil || u.Hostname()=="" || u.User!=nil || u.Fragment!="" || (u.Scheme!="http" && u.Scheme!="https") ||
     (p.Kind!="indexer" && p.Kind!="prowlarr") || p.Name=="" || len(p.Name)>80 ||
     (p.Kind=="prowlarr" && (p.Key=="" || u.RawQuery!="")){
    log.Print("Cloudflix Search: ignoring invalid provider settings for ",p.ID)
    return
   }
   for _,old:=range reg.list{if p.ID==old.ID || (p.URL==old.URL && p.Kind==old.Kind){return}}
   p.Enabled=true
   reg.list=append(reg.list,p)
  }
  if endpoint:=os.Getenv("CLOUDFLIX_TORZNAB_URL");endpoint!=""{
   add(searchProvider{ID:"indexer",Name:"Torznab",Kind:"indexer",URL:endpoint,Key:os.Getenv("CLOUDFLIX_TORZNAB_KEY")})
  }
  if endpoint:=os.Getenv("CLOUDFLIX_PROWLARR_URL");endpoint!=""{
   add(searchProvider{ID:"prowlarr",Name:"Prowlarr",Kind:"prowlarr",URL:endpoint,Key:os.Getenv("CLOUDFLIX_PROWLARR_KEY")})
  }
  if raw:=os.Getenv("CLOUDFLIX_SEARCH_PROVIDERS");raw!=""{
   var extra []struct{ID,Name,Kind,URL,Key string}
   if err:=json.Unmarshal([]byte(raw),&extra);err!=nil || len(extra)>4{
    log.Print("Cloudflix Search: expected up to four additional providers in CLOUDFLIX_SEARCH_PROVIDERS")
   }else{
    for _,p:=range extra{
     if !customSourceID.MatchString(p.ID){log.Print("Cloudflix Search: ignoring invalid provider ID");continue}
     add(searchProvider{ID:"custom-"+p.ID,Name:strings.TrimSpace(p.Name),Kind:p.Kind,URL:p.URL,Key:p.Key})
    }
   }
  }
  if a.db==nil{return}
  for i,p:=range reg.list{
   var value string
   err:=a.db.QueryRow("SELECT value FROM app_settings WHERE name=?","provider:"+p.ID).Scan(&value)
   if err==nil{reg.list[i].Enabled=value=="1"}else if !errors.Is(err,sql.ErrNoRows){
    reg.list[i].Enabled=false
    log.Print("Cloudflix Search: cannot read preference for ",p.ID)
   }
  }
 })
}

func (a *application) lookupSearchProvider(id string)(searchProvider,bool){
 a.initSearchProviders()
 reg:=&a.providers
 reg.mu.RLock()
 defer reg.mu.RUnlock()
 if id=="managed"{
  info,p:=a.managedStatus()
  p.groups=a.automatic.searchGroups()
  return p,info.Enabled && p.Key!=""
 }
 for _,p:=range reg.list{if p.ID==id{return p,true}}
 return searchProvider{},false
}

func (a *application) searchProviders(w http.ResponseWriter,r *http.Request){
 a.initSearchProviders()
 reg:=&a.providers
 reg.mu.RLock()
 list:=append([]searchProvider(nil),reg.list...)
 info,managed:=a.managedStatus()
 reg.mu.RUnlock()
 if info.Enabled && managed.Key!=""{list=append(list,managed)}
 type view struct{
  searchProvider
  Health string `json:"health"`
 }
 out:=make([]view,0,len(list))
 for _,p:=range list{
  out=append(out,view{p,a.search.providerHealth(p.ID)})
 }
 respond(w,200,map[string]any{"providers":out,"managed":info,"automatic":a.automatic.view()})
}

func (a *application) setSearchProvider(w http.ResponseWriter,r *http.Request){
 var req struct{ID string;Enabled *bool}
 if !readJSON(w,r,&req){return}
 if req.Enabled==nil{fail(w,400,"Choose whether to enable this source.");return}
 a.initSearchProviders()
 reg:=&a.providers
 reg.mu.Lock()
 for i,p:=range reg.list{
  if p.ID!=req.ID{continue}
  value:="0"
  if *req.Enabled{value="1"}
  _,err:=a.db.ExecContext(r.Context(),"INSERT INTO app_settings(name,value) VALUES(?,?) ON CONFLICT(name) DO UPDATE SET value=excluded.value","provider:"+p.ID,value)
  if err!=nil{
   reg.mu.Unlock()
   fail(w,500,"Unable to save search settings.")
   return
  }
  reg.list[i].Enabled=*req.Enabled
  reg.mu.Unlock()
  a.search.resetProviders()
  a.searchProviders(w,r)
  return
 }
 reg.mu.Unlock()
 fail(w,404,"Unknown search provider.")
}

func (a *application) prowlarrRequestPath()string{return filepath.Join(a.dataDir,"prowlarr.request")}

// The system worker alone manages the application and writes the status and
// key. No commands, paths, credentials or remote targets come from the UI.
func (a *application) managedStatus()(managedInfo,searchProvider){
 h:=a.providers.helper
 info:=managedInfo{State:"unavailable",Message:"Run Cloudflix server setup to enable managed Prowlarr."}
 p:=searchProvider{ID:"managed",Name:"Managed Prowlarr",Kind:"prowlarr",Managed:true,URL:"http://127.0.0.1:19696"}
 if h.dir=="/var/lib/cloudflix-prowlarr" && a.dataDir!="/var/lib/cloudflix"{return info,p}
 for _,path:=range []string{h.unit,h.worker}{
  f,err:=os.Lstat(path)
  if err!=nil || !f.Mode().IsRegular(){return info,p}
 }
 info=managedInfo{Available:true,State:"disabled"}
 raw,err:=os.ReadFile(filepath.Join(h.dir,"status.json"))
 var status managedInfo
 if err==nil && json.Unmarshal(raw,&status)==nil{
  info.Enabled=status.Enabled
  info.Version=status.Version
  info.UpdatedAt=status.UpdatedAt
  if status.Enabled{info.State="enabled"}
  switch status.State{
  case "running":
   info.State="running"
   info.Message="Prowlarr setup in progress."
   if time.Since(time.Unix(status.UpdatedAt,0))>15*time.Minute{
    info.State="error"
    info.Message="Prowlarr setup timed out. Check the server log."
   }
  case "error":
   info.State="error"
   info.Message="Prowlarr setup failed. Check the server log and try again."
  }
 }else if !os.IsNotExist(err){
  info.State="error"
  info.Message="Cannot read Prowlarr status."
 }
 if info.Enabled{
  secret,_:=os.ReadFile(filepath.Join(h.dir,"api-key"))
  if key:=strings.TrimSpace(string(secret));managedAPIKey.MatchString(key){
   p.Key=key
   p.Enabled=true
  }else{
   info.State="error"
   info.Message="Prowlarr key unavailable. Run setup again."
  }
 }
 if f,err:=os.Lstat(a.prowlarrRequestPath());err==nil{
  info.State="running"
  info.Message="Waiting for the Prowlarr service."
  if time.Since(f.ModTime())>15*time.Minute{
   info.State="error"
   info.Message="Prowlarr service did not start. Check the server log."
  }
 }
 return info,p
}

func (a *application) manageProwlarr(w http.ResponseWriter,r *http.Request){
 var req struct{Action string}
 if !readJSON(w,r,&req){return}
 if req.Action!="enable" && req.Action!="disable" && req.Action!="update"{
  fail(w,400,"Unknown Prowlarr action.");return
 }
 a.initSearchProviders()
 if code,msg:=a.queueProwlarr(req.Action);code!=0{fail(w,code,msg);return}
 a.automatic.serviceChanged()
 a.search.resetProviders()
 a.searchProviders(w,r)
}

func (a *application) queueProwlarr(action string)(int,string){
 reg:=&a.providers
 reg.mu.Lock()
 defer reg.mu.Unlock()
 info,_:=a.managedStatus()
 if !info.Available{return 503,info.Message}
 if info.State=="running"{return 409,"Prowlarr is already being configured."}
 if action=="update" && !info.Enabled{return 409,"Enable Prowlarr before updating."}
 // Publish one complete, private request without replacing another writer.
 f,err:=os.CreateTemp(a.dataDir,".prowlarr-*")
 if err!=nil{return 500,"Cannot create Prowlarr request."}
 defer os.Remove(f.Name())
 _,err=f.WriteString(action+"\n")
 closeErr:=f.Close()
 if err!=nil || closeErr!=nil{return 500,"Cannot save Prowlarr request."}
 if err=os.Link(f.Name(),a.prowlarrRequestPath());err!=nil{
  if os.IsExist(err){return 409,"Prowlarr is already being configured."}
  return 500,"Cannot queue Prowlarr setup."
 }
 return 0,""
}
