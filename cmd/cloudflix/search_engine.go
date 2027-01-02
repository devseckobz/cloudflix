package main

import (
 "context"
 "database/sql"
 "encoding/json"
 "errors"
 "net"
 "net/http"
 "strconv"
 "sync"
 "time"

 "golang.org/x/time/rate"
)

const (
 searchProviderLimit=4
 searchProviderQueueLimit=64
 searchQueueWait=4*time.Second
 searchDeadline=5*time.Second
 searchCooldown=30*time.Second
)
var errSearchBusy=errors.New("search busy")
var errSearchCooldown=errors.New("provider cooling down")

type searchHTTPError struct{
 status int
 retryAfter string
}
func (e *searchHTTPError) Error()string{return "search failed: "+http.StatusText(e.status)}
func (e *searchHTTPError) pause(now time.Time)time.Time{
 until:=now.Add(searchCooldown)
 if e.status==403{until=now.Add(5*time.Minute)}
 if seconds,err:=strconv.ParseUint(e.retryAfter,10,32);err==nil{
  if deadline:=now.Add(time.Duration(seconds)*time.Second);deadline.After(until){until=deadline}
 }else if deadline,err:=http.ParseTime(e.retryAfter);err==nil && deadline.After(until){until=deadline}
 return until
}

type searchFlight struct{
 done chan struct{}
 cancel context.CancelFunc
 waiters int
 page searchPage
 err error
}
type searchHealth struct{
 failures int
 updated,until time.Time
}
type searchPool struct{
 slots chan struct{}
 limit *rate.Limiter
}
type movieSearch struct{
 mu,writes sync.Mutex
 disk *sql.DB
 endpoint string // local HTTP test fixture only
 bytes int
 pages map[searchKey]searchPage
 flights map[searchKey]*searchFlight
 health map[string]searchHealth
 providers map[string]*searchPool
}

func (h searchHealth) status(now time.Time)string{
 if h.updated.IsZero(){return "unknown"}
 if now.Before(h.until){return "cooldown"}
 if h.failures==0{return "healthy"}
 return "degraded"
}
func (s *movieSearch) providerHealth(id string)string{
 s.mu.Lock()
 defer s.mu.Unlock()
 return s.health[id].status(time.Now())
}

func (s *movieSearch) query(ctx context.Context,p searchProvider,query string)(searchPage,error){
 if err:=ctx.Err();err!=nil{return searchPage{},err}
 key:=providerSearchKey(p,query)
 s.mu.Lock()
 now:=time.Now()
 page:=s.pages[key]
 if page.usable(now) && now.Before(page.expires){s.mu.Unlock();return page,nil}
 // One upstream lookup per title, shared until the last viewer leaves.
 f:=s.flights[key]
 if f==nil{
  pending:=0
  for id:=range s.flights{if id.provider==p.ID{pending++}}
  if pending>=searchProviderLimit+searchProviderQueueLimit{
   s.mu.Unlock()
   if page.usable(now){return page,nil}
   return searchPage{},errSearchBusy
  }
  if s.flights==nil{
   s.flights=make(map[searchKey]*searchFlight)
   s.pages=make(map[searchKey]searchPage)
   s.health=make(map[string]searchHealth)
   s.providers=make(map[string]*searchPool)
  }
  pool:=s.providers[p.ID]
  if pool==nil{
   pool=&searchPool{make(chan struct{},searchProviderLimit),rate.NewLimiter(10,12)}
   s.providers[p.ID]=pool
  }
  upstream,cancel:=context.WithTimeout(context.Background(),searchDeadline)
  f=&searchFlight{done:make(chan struct{}),cancel:cancel}
  s.flights[key]=f
  go s.lookup(upstream,p,query,key,f,pool,page)
 }
 f.waiters++
 s.mu.Unlock()
 select{
 case <-f.done:return f.page,f.err
 case <-ctx.Done():
  s.mu.Lock()
  f.waiters--
  if f.waiters==0 && s.flights[key]==f{
   delete(s.flights,key)
   f.cancel()
  }
  s.mu.Unlock()
  return searchPage{},ctx.Err()
 }
}

