package main

import (
 "context"
 "encoding/json"
 "encoding/xml"
 "errors"
 "io"
 "net/http"
 "net/url"
 "regexp"
 "strconv"
 "strings"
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
 Provider string `json:"provider,omitempty"`
 Quality string `json:"quality,omitempty"`
 Codec string `json:"codec,omitempty"`
 Audio string `json:"audio,omitempty"`
 Score int `json:"score"`
}

var searchHTTP=&http.Client{CheckRedirect:func(*http.Request,[]*http.Request)error{return http.ErrUseLastResponse}}
var searchWords=regexp.MustCompile(`[\p{L}\p{N}]+`)
var searchHash=regexp.MustCompile(`(?i)^[0-9a-f]{40}$`)
var archiveItem=regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,159}$`)
var searchYear=regexp.MustCompile(`^(.+)\s+\(?(19[0-9]{2}|20[0-9]{2})\)?$`)

func (a *application) searchMovies(w http.ResponseWriter,r *http.Request){
 source:=r.PathValue("source")
 query:=strings.Join(strings.Fields(r.URL.Query().Get("q"))," ")
 if utf8.RuneCountInString(query)<3 || len(query)>400 || !searchWords.MatchString(query) || strings.Contains(query,"://") || strings.Contains(strings.ToLower(query),"magnet:"){
  fail(w,400,"Search by movie title.");return
 }
 var p searchProvider
 if source=="tmdb"{
  a.engine.mu.Lock()
  p=searchProvider{ID:source,Name:"TMDB",Kind:source,URL:"https://api.themoviedb.org/3/search/movie",Key:a.engine.tmdbKey,Enabled:a.engine.tmdbKey!=""}
  a.engine.mu.Unlock()
 }else{
  var ok bool
  p,ok=a.lookupSearchProvider(source)
  if !ok && source!="indexer"{fail(w,404,"Unknown search source.");return}
 }
 if !p.Enabled{respond(w,200,map[string]bool{"unconfigured":true});return}
 hits,err:=a.search.query(r.Context(),p,query)
 switch err{
 case nil:respond(w,200,map[string]any{"results":hits})
 case errSearchBusy:fail(w,429,"Search is busy. Try again shortly.")
 case errSearchCooldown:fail(w,503,"This source is temporarily paused. Try again shortly.")
 default:fail(w,502,"This source is unavailable. Try again.")
 }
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
 case "prowlarr":
  // Include a leading slash even when the configured base has no path.
  req.URL.Path=strings.TrimRight(req.URL.Path,"/")+"/api/v1/search"
  q.Set("query",query)
  q.Set("categories","2000")
  q.Set("type","search")
  q.Set("limit","50")
  req.URL.RawQuery=q.Encode()
  req.Header.Set("X-Api-Key",key)
 default:return nil,errors.New("unknown source")
 }
 res,err:=searchHTTP.Do(req)
 if err!=nil{return nil,err}
 defer res.Body.Close()
 if res.StatusCode!=200{return nil,errors.New("search failed")}
 hits,err:=readSearch(source,io.LimitReader(res.Body,1<<20))
 if err!=nil{return nil,err}
 if source=="tmdb"{return hits,nil}
 return rankReleases(hits,source,query,key),nil
}

func readSearch(source string,r io.Reader)([]searchHit,error){
 hits:=make([]searchHit,0,6)
 seen:=make(map[string]int)
 add:=func(hit searchHit){
  hit.Hash=normalizeInfoHash(hit.Hash)
  hit.Title=strings.TrimSpace(hit.Title)
  if hit.Title=="" || len(hit.Title)>512 || hit.Hash=="" || len(hits)>=50{return}
  if i,ok:=seen[hit.Hash];ok{
   if hits[i].Seeders=="" || searchSeeds(hit)>searchSeeds(hits[i]){
    hits[i].Seeders=hit.Seeders
    if hit.Provider!=""{hits[i].Provider=hit.Provider}
   }
   return
  }
  seen[hit.Hash]=len(hits)
  if hit.Size<0{hit.Size=0}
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
   year:=doc.Year.String()
   if len(year)!=4{year=""}
   add(searchHit{Title:doc.Title,Year:year,Hash:doc.Btih,ArchiveID:doc.Identifier})
  }
 case "prowlarr":
  var items []struct{
   Title,Indexer,Protocol,InfoHash,MagnetURL,DownloadURL string
   Size int64
   Seeders *uint32
  }
  if err:=json.NewDecoder(r).Decode(&items);err!=nil{return nil,err}
  if items==nil{return nil,errors.New("missing Prowlarr results")}
  for _,item:=range items{
   if item.Protocol!="" && !strings.EqualFold(item.Protocol,"torrent"){continue}
   hit:=searchHit{Title:item.Title,Size:item.Size,Hash:releaseHash(item.InfoHash,item.MagnetURL,item.DownloadURL)}
   if item.Seeders!=nil{hit.Seeders=strconv.FormatUint(uint64(*item.Seeders),10)}
   label:=strings.TrimPrefix(item.Indexer,indexerPrefix)
   if indexerLabel.MatchString(label){hit.Provider=label}
   add(hit)
  }
 case "indexer":
  var data struct{
   XMLName xml.Name `xml:"rss"`
   Items []struct{
    Title string `xml:"title"`
    Link string `xml:"link"`
    Enclosure struct{URL string `xml:"url,attr"`} `xml:"enclosure"`
    Size int64 `xml:"size"`
    Attr []struct{Name string `xml:"name,attr"`;Value string `xml:"value,attr"`} `xml:"attr"`
   } `xml:"channel>item"`
  }
  if err:=xml.NewDecoder(r).Decode(&data);err!=nil{return nil,err}
  for _,item:=range data.Items{
   hit:=searchHit{Title:item.Title,Size:item.Size}
   var link string
   for _,a:=range item.Attr{
    switch a.Name{
    case "infohash":hit.Hash=a.Value
    case "magneturl":link=a.Value
    case "seeders":if _,err:=strconv.ParseUint(a.Value,10,32);err==nil{hit.Seeders=a.Value}
    }
   }
   hit.Hash=releaseHash(hit.Hash,link,item.Link,item.Enclosure.URL)
   add(hit)
  }
 }
 return hits,nil
}
