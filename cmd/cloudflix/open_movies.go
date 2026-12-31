package main

import (
 "net/url"
)

// MP4 releases in WebTorrent's open film collection. Hashes and total sizes
// come from https://webtorrent.io/free-torrents (verified against metainfo).
// The Tears of Steel release there is WebM, which Cloudflix cannot import.
var openFilms=[]struct{
 title,year,slug,hash string
 size int64
}{
 {"Big Buck Bunny","2008","big-buck-bunny","dd8255ecdc7ca55fb0bbf81323d87062db1f6d1c",276445467},
 {"Cosmos Laundromat","2015","cosmos-laundromat","c9e15763f722f23e98a29decdfae341b98d53056",220864086},
 {"Sintel","2010","sintel","08ada5a7a6183aae1e09d831df6748d566095a10",129302391},
}

func openMovieHits(query string)[]searchHit{
 year:=""
 if parts:=searchYear.FindStringSubmatch(query);parts!=nil{query,year=parts[1],parts[2]}
 query=releaseWords(query)
 if query=="cosmos laundromat first cycle"{query="cosmos laundromat"}
 hits:=[]searchHit{}
 if len(query)<3{return hits}
 for _,film:=range openFilms{
  if releaseWords(film.title)!=query || (year!="" && film.year!=year){continue}
  params:=url.Values{"dn":{film.title},"xs":{"https://webtorrent.io/torrents/"+film.slug+".torrent"}}
  hits=append(hits,searchHit{Title:film.title,Year:film.year,Size:film.size,Hash:film.hash,Magnet:"magnet:?xt=urn:btih:"+film.hash+"&"+params.Encode()})
 }
 return hits
}
