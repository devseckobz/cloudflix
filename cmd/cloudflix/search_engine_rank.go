package main

import (
 "encoding/base32"
 "encoding/hex"
 "net/url"
 "regexp"
 "slices"
 "strconv"
 "strings"
)

var indexerLabel=regexp.MustCompile(`^[\p{L}\p{N} ._()\-]{1,64}$`)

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

func releaseHash(hash string,links ...string)string{
 for _,raw:=range links{
  if !strings.HasPrefix(raw,"magnet:?") || len(raw)>16384{continue}
  u,err:=url.Parse(raw)
  if err!=nil{continue}
  for _,topic:=range u.Query()["xt"]{
   if value,ok:=strings.CutPrefix(strings.ToLower(topic),"urn:btih:");ok && normalizeInfoHash(value)!=""{return value}
  }
 }
 return hash
}

func searchSeeds(hit searchHit)int{
 n,_:=strconv.Atoi(hit.Seeders)
 return n
}

// Report only hints present in the release name. A search result is not a
// media probe, and unsupported or ambiguous labels should remain blank.
type releaseLabel struct{
 pattern *regexp.Regexp
 name string
}
func label(pattern,name string)releaseLabel{
 return releaseLabel{regexp.MustCompile(`(?i)\b(?:`+pattern+`)\b`),name}
}
var releaseQuality=[]releaseLabel{
 label(`2160[pi]?|4k|uhd`,"4K"),
 label(`1080[pi]?|full[ .-]?hd`,"1080p"),
 label(`720[pi]?`,"720p"),
 label(`480[pi]?`,"480p"),
}
var releaseCodec=[]releaseLabel{
 label(`h[ .-]?265|x265|hevc`,"HEVC"),
 label(`h[ .-]?264|x264|avc`,"H.264"),
 label(`av1`,"AV1"),
 label(`vp9`,"VP9"),
}
var releaseAudio=[]releaseLabel{
 label(`atmos`,"Atmos"),
 label(`truehd`,"TrueHD"),
 label(`dts(?:-hd)?`,"DTS"),
 label(`e[ .-]?ac[ .-]?3|ddp(?:[257]\.\d)?`,"E-AC-3"),
 label(`ac[ .-]?3`,"AC-3"),
 label(`aac(?:[257]\.\d)?`,"AAC"),
 label(`opus`,"Opus"),
}
var releaseExtra=regexp.MustCompile(`\b(trailer|preview|sample|teaser|soundtrack|promo|featurette|behind the scenes)\b`)
var releaseDate=regexp.MustCompile(`\b(19|20)\d\d\b`)

func firstReleaseLabel(title string,labels []releaseLabel)string{
 for _,l:=range labels{if l.pattern.MatchString(title){return l.name}}
 return ""
}
func releaseWords(title string)string{
 return strings.ToLower(strings.Join(searchWords.FindAllString(title,-1)," "))
}

func releaseScore(hit searchHit,title,year string)int{
 name:=releaseWords(hit.Title)
 if title=="" || !strings.Contains(" "+name+" "," "+title+" "){return 0}
 rest:=strings.TrimSpace(strings.Replace(name,title,"",1))
 if releaseExtra.MatchString(rest){return 0}
 date:=hit.Year
 if date==""{date=releaseDate.FindString(rest)}
 score:=32
 if name==title || (date!="" && name==title+" "+date){score=54
 }else if strings.HasPrefix(name,title+" "){score=44}
 if year!="" && date!=""{
  if date!=year{return 0}
  score+=15
 }
 switch hit.Quality{
 case "1080p":score+=12
 case "4K":score+=10
 case "720p":score+=8
 case "480p":score+=4
 }
 if hit.Codec=="H.264"{score+=4}
 if hit.Audio=="AAC"{score+=3}
 if hit.Seeders=="0"{score-=20}else if hit.Seeders!=""{score+=min(12,searchSeeds(hit))}
 return min(100,max(0,score))
}

func rankReleases(hits []searchHit,kind,query,key string)[]searchHit{
 title,year:=query,""
 if parts:=searchYear.FindStringSubmatch(query);parts!=nil{title,year=parts[1],parts[2]}
 title=releaseWords(title)
 ranked:=hits[:0]
 for _,hit:=range hits{
  if key!="" && (strings.Contains(hit.Title,key)||strings.Contains(hit.Provider,key)){continue}
  name:=strings.ReplaceAll(hit.Title,"_"," ")
  if hit.Quality==""{hit.Quality=firstReleaseLabel(name,releaseQuality)}
  if hit.Codec==""{hit.Codec=firstReleaseLabel(name,releaseCodec)}
  if hit.Audio==""{hit.Audio=firstReleaseLabel(name,releaseAudio)}
  hit.Score=releaseScore(hit,title,year)
  if kind=="open" && hit.Score>0{hit.Score=min(100,hit.Score+30)}
  ranked=append(ranked,hit)
 }
 slices.SortStableFunc(ranked,func(a,b searchHit)int{
  if a.Score!=b.Score{return b.Score-a.Score}
  return searchSeeds(b)-searchSeeds(a)
 })
 limit:=12
 if kind=="archive"{limit=6}
 if len(ranked)>limit{return slices.Clone(ranked[:limit])}
 return ranked
}
