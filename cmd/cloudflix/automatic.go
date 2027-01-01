package main

import (
 "context"
 "database/sql"
 "encoding/json"
 "errors"
 "net/http"
 "slices"
 "sync"
 "time"
)

// Only the managed loopback instance is writable. Never persist credentials,
// URLs or Prowlarr payloads in the Cloudflix database or its settings response.
type automaticSource struct{
 Definition string
 ID int
 Name string
 State string
 LatencyMs int64
 Failures int
 RetryAt int64
 Paused bool
}
type automaticPlan struct{
 Discovery bool
 Recovery bool
 LastDiscovery int64
 LastCheck int64
 Message string
 Sources []automaticSource
 OtherIDs []int
}
type automaticManager struct{
 mu sync.Mutex
 plan automaticPlan
 wake chan struct{}
 cancel context.CancelFunc
 pending bool
 lastRequest time.Time
}
type automaticRow struct{
 Name string `json:"name"`
 State string `json:"state"`
 LatencyMs int64 `json:"latencyMs"`
}
type automaticView struct{
 Discovery bool `json:"discovery"`
 Recovery bool `json:"recovery"`
 Running bool `json:"running"`
 LastCheck int64 `json:"lastCheck"`
 Message string `json:"message"`
 Active int `json:"active"`
 Standby int `json:"standby"`
 Unavailable int `json:"unavailable"`
 Sources []automaticRow `json:"sources"`
}
func (m *automaticManager) view()automaticView{
 m.mu.Lock()
 defer m.mu.Unlock()
 p:=m.plan
 v:=automaticView{Discovery:p.Discovery,Recovery:p.Recovery,Running:m.pending || m.cancel!=nil,
  LastCheck:p.LastCheck,Message:p.Message,Sources:[]automaticRow{}}
 for _,s:=range p.Sources{
  switch s.State{
  case "active":v.Active++
  case "standby":v.Standby++
  case "unavailable":v.Unavailable++
  }
  v.Sources=append(v.Sources,automaticRow{s.Name,s.State,s.LatencyMs})
 }
 return v
}

func (a *application) startAutomatic(ctx context.Context){
 m:=&a.automatic
 m.plan=automaticPlan{Discovery:true,Recovery:true}
 var data string
 err:=a.db.QueryRow("SELECT value FROM app_settings WHERE name='automatic_indexers'").Scan(&data)
 if err==nil{
  err=json.Unmarshal([]byte(data),&m.plan)
 }
 if err!=nil && !errors.Is(err,sql.ErrNoRows){
  m.plan=automaticPlan{Message:"Cannot load saved source settings. Check the server database."}
  return
 }
 m.wake=make(chan struct{},1)
 go a.automaticLoop(ctx)
}

func (a *application) saveAutomatic(ctx context.Context,p automaticPlan)error{
 raw,err:=json.Marshal(p)
 if err!=nil{return err}
 _,err=a.db.ExecContext(ctx,"INSERT INTO app_settings(name,value) VALUES('automatic_indexers',?) ON CONFLICT(name) DO UPDATE SET value=excluded.value",string(raw))
 return err
}

func (m *automaticManager) notify(){
 select{case m.wake<-struct{}{}:default:}
}
func (m *automaticManager) serviceChanged(){
 m.mu.Lock()
 defer m.mu.Unlock()
 if m.cancel!=nil{m.cancel()}
 m.pending=false
 m.notify()
}

type automaticRequest struct{Discovery,Recovery,Refresh *bool}
func (a *application) setAutomatic(w http.ResponseWriter,r *http.Request){
 var req automaticRequest
 if !readJSON(w,r,&req){return}
 count:=0
 for _,b:=range []*bool{req.Discovery,req.Recovery,req.Refresh}{if b!=nil{count++}}
 if count!=1 || (req.Refresh!=nil && !*req.Refresh){fail(w,400,"Choose one source action.");return}
 info,p:=a.managedStatus()
 if info.State!="enabled" || !p.Enabled{fail(w,409,"Enable managed Prowlarr first.");return}
 if code,msg:=a.requestAutomatic(r.Context(),req);code!=0{fail(w,code,msg);return}
 a.searchProviders(w,r)
}

func (a *application) requestAutomatic(ctx context.Context,req automaticRequest)(int,string){
 m:=&a.automatic
 m.mu.Lock()
 defer m.mu.Unlock()
 if m.wake==nil{return 503,"Automatic source settings are unavailable."}
 if m.pending || m.cancel!=nil{return 409,"Checking sources. Try again shortly."}
 p:=m.plan
 if req.Discovery!=nil{p.Discovery=*req.Discovery;p.Message=""}
 if req.Recovery!=nil{p.Recovery=*req.Recovery}
 if req.Refresh!=nil && time.Since(m.lastRequest)<time.Minute{return 429,"Please wait a minute before refreshing again."}
 if err:=a.saveAutomatic(ctx,p);err!=nil{return 500,"Could not save source preferences."}
 m.plan=p
 if req.Refresh!=nil || (req.Discovery!=nil && p.Discovery) || (req.Recovery!=nil && p.Recovery){
  m.pending=true
  if req.Refresh!=nil{m.lastRequest=time.Now()}
  m.notify()
 }
 return 0,""
}

// One scheduler serves all sessions. Installation can complete after the
// initiating browser is gone, and the initial pass also covers upgrades.
func (a *application) automaticLoop(ctx context.Context){
 m:=&a.automatic
 timer:=time.NewTimer(0)
 defer timer.Stop()
 retry:=time.Minute
 for{
  select{
  case <-ctx.Done():return
  case <-m.wake:
  case <-timer.C:
  }
  if ctx.Err()!=nil{return}
  info,provider:=a.managedStatus()
  if info.State!="enabled" || !provider.Enabled{
   m.mu.Lock()
   m.pending=false
   m.mu.Unlock()
   delay:=time.Minute
   if info.State=="running"{delay=2*time.Second}
   timer.Reset(delay)
   continue
  }
  m.mu.Lock()
  p,force:=m.plan,m.pending
  p.Sources=slices.Clone(p.Sources)
  scan,cancel:=context.WithTimeout(ctx,2*time.Minute)
  m.cancel=cancel
  m.pending=false
  m.mu.Unlock()
  api:=indexerAPI{url:provider.URL,key:provider.Key}
  changed,err:=p.reconcile(scan,api,time.Now(),force)
  m.mu.Lock()
  wait:=30*time.Minute
  if !errors.Is(scan.Err(),context.Canceled){
   if err!=nil{
    p.Message="Source check incomplete. Cloudflix will retry automatically."
    wait=retry
    retry=min(30*time.Minute,retry*2)
   }else{
    retry=time.Minute
    if p.Discovery && p.LastDiscovery==0{wait=5*time.Minute}
   }
   if a.saveAutomatic(ctx,p)!=nil{
    p.Message="Source status could not be saved. Check the server database."
    wait=time.Minute
   }
   m.plan=p
  }
  cancel()
  m.cancel=nil
  m.mu.Unlock()
  if changed{a.search.invalidateManaged()}
  timer.Reset(wait)
 }
}

// Updating managed sources must not cancel viewers' other provider lookups.
func (s *movieSearch) invalidateManaged(){
 s.mu.Lock()
 defer s.mu.Unlock()
 for key:=range s.pages{if key.provider=="managed"{delete(s.pages,key)}}
 delete(s.health,"managed")
}
