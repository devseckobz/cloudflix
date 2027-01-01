package main

import (
 "context"
 "net/url"
 "strconv"
 "time"
)

func (m *automaticManager) searchGroups()[]string{
 m.mu.Lock()
 defer m.mu.Unlock()
 var groups []string
 for _,s:=range m.plan.Sources{
  if s.ID>0 && !s.Paused && s.State!="disabled"{
   groups=append(groups,"indexerIds="+strconv.Itoa(s.ID))
  }
 }
 if len(groups)>0 && len(m.plan.OtherIDs)>0{
  ids:=url.Values{}
  for _,id:=range m.plan.OtherIDs{ids.Add("indexerIds",strconv.Itoa(id))}
  groups=append(groups,ids.Encode())
 }
 return groups
}

// Prowlarr's combined search waits for its slowest indexer. Give independent
// lookups the same shared provider/network budgets and a short grace period
// after the first usable result. The caller cancels outstanding requests.
func (s *movieSearch) searchManaged(ctx context.Context,p searchProvider,query string,slots chan struct{})([]searchHit,error){
 type result struct{hits []searchHit;err error}
 results:=make(chan result,len(p.groups))
 for _,group:=range p.groups{
  part:=p
  part.URL+="?"+group
  go func(){
   hits,err:=s.remote(ctx,part,query,slots)
   results<-result{hits,err}
  }()
 }
 var hits []searchHit
 var failure error
 var grace <-chan time.Time
 seen:=map[string]int{}
 successful:=false
 for range p.groups{
  select{
  case <-grace:return rankReleases(hits,p.Kind,query,p.Key),nil
  case r:=<-results:
   if r.err!=nil{failure=r.err;continue}
   successful=true
   for _,h:=range r.hits{
    if i,exists:=seen[h.Hash];exists{
     if h.Score>hits[i].Score || (h.Score==hits[i].Score && searchSeeds(h)>searchSeeds(hits[i])){hits[i]=h}
     continue
    }
    seen[h.Hash]=len(hits)
    hits=append(hits,h)
    if h.Score>0 && grace==nil{grace=time.After(time.Second)}
   }
  }
 }
 if !successful{return nil,failure}
 return rankReleases(hits,p.Kind,query,p.Key),nil
}
