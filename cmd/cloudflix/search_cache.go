package main

import (
 "context"
 "crypto/sha256"
 "database/sql"
 "encoding/json"
 "net/url"
 "os"
 "strings"
 "time"
)

const (
 searchCacheLimit=128
 searchMemoryBytes=8<<20
 searchLifetime=15*time.Minute
 staleWindow=24*time.Hour
)

type searchKey struct{
 provider string
 digest [32]byte
}
type searchPage struct{
 hits []searchHit
 created,expires time.Time
 cost int
}

func providerSearchKey(p searchProvider,query string)searchKey{
 // Persist no plaintext queries or API credentials in cache keys.
 raw:=strings.Join([]string{"v2",p.ID,p.URL,p.Key,strings.ToLower(query),strings.ToLower(p.Original)},"\x00")
 return searchKey{p.ID,sha256.Sum256([]byte(raw))}
}
func newSearchPage(key searchKey,hits []searchHit,created time.Time)searchPage{
 ttl:=searchLifetime
 if key.provider=="tmdb"{ttl=30*time.Minute}
 if len(hits)==0{ttl=2*time.Minute;hits=[]searchHit{}}
 return searchPage{hits:hits,created:created,expires:created.Add(ttl)}
}
func (page searchPage) usable(now time.Time)bool{
 if page.created.IsZero() || page.created.After(now){return false}
 if len(page.hits)==0{return now.Before(page.expires)}
 return now.Before(page.created.Add(staleWindow))
}

// The cache owns its own SQLite connection so eviction and network searches
// never queue behind playback state or writes to the main library database.
func (s *movieSearch) openDisk(path string)error{
 f,err:=os.OpenFile(path,os.O_CREATE|os.O_RDWR,0600)
 if err!=nil{return err}
 if err=f.Close();err!=nil{return err}
 db,err:=sql.Open("sqlite",path)
 if err!=nil{return err}
 db.SetMaxOpenConns(1)
 for _,stmt:=range []string{
  "PRAGMA page_size=4096","PRAGMA max_page_count=12800","PRAGMA busy_timeout=200","PRAGMA synchronous=NORMAL",
  "CREATE TABLE IF NOT EXISTS pages (id BLOB PRIMARY KEY, created INTEGER NOT NULL, payload BLOB NOT NULL) WITHOUT ROWID",
  "CREATE INDEX IF NOT EXISTS pages_age ON pages(created)",
 }{
  if _,err=db.Exec(stmt);err!=nil{db.Close();return err}
 }
 if _,err=db.Exec("DELETE FROM pages WHERE created<=?",time.Now().Add(-staleWindow).UnixMilli());err!=nil{db.Close();return err}
 s.disk=db
 return nil
}
func (s *movieSearch) diskPage(ctx context.Context,key searchKey)searchPage{
 if s.disk==nil{return searchPage{}}
 var created int64
 var payload []byte
 var hits []searchHit
 err:=s.disk.QueryRowContext(ctx,"SELECT created,payload FROM pages WHERE id=? AND length(payload)<=?",key.digest[:],1<<20).Scan(&created,&payload)
 if err!=nil || json.Unmarshal(payload,&hits)!=nil{return searchPage{}}
 if len(hits)>24{return searchPage{}}
 for i,h:=range hits{
  if key.provider=="knaben"{
   id:=knabenHash(h.Hash,h.Magnet)
   if id==""{return searchPage{}}
   hits[i].Hash=id
   hits[i].Magnet="magnet:?xt=urn:btih:"+id+"&dn="+url.QueryEscape(h.Title)
  }else if h.Hash!="" || h.Magnet!=""{return searchPage{}}
 }
 page:=newSearchPage(key,hits,time.UnixMilli(created))
 page.cost=len(payload)+len(hits)*320+256
 return page
}
func (s *movieSearch) persist(key searchKey,page searchPage,payload []byte){
 if s.disk==nil || len(payload)==0 || len(payload)>1<<20{return}
 // Trim in batches with headroom for the next insert. SQLite reuses empty
 // pages. max_page_count imposes an independent 50 MiB file limit.
 var used int
 if s.disk.QueryRow("SELECT (page_count-freelist_count) FROM pragma_page_count,pragma_freelist_count").Scan(&used)==nil && used>=11776{
  _,_=s.disk.Exec("DELETE FROM pages WHERE id IN (SELECT id FROM pages ORDER BY created LIMIT (SELECT count(*)/8+1 FROM pages))")
 }
 _,_=s.disk.Exec("DELETE FROM pages WHERE created<=?",page.created.Add(-staleWindow).UnixMilli())
 _,_=s.disk.Exec("INSERT OR REPLACE INTO pages(id,created,payload) VALUES(?,?,?)",key.digest[:],page.created.UnixMilli(),payload)
}
func (s *movieSearch) remember(key searchKey,page searchPage){
 if prev,ok:=s.pages[key];ok{s.bytes-=prev.cost;delete(s.pages,key)}
 if page.cost>searchMemoryBytes{return}
 for len(s.pages)>=searchCacheLimit || s.bytes+page.cost>searchMemoryBytes{
  var oldest time.Time
  var victim searchKey
  for k,p:=range s.pages{
   if oldest.IsZero() || p.created.Before(oldest){oldest=p.created;victim=k}
  }
  s.bytes-=s.pages[victim].cost
  delete(s.pages,victim)
 }
 s.pages[key]=page
 s.bytes+=page.cost
}
func (s *movieSearch) entryCount()int{
 if s.disk!=nil{
  var n int
  if s.disk.QueryRow("SELECT count(*) FROM pages WHERE created>?",time.Now().Add(-staleWindow).UnixMilli()).Scan(&n)==nil{return n}
 }
 s.mu.Lock()
 defer s.mu.Unlock()
 return len(s.pages)
}
func (s *movieSearch) stopLocked(){
 for _,f:=range s.flights{f.cancel()}
 clear(s.flights)
}
func (s *movieSearch) cancelFlights(){
 s.mu.Lock()
 s.stopLocked()
 s.mu.Unlock()
}
func (s *movieSearch) clearCache()error{
 s.writes.Lock()
 defer s.writes.Unlock()
 s.mu.Lock()
 defer s.mu.Unlock()
 s.stopLocked()
 clear(s.pages)
 s.bytes=0
 if s.disk==nil{return nil}
 _,err:=s.disk.Exec("DELETE FROM pages")
 return err
}
func (s *movieSearch) resetProviders(){
 _=s.clearCache()
 s.mu.Lock()
 clear(s.health)
 s.mu.Unlock()
}
