package main

import (
 "context"
 "slices"
 "strings"
 "sync"
 "time"
)

const (
 automaticLimit=5
 automaticStandby=5
 automaticFailures=3
)

type sourceAPI interface{
 list(context.Context)([]indexerDefinition,error)
 discover(context.Context)([]indexerDefinition,error)
 test(context.Context,indexerDefinition)error
 add(context.Context,indexerDefinition)(indexerDefinition,error)
 setEnabled(context.Context,indexerDefinition,bool)error
}
type sourceProbe struct{
 def indexerDefinition
 row *automaticSource
 latency int64
 err error
}

// Test at most two sources at a time. The probe phase never writes to
// Prowlarr. Rank successful candidates before committing any changes.
func probeSources(ctx context.Context,api sourceAPI,probes []sourceProbe){
 var wg sync.WaitGroup
 for worker:=0;worker<min(2,len(probes));worker++{
  wg.Add(1)
  go func(){
   defer wg.Done()
   for i:=worker;i<len(probes) && ctx.Err()==nil;i+=2{
    start:=time.Now()
    check,cancel:=context.WithTimeout(ctx,10*time.Second)
    probes[i].err=api.test(check,probes[i].def)
    cancel()
    probes[i].latency=max(1,time.Since(start).Milliseconds())
   }
  }()
 }
 wg.Wait()
 slices.SortStableFunc(probes,func(a,b sourceProbe)int{return int(a.latency-b.latency)})
}

func (s *automaticSource) failed(now time.Time){
 s.Failures=min(10,s.Failures+1)
 s.RetryAt=now.Add(30*time.Minute<<min(4,s.Failures-1)).Unix()
 s.State="unavailable"
 s.LatencyMs=0
}

// IDs, exact names and approved settings must still match. Missing rows are
// tombstones so a deleted or manually disabled indexer is never recreated.
func (p *automaticPlan) reconcile(ctx context.Context,api sourceAPI,now time.Time,force bool)(bool,error){
 current,err:=api.list(ctx)
 if err!=nil{return false,err}
 byID:=map[int]indexerDefinition{}
 present:=map[string]bool{}
 for _,d:=range current{
  present[d.Definition]=true
  byID[d.ID]=d
 }
 rows:=map[string]*automaticSource{}
 probes:=[]sourceProbe{}
 active:=0
 tracked:=map[int]bool{}
 for i:=range p.Sources{
  s:=&p.Sources[i]
  rows[s.Definition]=s
  if s.State=="disabled" || s.ID==0{continue}
  d,ok:=byID[s.ID]
  if !ok || d.Definition!=s.Definition || d.Name!=indexerPrefix+s.Name || !d.owned() || (!d.Enabled && !s.Paused){
   s.State="disabled"
   continue
  }
  if d.Enabled{
   active++
   tracked[d.ID]=true
   s.Paused=false
  }else if !p.Recovery{continue}
  if force || now.Unix()>=s.RetryAt{probes=append(probes,sourceProbe{def:d,row:s})}
 }

 // Preserve existing user-configured sources in a separate search group.
 // Store IDs only. Never forward their settings to the browser.
 p.OtherIDs=nil
 for _,d:=range current{
  if d.Enabled && !tracked[d.ID]{p.OtherIDs=append(p.OtherIDs,d.ID)}
 }
 // Re-read definitions for standbys from the local API. Credentials and
 // serialized schemas never enter the settings database. New definitions are
 // eligible daily or on explicit refresh, even on already managed installs.
 discoveryDue:=force || p.LastDiscovery==0 || now.Unix()-p.LastDiscovery>=86400
 var discoverErr error
 if p.Discovery && (discoveryDue || active<automaticLimit || len(rows)>active){
  var defs []indexerDefinition
  defs,discoverErr=api.discover(ctx)
  if discoverErr==nil{
   for _,d:=range defs{
    if len(probes)>=automaticLimit+automaticStandby{break}
    if present[d.Definition]{continue}
    present[d.Definition]=true
    row:=rows[d.Definition]
    if row!=nil{
     if row.ID!=0 || row.State=="disabled" || (!force && now.Unix()<row.RetryAt){continue}
    }else{
     if !discoveryDue{continue}
     row=&automaticSource{Definition:d.Definition,Name:d.Name}
     rows[d.Definition]=row
    }
    probes=append(probes,sourceProbe{def:d,row:row})
   }
   if discoveryDue && len(defs)>0{p.LastDiscovery=now.Unix()}
  }
 }
 probeSources(ctx,api,probes)
 if ctx.Err()!=nil{return false,ctx.Err()}
 changed:=false
 // Free capacity before promoting standby sources. A single timeout never
 // disables a configured source. Failed writes leave its slot reserved.
 for _,probe:=range probes{
  if probe.err==nil{continue}
  s,d:=probe.row,probe.def
  s.failed(now)
  if s.ID>0 && d.Enabled && p.Recovery && s.Failures>=automaticFailures{
   if err:=api.setEnabled(ctx,d,false);err==nil{
    active--
    changed=true
    s.Paused=true
   }
  }
 }
 for _,probe:=range probes{
  if ctx.Err()!=nil{break}
  if probe.err!=nil{continue}
  s,d:=probe.row,probe.def
  s.LatencyMs=probe.latency
  s.RetryAt=0
  if s.ID>0 && d.Enabled{
   s.State="active"
   s.Failures=0
   continue
  }
  if active>=automaticLimit{
   s.State="standby"
   s.Failures=0
   continue
  }
  if s.ID==0{
   added,e:=api.add(ctx,d)
   if e!=nil || !added.Enabled || added.ID<=0 || added.Definition!=s.Definition || !added.owned(){
    s.failed(now)
    continue
   }
   s.ID=added.ID
  }else if err:=api.setEnabled(ctx,d,true);err!=nil{
   s.failed(now)
   continue
  }
  s.State="active"
  s.Paused=false
  s.Failures=0
  active++
  changed=true
 }
 // Preserve tombstones and backoff across restarts. New rows use a separate
 // slice because probes hold pointers into the previous plan.
 next:=make([]automaticSource,0,len(rows))
 for _,s:=range rows{
  if s.State=="" || (s.ID==0 && (!p.Discovery || (!present[s.Definition] && discoveryDue && discoverErr==nil))){continue}
  next=append(next,*s)
 }
 slices.SortFunc(next,func(a,b automaticSource)int{
  if a.State!=b.State{return strings.Compare(a.State,b.State)}
  if a.LatencyMs!=b.LatencyMs{return int(a.LatencyMs-b.LatencyMs)}
  return strings.Compare(a.Name,b.Name)
 })
 p.Sources=next
 p.LastCheck=now.Unix()
 p.Message=""
 if active==0{
  if !p.Discovery{p.Message="Discovery is off. Your existing sources remain available."}else{
   p.Message="No automatic sources are ready yet. Cloudflix will check again."
  }
 }
 if ctx.Err()!=nil{return changed,ctx.Err()}
 return changed,discoverErr
}
