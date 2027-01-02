package main

import (
 "math/bits"
 "regexp"
 "slices"
 "strconv"
 "strings"
 "time"
)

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
var releaseExtra=regexp.MustCompile(`\b(trailers?|preview|samples?|teaser|soundtrack|promo|featurette|behind the scenes|episodes?|ep\d+|s\d{1,2}(e\d+)?|\d{1,2}x\d{2}|season|collection|trilogy|duology|box set|pack|extras)\b`)
var releaseUnsafe=regexp.MustCompile(`(?i)\.(exe|msi|bat|cmd|com|apk|lnk|scr|zip|rar|7z|iso|avi|flv|webm|mov|wmv|mp3|m4a|srt|m4v)(\s|$)`)
var releaseDate=regexp.MustCompile(`\b(19|20)\d\d\b`)
var sequel=regexp.MustCompile(`^(?:part |chapter )?(?:[0-9]{1,2}|ii|iii|iv|v|vi|vii|viii|ix|x)(?: |$)`)
var mkvRelease=regexp.MustCompile(`(?i)\bmkv\b`)
var shortTitleTail=regexp.MustCompile(`^(?:(?:19|20)\d{2}|(?:480|720|1080|2160)[pi]?|4k|uhd|3d|blu ?ray|b[dr]rip|web(?:rip|dl)?|dvd(?:rip)?|h(?:264|265)?|x26[45]|hevc|av1|remux|extended|unrated|remastered|mkv|mp4)(?: |$)`)

func firstReleaseLabel(title string,labels []releaseLabel)string{
 for _,l:=range labels{if l.pattern.MatchString(title){return l.name}}
 return ""
}
func releaseWords(title string)string{
 return strings.ToLower(strings.Join(searchWords.FindAllString(title,-1)," "))
}

// Playback labels are estimates. Only the player can probe the actual file.
func playbackHint(hit searchHit,name string)string{
 switch hit.Codec{
 case "HEVC","AV1","VP9":return "device"
 case "H.264":
  if hit.Audio=="AAC"{
   if mkvRelease.MatchString(name){return "remux"}
   return "direct"
  }
 }
 switch hit.Audio{
 case "TrueHD","Atmos","DTS","AC-3","E-AC-3":return "audio"
 }
 return "unknown"
}

// Compare whole words, then inspect only the rest of the release name.
// Numeric movie titles and titles that contain words like "Trailer" must
// not be mistaken for dates, episodes or bonus clips.
func scoreRelease(h *searchHit,title,year string,now int64)int{
 name:=" "+releaseWords(h.Title)+" "
 pos:=strings.Index(name," "+title+" ")
 if title=="" || pos<0 || releaseUnsafe.MatchString(h.Title){return 0}
 suffix:=strings.TrimSpace(name[pos+len(title)+1:])
 // For very short names a whole-word match can still be a different
 // movie from the same year, e.g. “Up” and “Up in the Air” (2009).
 if len(title)<=3{
  if pos>0 && !strings.HasPrefix(h.Title,"["){return 0}
  if suffix!="" && !shortTitleTail.MatchString(suffix){return 0}
 }
 rest:=name[:pos]+" "+suffix
 if releaseExtra.MatchString(rest) || sequel.MatchString(suffix){return 0}
 date:=releaseDate.FindString(rest)
 if year!="" && date!="" && date!=year{return 0}
 h.Year=date
 score:=24
 if pos==0{score=30}
 if date!="" && date==year{score+=15}
 if h.Seeders=="0"{score-=20}else{score+=min(20,2*bits.Len(uint(searchSeeds(*h))))}
 switch h.Quality{
 case "1080p":score+=15
 case "4K":score+=13
 case "720p":score+=10
 case "480p":score+=5
 }
 switch h.Playback{
 case "direct":score+=10
 case "remux":score+=8
 case "device":score+=5
 case "audio":score+=3
 }
 // Prefer a smaller file within the same quality band as a tie breaker.
 if h.Size>0{
  limit:=int64(2<<30)
  if h.Quality=="4K"{limit=8<<30}
  if h.Quality=="720p" || h.Quality=="480p"{limit=1<<30}
  if h.Size<=limit{score+=5}else if h.Size<=limit*2{score+=3}
 }
 if h.Published>0 && h.Published<=now{
  days:=(now-h.Published)/86400
  if days<=30{score+=5}else if days<=365{score+=3}
 }
 return score
}

func rankReleases(hits []searchHit,query string)[]searchHit{
 title,year:=searchTitle(query)
 title=releaseWords(title)
 now:=time.Now().Unix()
 ranked:=hits[:0]
 seen:=make(map[string]int,len(hits))
 for _,hit:=range hits{
  name:=strings.ReplaceAll(hit.Title,"_"," ")
  hit.Quality=firstReleaseLabel(name,releaseQuality)
  hit.Codec=firstReleaseLabel(name,releaseCodec)
  hit.Audio=firstReleaseLabel(name,releaseAudio)
  hit.Playback=playbackHint(hit,name)
  hit.Score=scoreRelease(&hit,title,year,now)
  if hit.Score<=0{continue}
  if hit.Hash!=""{
   if i,ok:=seen[hit.Hash];ok{
    if releaseOrder(hit,ranked[i])<0{ranked[i]=hit}
    continue
   }
   seen[hit.Hash]=len(ranked)
  }
  ranked=append(ranked,hit)
 }
 slices.SortStableFunc(ranked,releaseOrder)
 if len(ranked)>24{return slices.Clone(ranked[:24])}
 return ranked
}

func releaseOrder(a,b searchHit)int{
 // A duplicate with richer labels but zero seeds must never hide a live copy.
 if a.Seeders=="0" && b.Seeders!="0"{return 1}
 if b.Seeders=="0" && a.Seeders!="0"{return -1}
 if a.Score!=b.Score{return b.Score-a.Score}
 if d:=searchSeeds(b)-searchSeeds(a);d!=0{return d}
 return strings.Compare(a.Hash,b.Hash)
}
