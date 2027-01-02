package main

import (
 "context"
 "encoding/json"
 "errors"
 "io"
 "net/http"
 "regexp"
 "strings"
 "time"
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
 OriginalTitle string `json:"originalTitle,omitempty"`
 Playback string `json:"playback,omitempty"`
 Published int64 `json:"published,omitempty"`
 Provider string `json:"provider,omitempty"`
 Quality string `json:"quality,omitempty"`
 Codec string `json:"codec,omitempty"`
 Audio string `json:"audio,omitempty"`
 Score int `json:"score"`
}

var searchHTTP=&http.Client{CheckRedirect:func(*http.Request,[]*http.Request)error{return http.ErrUseLastResponse}}
var searchWords=regexp.MustCompile(`[\p{L}\p{N}]+`)
var searchHash=regexp.MustCompile(`(?i)^[0-9a-f]{40}$`)
var searchYear=regexp.MustCompile(`^(.+)\s+\(?(19[0-9]{2}|20[0-9]{2})\)?$`)
var errSearchResponse=errors.New("invalid search response")

func searchTitle(query string)(string,string){
 if m:=searchYear.FindStringSubmatch(query);m!=nil{return strings.TrimSpace(m[1]),m[2]}
 return query,""
}

func findMovies(ctx context.Context,source,endpoint,query,key string)([]searchHit,error){
 title,year:=searchTitle(query)
 if source=="knaben"{
  term:=title
  if year!=""{term+=" "+year}
  hits,err:=findKnaben(ctx,endpoint,term)
  if err!=nil || year==""{return hits,err}
  for _,h:=range hits{if h.Seeders!="0"{return hits,nil}}
  // Some release names omit the year. Keep the selected movie's year
  // when validating the second response so a remake cannot sneak in.
  more,err:=fetchKnaben(ctx,endpoint,title)
  if err!=nil{return nil,err}
  return rankReleases(append(hits,more...),query),nil
 }
 if source!="tmdb"{return nil,errSearchResponse}
 req,err:=http.NewRequestWithContext(ctx,"GET",endpoint,nil)
 if err!=nil{return nil,err}
 q:=req.URL.Query()
 q.Set("query",title)
 q.Set("include_adult","false")
 if year!=""{q.Set("year",year)}
 req.URL.RawQuery=q.Encode()
 applyTMDBAuthentication(req,key)
 return requestSearch(ctx,req,source)
}

func requestSearch(ctx context.Context,req *http.Request,source string)([]searchHit,error){
 req.Header.Set("Accept","application/json")
 hits,err:=executeSearch(ctx,req,source)
 budget,_:=ctx.Value(requestBudgetKey{}).(*requestBudget)
 if budget==nil || budget.retried || !retrySearch(err){return hits,err}
 if deadline,ok:=ctx.Deadline();!ok || time.Until(deadline)<=500*time.Millisecond{return hits,err}
 budget.retried=true
 select{
 case <-ctx.Done():return nil,ctx.Err()
 case <-time.After(150*time.Millisecond):
 }
 return executeSearch(ctx,req.Clone(ctx),source)
}

func executeSearch(ctx context.Context,req *http.Request,source string)([]searchHit,error){
 if err:=waitSearchRequest(ctx);err!=nil{return nil,err}
 res,err:=searchHTTP.Do(req)
 if err!=nil{return nil,err}
 defer res.Body.Close()
 if res.StatusCode!=http.StatusOK{return nil,&searchHTTPError{status:res.StatusCode,retryAfter:res.Header.Get("Retry-After")}}
 return readSearch(source,res.Body)
}

func readSearch(source string,r io.Reader)([]searchHit,error){
 limited:=&io.LimitedReader{R:r,N:(1<<20)+1}
 dec:=json.NewDecoder(limited)
 var data struct{
  Results []struct{
   movieMetadata
   OriginalTitle string `json:"original_title"`
  }
  Hits []json.RawMessage
 }
 if dec.Decode(&data)!=nil || dec.Decode(new(json.RawMessage))!=io.EOF || limited.N==0{return nil,errSearchResponse}
 if source=="knaben"{
  if data.Hits==nil || len(data.Hits)>100{return nil,errSearchResponse}
  return knabenHits(data.Hits),nil
 }
 if source!="tmdb" || data.Results==nil{return nil,errSearchResponse}
 hits:=make([]searchHit,0,6)
 for _,m:=range data.Results{
  if m.Title=="" || len(m.Title)>512{continue}
  hit:=searchHit{Title:m.Title,Genre:firstMovieGenre(m.GenreIDs)}
  if len(m.ReleaseDate)>=4{hit.Year=m.ReleaseDate[:4]}
  if m.Rating>0 && m.Rating<=10{hit.Rating=m.Rating}
  if strings.HasPrefix(m.Poster,"/") && len(m.Poster)<128{hit.Poster=m.Poster}
  if len(m.OriginalTitle)<=400 && !strings.EqualFold(m.Title,m.OriginalTitle){hit.OriginalTitle=m.OriginalTitle}
  hits=append(hits,hit)
  if len(hits)==6{break}
 }
 return hits,nil
}