type requestBudgetKey struct{}
type requestBudget struct{
 search *movieSearch
 provider string
 limit *rate.Limiter
 retried bool
}
func waitSearchRequest(ctx context.Context)error{
 b,ok:=ctx.Value(requestBudgetKey{}).(*requestBudget)
 if !ok{return ctx.Err()}
 if b.search.providerHealth(b.provider)=="cooldown"{return errSearchCooldown}
 if err:=b.limit.Wait(ctx);err!=nil{
  if ctx.Err()!=nil{return ctx.Err()}
  return errSearchBusy
 }
 if b.search.providerHealth(b.provider)=="cooldown"{return errSearchCooldown}
 return ctx.Err()
}

func retrySearch(err error)bool{
 var resp *searchHTTPError
 if errors.As(err,&resp){
  return resp.retryAfter=="" && (resp.status==502 || resp.status==503 || resp.status==504)
 }
 var network net.Error
 return errors.As(err,&network) && !errors.Is(err,context.Canceled)
}
func (s *movieSearch) remote(ctx context.Context,p searchProvider,query string,pool *searchPool)([]searchHit,error){
 if s.providerHealth(p.ID)=="cooldown"{return nil,errSearchCooldown}
 wait,cancel:=context.WithTimeout(ctx,searchQueueWait)
 defer cancel()
 select{
 case pool.slots<-struct{}{}:defer func(){<-pool.slots}()
 case <-wait.Done():return nil,errSearchBusy
 }
 cancel()
 ctx=context.WithValue(ctx,requestBudgetKey{},&requestBudget{search:s,provider:p.ID,limit:pool.limit})
 hits,err:=findMovies(ctx,p.ID,p.URL,query,p.Key)
 if err==nil && p.ID=="knaben" && p.Original!=""{return originalReleases(ctx,p,query,hits)}
 return hits,err
}

func (s *movieSearch) lookup(ctx context.Context,p searchProvider,query string,key searchKey,f *searchFlight,pool *searchPool,page searchPage){
 defer f.cancel()
 if !page.usable(time.Now()){page=s.diskPage(ctx,key)}
 now:=time.Now()
 fresh:=page.usable(now) && now.Before(page.expires)
 var err error
 var payload []byte
 if !fresh{
  var hits []searchHit
  hits,err=s.remote(ctx,p,query,pool)
  if err==nil{
   page=newSearchPage(key,hits,time.Now())
   payload,_=json.Marshal(page.hits)
   page.cost=len(payload)+len(page.hits)*320+256
  }
 }
 // Order cache writes and clears without holding the in-memory lock during
 // SQLite inserts. Canceled lookups cannot repopulate a cleared cache.
 if payload!=nil{
  s.writes.Lock()
  defer s.writes.Unlock()
 }
 s.mu.Lock()
 if s.flights[key]!=f{
  f.err=context.Canceled
  close(f.done)
  s.mu.Unlock()
  return
 }
 delete(s.flights,key)
 now=time.Now()
 if !fresh{
  h:=s.health[p.ID]
  if err==nil{
   if !now.Before(h.until){s.health[p.ID]=searchHealth{updated:now}}
  }else if err!=errSearchBusy && err!=errSearchCooldown{
   h.failures++
   h.updated=now
   var resp *searchHTTPError
   if errors.As(err,&resp) && (resp.status==403 || resp.status==429 || resp.retryAfter!=""){
    if until:=resp.pause(now);until.After(h.until){h.until=until}
    err=errSearchCooldown
   }else if h.failures>=3 && !now.Before(h.until){h.until=now.Add(searchCooldown)}
   s.health[p.ID]=h
  }
 }
 if err==nil || page.usable(now){
  s.remember(key,page)
  f.page=page
 }else{f.err=err}
 close(f.done)
 s.mu.Unlock()
 if payload!=nil{s.persist(key,page,payload)}
}
