package main

import (
 "database/sql"
 "encoding/json"
 "errors"
 "log"
 "net/http"
 "path/filepath"
 "strings"
 "sync"
 "time"
 "unicode"
 "unicode/utf8"
)

// These endpoints are fixed at build time. Runtime settings and HTTP callers
// cannot redirect requests or inject credentials into the magnet provider.
var knabenEndpoint="https://api.knaben.org/v2/search"
var tmdbSearchEndpoint="https://api.themoviedb.org/3/search/movie"

type searchProvider struct{
 ID,URL,Key,Original string
}
type searchOptions struct{
 Enabled bool `json:"enabled"`
 PreferredQuality string `json:"preferredQuality"`
 PreferDirect bool `json:"preferDirect"`
 HideUnseeded bool `json:"hideUnseeded"`
}
type searchPreferences struct{
 mu sync.RWMutex
 options searchOptions
}
func (p *searchPreferences) get()searchOptions{
 p.mu.RLock()
 defer p.mu.RUnlock()
 if p.options.PreferredQuality==""{return searchOptions{true,"auto",true,true}}
 return p.options
}
func validQuality(q string)bool{
 switch q{
 case "auto","4K","1080p","720p","480p":return true
 }
 return false
}

func (a *application) initSearch()error{
 var raw string
 err:=a.db.QueryRow("SELECT value FROM app_settings WHERE name='search_v2'").Scan(&raw)
 if err==nil{
  if err:=json.Unmarshal([]byte(raw),&a.preferences.options);err!=nil{return err}
  if !validQuality(a.preferences.options.PreferredQuality){return errors.New("invalid saved search quality")}
 }else if !errors.Is(err,sql.ErrNoRows){return err}
 if err:=a.search.openDisk(filepath.Join(a.dataDir,"search-v2.db"));err!=nil{
  log.Print("Cloudflix Search: persistent cache unavailable, using memory")
 }
 return nil
}

func (a *application) searchProviders(w http.ResponseWriter,r *http.Request){
 respond(w,200,struct{
  searchOptions
  Health string `json:"health"`
  Entries int `json:"cacheEntries"`
 }{a.preferences.get(),a.search.providerHealth("knaben"),a.search.entryCount()})
}

func (a *application) setSearchProvider(w http.ResponseWriter,r *http.Request){
 var req struct{
  Enabled,PreferDirect,HideUnseeded,ClearCache *bool
  PreferredQuality *string
 }
 if !readJSON(w,r,&req){return}
 if req.ClearCache!=nil{
  if !*req.ClearCache || req.Enabled!=nil || req.PreferDirect!=nil || req.HideUnseeded!=nil || req.PreferredQuality!=nil{
   fail(w,400,"Choose one search action.");return
  }
  if err:=a.search.clearCache();err!=nil{fail(w,500,"Could not clear the search cache.");return}
 }else{
  if req.Enabled==nil || req.PreferDirect==nil || req.HideUnseeded==nil || req.PreferredQuality==nil || !validQuality(*req.PreferredQuality){
   fail(w,400,"Invalid search preferences.");return
  }
  opts:=searchOptions{*req.Enabled,*req.PreferredQuality,*req.PreferDirect,*req.HideUnseeded}
  raw,_:=json.Marshal(opts)
  a.preferences.mu.Lock()
  _,err:=a.db.ExecContext(r.Context(),"INSERT INTO app_settings(name,value) VALUES('search_v2',?) ON CONFLICT(name) DO UPDATE SET value=excluded.value",string(raw))
  if err==nil{a.preferences.options=opts}
  a.preferences.mu.Unlock()
  if err!=nil{fail(w,500,"Could not save search preferences.");return}
  if !opts.Enabled{a.search.cancelFlights()}
 }
 a.searchProviders(w,r)
}

func safeMovieQuery(q string)bool{
 lower:=strings.ToLower(q)
 return len(q)<=400 && utf8.ValidString(q) && strings.IndexFunc(q,unicode.IsControl)<0 && searchWords.MatchString(q) && !strings.Contains(lower,"://") && !strings.Contains(lower,"magnet:")
}
func (a *application) searchMovies(w http.ResponseWriter,r *http.Request){
 source:=r.PathValue("source")
 q:=r.URL.Query()
 query:=strings.Join(strings.Fields(q.Get("q"))," ")
 original:=strings.Join(strings.Fields(q.Get("original"))," ")
 if utf8.RuneCountInString(query)<3 || !safeMovieQuery(query) || (original!="" && !safeMovieQuery(original)){
  fail(w,400,"Search by movie title.");return
 }
 if !a.preferences.get().Enabled{respond(w,200,map[string]bool{"unconfigured":true});return}
 p:=searchProvider{ID:source}
 switch source{
 case "tmdb":
  a.engine.mu.Lock()
  p.Key=a.engine.tmdbKey
  a.engine.mu.Unlock()
  if p.Key==""{respond(w,200,map[string]bool{"unconfigured":true});return}
  p.URL=tmdbSearchEndpoint
 case "knaben":
  p.URL=knabenEndpoint
  if a.search.endpoint!=""{p.URL=a.search.endpoint}
  p.Original=original
 default:fail(w,404,"Unknown search source.");return
 }
 page,err:=a.search.query(r.Context(),p,query)
 switch err{
 case nil:
  respond(w,200,struct{
   Results []searchHit `json:"results"`
   Stale bool `json:"stale,omitempty"`
   CachedAt int64 `json:"cachedAt"`
  }{page.hits,time.Now().After(page.expires),page.created.Unix()})
 case errSearchBusy:fail(w,429,"Search is busy. Try again shortly.")
 case errSearchCooldown:fail(w,503,"Search is temporarily paused. Try again shortly.")
 default:fail(w,502,"This source is unavailable. Try again.")
 }
}
