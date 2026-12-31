package main

import (
 "context"
 "encoding/json"
 "encoding/xml"
 "errors"
 "io"
 "net/http"
 "net/url"
 "os"
 "regexp"
 "sort"
 "strconv"
 "strings"
 "sync"
 "time"
 "unicode/utf8"
)

type searchHit struct{
 Title string `json:"title"`
 Year string `json:"year,omitempty"`
 Poster string `json:"poster,omitempty"`
 Rating float64 `json:"rating,omitempty"`
 Genre string `json:"genre,omitempty"`
 Hash string `json:"hash,omitempty"`
 Magnet string `json:"magnet,omitempty"`
 Size int64 `json:"size,omitempty"`
 Seeders string `json:"seeders,omitempty"`
 ArchiveID string `json:"archiveId,omitempty"`
}
type searchPage struct{
 hits []searchHit
 expires time.Time
}
type movieSearch struct{
 mu sync.Mutex
 pages map[string]searchPage
 active int
}

var searchHTTP=&http.Client{CheckRedirect:func(*http.Request,[]*http.Request)error{return http.ErrUseLastResponse}}
var searchWords=regexp.MustCompile(`[\p{L}\p{N}]+`)
var searchHash=regexp.MustCompile(`(?i)^[0-9a-f]{40}$`)
var archiveItem=regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,159}$`)
var searchYear=regexp.MustCompile(`^(.+)\s+\(?(19[0-9]{2}|20[0-9]{2})\)?$`)

func (a *application) searchMovies(w http.ResponseWriter,r *http.Request){
 source:=r.PathValue("source")
 query:=strings.Join(strings.Fields(r.URL.Query().Get("q"))," ")
 if utf8.RuneCountInString(query)<3 || len(query)>400 || !searchWords.MatchString(query) || strings.Contains(query,"://") || strings.HasPrefix(strings.ToLower(query),"magnet:"){
  fail(w,400,"Search by movie title.");return
 }
 var key,endpoint string
 switch source{
 case "tmdb":
  a.engine.mu.Lock()
  key=a.engine.tmdbKey
  a.engine.mu.Unlock()
  if key==""{respond(w,200,map[string]bool{"unconfigured":true});return}
  endpoint="https://api.themoviedb.org/3/search/movie"
 case "archive":
  endpoint="https://archive.org/advancedsearch.php"
 case "indexer":
  endpoint=os.Getenv("CLOUDFLIX_TORZNAB_URL")
  key=os.Getenv("CLOUDFLIX_TORZNAB_KEY")
  if endpoint==""{respond(w,200,map[string]bool{"unconfigured":true});return}
 default:
  fail(w,404,"Unknown search source.");return
 }
 // Independent budgets keep a slow indexer from blocking library or TMDB results.
 s:=&a.search
 id:=source+" "+strings.ToLower(query)
 s.mu.Lock()
 if page,ok:=s.pages[id];ok && time.Now().Before(page.expires){
  s.mu.Unlock()
  respond(w,200,map[string]any{"results":page.hits});return
 }
 if s.active>=12{
  s.mu.Unlock()
  fail(w,429,"Search is busy. Try again shortly.");return
 }
 s.active++
 s.mu.Unlock()
 defer func(){s.mu.Lock();s.active--;s.mu.Unlock()}()
 ctx,cancel:=context.WithTimeout(r.Context(),5*time.Second);defer cancel()
 hits,err:=findMovies(ctx,source,endpoint,query,key)
 if err!=nil{
  fail(w,502,"This source is unavailable. Try again.");return
 }
 s.mu.Lock()
 if s.pages==nil{s.pages=make(map[string]searchPage)}
 if len(s.pages)>=128{
  for k:=range s.pages{delete(s.pages,k);break}
 }
 s.pages[id]=searchPage{hits,time.Now().Add(2*time.Minute)}
 s.mu.Unlock()
 respond(w,200,map[string]any{"results":hits})
}

func findMovies(ctx context.Context,source,endpoint,query,key string)([]searchHit,error){
 req,err:=http.NewRequestWithContext(ctx,"GET",endpoint,nil)
 if err!=nil{return nil,err}
 q:=req.URL.Query()
 title,year:=query,""
 if parts:=searchYear.FindStringSubmatch(query);parts!=nil{title,year=parts[1],parts[2]}
 switch source{
 case "tmdb":
  q.Set("query",title)
  q.Set("include_adult","false")
  if year!=""{q.Set("year",year)}
  req.URL.RawQuery=q.Encode()
  applyTMDBAuthentication(req,key)
 case "archive":
  // Quote individual words so title text cannot supply search operators.
  words:=searchWords.FindAllString(title,-1)
  if len(words)==0{return []searchHit{},nil}
  filter:=`mediatype:movies AND title:("`+strings.Join(words,`" AND "`)+`") AND format:"Archive BitTorrent" AND (format:"MPEG4" OR format:"h.264" OR format:"Matroska") AND licenseurl:* AND btih:*`
  if year!=""{filter+=" AND year:"+year}
  q.Set("q",filter)
  q["fl[]"]=[]string{"identifier","title","btih","year","licenseurl"}
  q.Set("rows","20")
  q.Set("output","json")
  req.URL.RawQuery=q.Encode()
 case "indexer":
  q.Set("t","search")
  q.Set("cat","2000")
  q.Set("limit","20")
  q.Set("q",query)
  if key!=""{q.Set("apikey",key)}
  req.URL.RawQuery=q.Encode()
 }
 res,err:=searchHTTP.Do(req)
 if err!=nil{return nil,err}
 defer res.Body.Close()
 if res.StatusCode!=200{return nil,errors.New("search failed")}
 hits,err:=readSearch(source,io.LimitReader(res.Body,1<<20))
 if err==nil && source=="archive"{
  // Prefer the film over trailers, excerpts and similarly named uploads.
  rank:=func(hit searchHit)int{
   name:=strings.TrimSpace(hit.Title)
   if strings.EqualFold(name,title){return 0}
   if parts:=searchYear.FindStringSubmatch(name);parts!=nil && strings.EqualFold(parts[1],title){return 0}
   if strings.HasPrefix(strings.ToLower(name),strings.ToLower(title)){return 1}
   return 2
  }
  sort.SliceStable(hits,func(i,j int)bool{return rank(hits[i])<rank(hits[j])})
  hits=hits[:min(len(hits),6)]
 }
 return hits,err
}

func readSearch(source string,r io.Reader)([]searchHit,error){
 hits:=make([]searchHit,0,6)
 seen:=make(map[string]bool)
 add:=func(hit searchHit){
  hit.Hash=strings.ToLower(hit.Hash)
  hit.Title=strings.TrimSpace(hit.Title)
  if hit.Title=="" || len(hit.Title)>512 || !searchHash.MatchString(hit.Hash) || strings.Trim(hit.Hash,"0")=="" || seen[hit.Hash] || len(hits)>=20{return}
  seen[hit.Hash]=true
  // Never forward arbitrary peer hints, source URLs or API keys to the browser.
  params:=url.Values{"dn":{hit.Title}}
  if hit.ArchiveID!=""{
   id:=hit.ArchiveID
   params.Set("xs","https://archive.org/download/"+id+"/"+id+"_archive.torrent")
   params["tr"]=[]string{"http://bt1.archive.org:6969/announce","http://bt2.archive.org:6969/announce"}
  }
  hit.Magnet="magnet:?xt=urn:btih:"+hit.Hash+"&"+params.Encode()
  hits=append(hits,hit)
 }
 switch source{
 case "tmdb":
  var data struct{Results []movieMetadata}
  if err:=json.NewDecoder(r).Decode(&data);err!=nil{return nil,err}
  if data.Results==nil{return nil,errors.New("missing movie results")}
  for _,m:=range data.Results{
   if m.Title=="" || len(m.Title)>512{continue}
   hit:=searchHit{Title:m.Title,Genre:firstMovieGenre(m.GenreIDs)}
   if len(m.ReleaseDate)>=4{hit.Year=m.ReleaseDate[:4]}
   if m.Rating>0 && m.Rating<=10{hit.Rating=m.Rating}
   if strings.HasPrefix(m.Poster,"/") && len(m.Poster)<128{hit.Poster=m.Poster}
   hits=append(hits,hit)
   if len(hits)==6{break}
  }
 case "archive":
  var data struct{Response struct{Docs []json.RawMessage}}
  if err:=json.NewDecoder(r).Decode(&data);err!=nil{return nil,err}
  if data.Response.Docs==nil{return nil,errors.New("missing archive results")}
  for _,raw:=range data.Response.Docs{
   var doc struct{Identifier,Title,Btih,LicenseURL string;Year json.Number}
   if json.Unmarshal(raw,&doc)!=nil{continue}
   license,err:=url.Parse(doc.LicenseURL)
   if err!=nil || license.Hostname()!="creativecommons.org" || (!strings.HasPrefix(license.Path,"/publicdomain/")&&!strings.HasPrefix(license.Path,"/licenses/")) || !archiveItem.MatchString(doc.Identifier){continue}
   add(searchHit{Title:doc.Title,Year:doc.Year.String(),Hash:doc.Btih,ArchiveID:doc.Identifier})
  }
 case "indexer":
  var data struct{
   XMLName xml.Name `xml:"rss"`
   Items []struct{
    Title string `xml:"title"`
    Link string `xml:"link"`
    Size int64 `xml:"size"`
    Attr []struct{Name string `xml:"name,attr"`;Value string `xml:"value,attr"`} `xml:"attr"`
   } `xml:"channel>item"`
  }
  if err:=xml.NewDecoder(r).Decode(&data);err!=nil{return nil,err}
  for _,item:=range data.Items{
   if len(hits)==6{break}
   hit:=searchHit{Title:item.Title,Size:item.Size}
   link:=item.Link
   for _,a:=range item.Attr{
    switch a.Name{
    case "infohash":hit.Hash=a.Value
    case "magneturl":link=a.Value
    case "seeders":if _,err:=strconv.ParseUint(a.Value,10,32);err==nil{hit.Seeders=a.Value}
    }
   }
   if u,err:=url.Parse(link);err==nil && u.Scheme=="magnet"{
    if hash,ok:=strings.CutPrefix(u.Query().Get("xt"),"urn:btih:");ok{hit.Hash=hash}
   }
   add(hit)
  }
 }
 return hits,nil
}
