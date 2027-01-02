package main

import (
 "context"
 "encoding/base32"
 "encoding/hex"
 "encoding/json"
 "net/http"
 "net/url"
 "slices"
 "strconv"
 "strings"
 "time"
 "unicode"
)

func findKnaben(ctx context.Context,endpoint,query string)([]searchHit,error){
 hits,err:=fetchKnaben(ctx,endpoint,query)
 if err!=nil{return nil,err}
 return rankReleases(hits,query),nil
}

func fetchKnaben(ctx context.Context,endpoint,term string)([]searchHit,error){
 req,err:=http.NewRequestWithContext(ctx,"GET",endpoint,nil)
 if err!=nil{return nil,err}
 req.Header.Set("User-Agent","Cloudflix/"+version)
 // Knaben v2 movie category. Include zero-seed rows for the optional UI
 // filter, leaving explicit and unsafe results excluded by the provider.
 req.URL.RawQuery=url.Values{"c":{"3000000"},"q":{term},"o":{"seeders"},"s":{"30"},"dead":{""}}.Encode()
 return requestSearch(ctx,req,"knaben")
}

func normalizeInfoHash(hash string)string{
 hash=strings.TrimSpace(hash)
 if len(hash)==32{
  key,err:=base32.StdEncoding.DecodeString(strings.ToUpper(hash))
  if err!=nil{return ""}
  hash=hex.EncodeToString(key)
 }
 if !searchHash.MatchString(hash) || strings.Trim(hash,"0")==""{return ""}
 return strings.ToLower(hash)
}

// Accept a public v1 hash or extract it from a magnet. If both are supplied
// they must agree. Never trust a provider's trackers, peers, source URLs or
// arbitrary query parameters, even when the hash is valid.
func knabenHash(hash,raw string)string{
 id:=normalizeInfoHash(hash)
 if hash!="" && id==""{return ""}
 if raw==""{return id}
 if !strings.HasPrefix(raw,"magnet:?") || len(raw)>16384{return ""}
 values,err:=url.ParseQuery(raw[len("magnet:?"):])
 if err!=nil{return ""}
 found:=""
 for _,xt:=range values["xt"]{
  if value,ok:=strings.CutPrefix(strings.ToLower(xt),"urn:btih:");ok{
   v:=normalizeInfoHash(value)
   if v=="" || (id!="" && v!=id) || (found!="" && v!=found){return ""}
   found=v
  }
 }
 return found
}

func knabenHits(items []json.RawMessage)[]searchHit{
 hits:=make([]searchHit,0,len(items))
 now:=time.Now().Unix()
 for _,raw:=range items{
  var r struct{
   Title,Hash,MagnetURL,Date string
   Bytes int64
   Seeders *uint32
   CategoryID []int
  }
  if json.Unmarshal(raw,&r)!=nil || r.Bytes<0{continue}
  if len(r.CategoryID)>0 && !slices.Contains(r.CategoryID,3000000){continue}
  title:=strings.TrimSpace(r.Title)
  if title=="" || len(title)>512 || strings.IndexFunc(title,func(r rune)bool{return unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control,r)})>=0{continue}
  if lower:=strings.ToLower(title);strings.Contains(lower,"://") || strings.Contains(lower,"magnet:"){continue}
  id:=knabenHash(r.Hash,r.MagnetURL)
  if id==""{continue}
  hit:=searchHit{Title:title,Provider:"Knaben",Hash:id,Size:r.Bytes,Magnet:"magnet:?xt=urn:btih:"+id+"&dn="+url.QueryEscape(title)}
  if r.Seeders!=nil{hit.Seeders=strconv.FormatUint(uint64(*r.Seeders),10)}
  if date,err:=time.Parse(time.RFC3339,r.Date);err==nil && date.Unix()>0 && date.Unix()<=now{hit.Published=date.Unix()}
  hits=append(hits,hit)
 }
 return hits
}

// A translated title may have no peers. Rank each set against its own
// language, then keep the live copy when both names map to one hash.
func originalReleases(ctx context.Context,p searchProvider,query string,hits []searchHit)([]searchHit,error){
 for _,h:=range hits{if h.Seeders!="0"{return hits,nil}}
 title,year:=searchTitle(query)
 if strings.EqualFold(title,p.Original){return hits,nil}
 alternate:=p.Original
 if year!=""{alternate+=" "+year}
 more,err:=findKnaben(ctx,p.URL,alternate)
 if err!=nil{return nil,err}
 for _,h:=range hits{
  if !slices.ContainsFunc(more,func(m searchHit)bool{return m.Hash==h.Hash}){more=append(more,h)}
 }
 slices.SortStableFunc(more,releaseOrder)
 if len(more)>24{more=more[:24]}
 return more,nil
}
