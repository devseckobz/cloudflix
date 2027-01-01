package main

import (
 "context"
 "crypto/sha256"
 "errors"
 "strings"
 "sync"
 "time"
)

const (
 searchCacheLimit=128
 searchRequestLimit=12
 searchProviderLimit=4
 searchQueueLimit=256
 searchProviderQueueLimit=64
 searchQueueWait=2*time.Second
 searchLifetime=2*time.Minute
 searchDeadline=5*time.Second
 searchCooldown=30*time.Second
)

var errSearchBusy=errors.New("search busy")
var errSearchCooldown=errors.New("provider cooling down")

type searchKey struct{
 provider,query string
 config [32]byte
}
type searchPage struct{
 hits []searchHit
 expires time.Time
}
type searchFlight struct{
 done chan struct{}
 cancel context.CancelFunc
 waiters int
 hits []searchHit
 err error
}
type searchHealth struct{
 failures int
 updated time.Time
}
type movieSearch struct{
 mu sync.Mutex
 pages map[searchKey]searchPage
 flights map[searchKey]*searchFlight
 health map[string]searchHealth
 network chan struct{}
 providers map[string]chan struct{}
}

// Don't reuse results across a URL, credentials or provider-name change.
func providerSearchKey(p searchProvider,query string)searchKey{
 config:=sha256.Sum256([]byte(p.Kind+"\x00"+p.URL+"\x00"+p.Key+"\x00"+p.Name+"\x00"+strings.Join(p.groups,";")))
 return searchKey{p.ID,strings.ToLower(query),config}
}

func (s *movieSearch) resetProviders(){
 s.mu.Lock()
 defer s.mu.Unlock()
 for _,f:=range s.flights{f.cancel()}
 clear(s.pages)
 clear(s.flights)
 clear(s.health)
}

func (h searchHealth) status(now time.Time)string{
 if h.updated.IsZero(){return "unknown"}
 if h.failures==0{return "healthy"}
 if h.failures>=3 && now.Sub(h.updated)<searchCooldown{return "cooldown"}
 return "degraded"
}

func (s *movieSearch) providerHealth(id string)string{
 s.mu.Lock()
 defer s.mu.Unlock()
 return s.health[id].status(time.Now())
}

func (s *movieSearch) query(ctx context.Context,p searchProvider,query string)([]searchHit,error){
 if err:=ctx.Err();err!=nil{return nil,err}
 key:=providerSearchKey(p,query)
 s.mu.Lock()
 now:=time.Now()
 if page,ok:=s.pages[key];ok && now.Before(page.expires){
  s.mu.Unlock()
  return page.hits,nil
 }
 // One upstream request per distinct lookup. A canceled tab must not
 // interrupt another tab that is waiting on the same provider and title.
 f:=s.flights[key]
 if f==nil{
  if s.health[p.ID].status(now)=="cooldown"{
   s.mu.Unlock()
   return nil,errSearchCooldown
  }
  pending:=0
  for id:=range s.flights{if id.provider==p.ID{pending++}}
  // Bound distinct work, not the number of viewers sharing a query.
  if pending>=searchProviderLimit+searchProviderQueueLimit || (p.Kind!="open" && len(s.flights)>=searchRequestLimit+searchQueueLimit){
   s.mu.Unlock()
   return nil,errSearchBusy
  }
  if s.flights==nil{
   s.flights=make(map[searchKey]*searchFlight)
   s.pages=make(map[searchKey]searchPage)
   s.health=make(map[string]searchHealth)
   s.network=make(chan struct{},searchRequestLimit)
   s.providers=make(map[string]chan struct{})
  }
  slots:=s.providers[p.ID]
  if p.Kind!="open" && slots==nil{
   slots=make(chan struct{},searchProviderLimit)
   s.providers[p.ID]=slots
  }
  upstream,cancel:=context.WithTimeout(context.Background(),searchDeadline)
  f=&searchFlight{done:make(chan struct{}),cancel:cancel}
  s.flights[key]=f
  go s.lookup(upstream,p,query,key,f,slots)
 }
 f.waiters++
 s.mu.Unlock()
 select{
 case <-f.done:return f.hits,f.err
 case <-ctx.Done():
  s.mu.Lock()
  f.waiters--
  if f.waiters==0 && s.flights[key]==f{
   delete(s.flights,key)
   f.cancel()
  }
  s.mu.Unlock()
  return nil,ctx.Err()
 }
}

// Acquire the provider slot before a global one. Saturated providers wait
// without consuming the capacity needed by other providers. The queue wait
// counts against the same overall deadline as the HTTP request.
func (s *movieSearch) remote(ctx context.Context,p searchProvider,query string,slots chan struct{})([]searchHit,error){
 wait,cancel:=context.WithTimeout(ctx,searchQueueWait)
 defer cancel()
 for _,pool:=range []chan struct{}{slots,s.network}{
  select{
  case pool<-struct{}{}:defer func(){<-pool}()
  case <-wait.Done():return nil,errSearchBusy
  }
 }
 if wait.Err()!=nil{return nil,errSearchBusy}
 cancel()
 if s.providerHealth(p.ID)=="cooldown"{return nil,errSearchCooldown}
 return findMovies(ctx,p.Kind,p.URL,query,p.Key)
}

func (s *movieSearch) lookup(ctx context.Context,p searchProvider,query string,key searchKey,f *searchFlight,slots chan struct{}){
 defer f.cancel()
 var hits []searchHit
 var err error
 if p.Kind=="open"{
  hits=rankReleases(openMovieHits(query),p.Kind,query,"")
 }else if len(p.groups)>1{
  hits,err=s.searchManaged(ctx,p,query,slots)
 }else{
  hits,err=s.remote(ctx,p,query,slots)
 }
 if hits==nil && err==nil{hits=[]searchHit{}}
 for i:=range hits{
  if hits[i].Provider==""{hits[i].Provider=p.Name}else{hits[i].Provider=p.Name+" · "+hits[i].Provider}
 }
 s.mu.Lock()
 defer s.mu.Unlock()
 // Last watcher left, or configuration was reset. Never cache an abandoned
 // response, count it as an outage, or replace a newer flight for this key.
 if s.flights[key]!=f{
  f.err=context.Canceled
  close(f.done)
  return
 }
 delete(s.flights,key)
 now:=time.Now()
 if err==nil{
  s.health[p.ID]=searchHealth{updated:now}
  if len(s.pages)>=searchCacheLimit{
   oldest:=now.Add(searchLifetime)
   var victim searchKey
   for k,page:=range s.pages{
    if !page.expires.After(oldest){victim=k;oldest=page.expires}
   }
   delete(s.pages,victim)
  }
  s.pages[key]=searchPage{hits,now.Add(searchLifetime)}
 }else if err!=errSearchBusy && err!=errSearchCooldown{
  prev:=s.health[p.ID]
  s.health[p.ID]=searchHealth{failures:prev.failures+1,updated:now}
 }
 f.hits,f.err=hits,err
 close(f.done)
}
