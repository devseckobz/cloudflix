package main

import (
 "context"
 "database/sql"
 "encoding/json"
 "errors"
 "fmt"
 "io"
 "net"
 "net/http"
 "net/netip"
 "net/url"
 "os"
 "path/filepath"
 "regexp"
 "sort"
 "strconv"
 "strings"
 "sync"
 "time"

 "github.com/anacrolix/torrent"
 "github.com/anacrolix/torrent/iplist"
 "github.com/devseckobz/cloudflix/internal/outbound"
)

type entry struct {
 hash string
 queuePosition int64
 magnet string
 torrent *torrent.Torrent
 paused bool
 title string
 year string
 genre string
 hasOverview bool
 poster string
 backdrop string
 rating float64
 lookedUp bool
 attempts int
 retryAt time.Time
 validated bool
 rejectionReason string
 owner *storedOwnership // protects existing files until live metadata takes over
 fresh bool // a new magnet has never been allowed to request payload
 // Proof-of-completion cache. Verification walks every piece of every
 // selected file, which is far too expensive to repeat on the 2s SSE tick for
 // a large library. A positive result is remembered while the torrent still
 // reports every selected byte as downloaded; a negative one is retried no
 // more than once a second.
 verified bool
 verifiedAt time.Time
 // Per-file proof cache for the media and MKV handlers. A player issues dozens
 // of range requests per minute, and each used to re-walk every piece of the
 // requested file (~0.5 MB of allocations for a 20k-piece movie). A verified
 // file stays verified.
 verifiedFiles map[string]bool
 // Used only by the legacy prewarm test fixture.
 prewarmed map[string]bool
 fileManifest *torrentFileManifest // transient torrent metadata; never stored in SQLite
 library *libraryMovie
 inspectingFiles bool
 inspectedFilesOnce bool
 fileInspectionError string
 fileInspectionCancel chan struct{}
}
type engine struct{
 mu sync.Mutex
 client *torrent.Client
 db *sql.DB
 downloads string
 cacheDir string // playback-cache directory; empty disables cache cleanup
 libraryDir string
 playback *mkvManager
 tmdbKey string
 entries map[string]*entry
 activeFileInspections int
 diskSpace func(string)(uint64,uint64,error)
 // Legacy fixture hook. Production playback is on demand.
 prewarm func(hash,path string)
}
// Older Cloudflix SQLite catalogs did not store TMDB ratings.
// Add the column in place without removing any existing movies or downloads.
func ensureMovieRatingSchema(db *sql.DB) error {
 rows,err:=db.Query("PRAGMA table_info(torrents)")
 if err!=nil{return err}
 found:=false
 for rows.Next(){
  var index,required,pk int
  var name,fieldType string
  var defaultValue sql.NullString
  if err:=rows.Scan(&index,&name,&fieldType,&required,&defaultValue,&pk);err!=nil{rows.Close();return err}
  if name=="rating"{found=true}
 }
 if err:=rows.Err();err!=nil{rows.Close();return err}
 if err:=rows.Close();err!=nil{return err}
 if found{return nil}
 _,err=db.Exec("ALTER TABLE torrents ADD COLUMN rating REAL NOT NULL DEFAULT 0")
 return err
}

// Track magnets rejected after metadata inspection without requesting payloads.
func ensureMediaSchema(db *sql.DB) error {
 rows,err:=db.Query("PRAGMA table_info(torrents)")
 if err!=nil{return err}
 found:=false
 for rows.Next(){
  var index,required,pk int
  var name,typ string
  var def sql.NullString
  if err:=rows.Scan(&index,&name,&typ,&required,&def,&pk);err!=nil{rows.Close();return err}
  if name=="rejection_reason"{found=true}
 }
 if err:=rows.Err();err!=nil{rows.Close();return err}
 if err:=rows.Close();err!=nil{return err}
 if found{return nil}
 _,err=db.Exec("ALTER TABLE torrents ADD COLUMN rejection_reason TEXT NOT NULL DEFAULT ''")
 return err
}

func allowedMediaPath(path string)bool{
 if path=="" || strings.Contains(path,"\\"){return false}
 for _,part:=range strings.Split(path,"/"){
  if part=="" || part=="." || part==".."{return false}
 }
 local:=filepath.FromSlash(path)
 if !filepath.IsLocal(local) || filepath.ToSlash(local)!=path{return false}
 ext:=strings.ToLower(filepath.Ext(path))
 return ext==".mp4" || ext==".mkv" || ext==".srt"
}

func isMovieVideo(name string)bool{
 ext:=strings.ToLower(filepath.Ext(name))
 return ext==".mp4" || ext==".mkv"
}

// Confirm every selected file piece is fully hash-verified before playback.
// BytesCompleted also includes dirty/unverified chunks, so it alone is not
// sufficient proof of a finished video or subtitle.
func verifiedFile(file *torrent.File)bool{
 if file.Length()<=0{return false}
 states:=file.State()
 if len(states)==0{return false}
 for _,piece:=range states{
  if !piece.Ok || !piece.Complete{return false}
 }
 return true
}

// How long a failed completion proof is trusted before the O(pieces) walk is
// attempted again. A torrent that is genuinely complete but still hashing must
// not pay the walk on every 2s snapshot tick.
const verifiedRecheckInterval=time.Second

// completedLocked proves that every selected media file is fully hash-verified,
// memoizing the expensive piece walk. size and completed come from the caller's
// already-computed selectedFileStats pass, so a finished movie costs O(1) per
// snapshot instead of O(pieces), which is what used to stall the engine mutex
// (and every concurrent media range request behind it).
//
// Caller holds e.mu. Once a torrent is proven complete it stays complete: this
// application never shrinks or re-fetches a finished download, and the entry
// (and this cache with it) is dropped when the torrent is removed.
func (e *engine) completedLocked(item *entry,tt *torrent.Torrent,size,completed int64)bool{
 if tt==nil || tt.Info()==nil || size<=0 || completed<size{
  item.verified=false
  return false
 }
 if item.verified{return true}
 if time.Since(item.verifiedAt)<verifiedRecheckInterval{return false}
 item.verifiedAt=time.Now()
 // Reuse the per-file proof cache so a completed movie is walked at most once
 // per process, not once per snapshot tick.
 foundVideo:=false
 for _,file:=range tt.Files(){
  path:=filepath.ToSlash(file.Path())
  if !allowedMediaPath(path) || file.Length()<=0{continue}
  if !e.fileVerifiedLocked(item,tt,path){return false}
  if isMovieVideo(path){foundVideo=true}
 }
 if !foundVideo{return false}
 item.verified=true
 return true
}

// fileVerifiedLocked reports whether a single selected media file is fully
// hash-verified, memoizing the per-file piece walk. Every authenticated range
// request for a movie used to repeat that walk while holding e.mu.
//
// Caller holds e.mu.
func (e *engine) fileVerifiedLocked(item *entry,tt *torrent.Torrent,path string)bool{
 if item==nil || item.rejectionReason!="" || tt==nil || tt.Info()==nil{return false}
 if item.verifiedFiles!=nil && item.verifiedFiles[path]{return true}
 for _,file:=range tt.Files(){
  if filepath.ToSlash(file.Path())!=path || !allowedMediaPath(path) || file.Length()<=0{continue}
  if !verifiedFile(file){return false}
  if item.verifiedFiles==nil{item.verifiedFiles=make(map[string]bool,2)}
  item.verifiedFiles[path]=true
  return true
 }
 return false
}

func selectedFileStats(tt *torrent.Torrent)(size,completed int64,files []map[string]any){
 files=make([]map[string]any,0)
 if tt==nil || tt.Info()==nil{return}
 complete:=tt.Complete().Bool()
 for _,file:=range tt.Files(){
  path:=filepath.ToSlash(file.Path())
  if !allowedMediaPath(path){continue}
  n:=file.Length()
  if n<=0{continue}
  downloaded:=n
  if !complete{downloaded=file.BytesCompleted()}
  if downloaded<0{downloaded=0}
  if downloaded>n{downloaded=n}
  size+=n
  completed+=downloaded
  files=append(files,map[string]any{"path":path,"size":n,"completed":downloaded})
 }
 return
}

// Keep file listings small enough for the API while preserving the full count.
const maxManifestFiles=300
const maxManifestPathBytes=1024

type manifestFile struct {
 Path string `json:"path"`
 Size int64 `json:"size"`
 Selected bool `json:"selected"`
}

type torrentFileManifest struct {
 Files []manifestFile `json:"files"`
 Total int `json:"total"`
}

// Only filenames and sizes are stored. No torrent data is downloaded by inspection.
func buildFileManifest(files []manifestFile,hasMovie bool)torrentFileManifest{
 manifest:=torrentFileManifest{Files:make([]manifestFile,0),Total:len(files)}
 for _,file:=range files{
  if len(manifest.Files)>=maxManifestFiles{break}
  if len(file.Path)>maxManifestPathBytes || file.Path==""{continue}
  if file.Size<0{file.Size=0}
  file.Selected=hasMovie && file.Size>0 && allowedMediaPath(file.Path)
  manifest.Files=append(manifest.Files,file)
 }
 return manifest
}

// Purge persistent lists left by v0.1.14. New installations never create
// the file_manifest column, and no code writes these filenames to SQLite.
func purgeLegacyFileManifests(db *sql.DB)error{
 rows,err:=db.Query("PRAGMA table_info(torrents)")
 if err!=nil{return err}
 exists:=false
 for rows.Next(){
  var index,required,pk int
  var name,typ string
  var def sql.NullString
  if err:=rows.Scan(&index,&name,&typ,&required,&def,&pk);err!=nil{rows.Close();return err}
  if name=="file_manifest"{exists=true}
 }
 if err:=rows.Err();err!=nil{rows.Close();return err}
 if err:=rows.Close();err!=nil{return err}
 if !exists{return nil}
 _,err=db.Exec("UPDATE torrents SET file_manifest='' WHERE file_manifest!=''")
 return err
}

// Movie genre comes from TMDB's genre_ids on search results.
// The migration requeues existing matched movies exactly once so their
// genre can be backfilled, without modifying movie files or existing art.
func ensureMovieGenreSchema(db *sql.DB)error{
 rows,err:=db.Query("PRAGMA table_info(torrents)")
 if err!=nil{return err}
 found:=false
 for rows.Next(){
  var index,required,pk int
  var name,typ string
  var def sql.NullString
  if err:=rows.Scan(&index,&name,&typ,&required,&def,&pk);err!=nil{rows.Close();return err}
  if name=="genre"{found=true}
 }
 if err:=rows.Err();err!=nil{rows.Close();return err}
 if err:=rows.Close();err!=nil{return err}
 if found{return nil}
 if _,err:=db.Exec("ALTER TABLE torrents ADD COLUMN genre TEXT NOT NULL DEFAULT ''");err!=nil{return err}
 _,err=db.Exec("UPDATE torrents SET looked_up=0 WHERE looked_up=1 AND rejection_reason=''")
 return err
}

var tmdbMovieGenres=map[int]string{
 28:"Action",12:"Adventure",16:"Animation",35:"Comedy",
 80:"Crime",99:"Documentary",18:"Drama",10751:"Family",
 14:"Fantasy",36:"History",27:"Horror",10402:"Music",
 9648:"Mystery",10749:"Romance",878:"Science Fiction",10770:"TV Movie",
 53:"Thriller",10752:"War",37:"Western",
}

func firstMovieGenre(ids []int)string{
 for _,id:=range ids{
  if name,ok:=tmdbMovieGenres[id];ok{return name}
 }
 return ""
}

// Peer and DHT sockets do not use the HTTP transport's dialer.
type peerBlocklist struct{}

func (peerBlocklist) NumRanges()int{return 1}
func (peerBlocklist) Lookup(ip net.IP)(iplist.Range,bool){
 addr,ok:=netip.AddrFromSlice(ip)
 if ok && outbound.Allowed(addr){return iplist.Range{},false}
 return iplist.Range{First:ip,Last:ip,Description:"non-public peer"},true
}

func metadataSpec(magnet string)(*torrent.TorrentSpec,error){
 spec,err:=torrent.TorrentSpecFromMagnetUri(magnet)
 if err!=nil{return nil,err}
 // The client treats explicit peers as trusted. Only pass vetted numeric
 // endpoints, so there is no second hostname resolution before dialing.
 peers:=spec.PeerAddrs[:0]
 for _,raw:=range spec.PeerAddrs{
  peer,err:=netip.ParseAddrPort(raw)
  if err==nil && peer.Port()!=0 && outbound.Allowed(peer.Addr()){peers=append(peers,peer.String())}
 }
 spec.PeerAddrs=peers
 spec.DisallowDataDownload=true
 spec.DisallowDataUpload=true
 return spec,nil
}

func addMagnetMetadataOnly(client *torrent.Client,magnet string)(*torrent.Torrent,error){
 spec,err:=metadataSpec(magnet)
 if err!=nil{return nil,err}
 tt,_,err:=client.AddTorrentSpec(spec)
 return tt,err
}

func newEngine(downloads string,db *sql.DB,key string)(*engine,error){
 if err:=ensureMovieRatingSchema(db);err!=nil{return nil,err}
 if err:=ensureMediaSchema(db);err!=nil{return nil,err}
 if err:=ensureOwnershipSchema(db);err!=nil{return nil,err}
 // Earlier releases treated a slow peer as a permanent validation failure.
 if _,err:=db.Exec("UPDATE torrents SET rejection_reason='' WHERE rejection_reason=?",legacyMetadataTimeout);err!=nil{return nil,err}
 if err:=ensureLibrarySchema(db);err!=nil{return nil,err}
 if err:=ensureMovieGenreSchema(db);err!=nil{return nil,err}
 if err:=ensureOverviewSchema(db);err!=nil{return nil,err}
 if err:=purgeLegacyFileManifests(db);err!=nil{return nil,err}
 config:=torrent.NewDefaultClientConfig()
 config.DataDir=downloads
 config.Seed=false
 config.NoUpload=true
 config.NoDefaultPortForwarding=true
 config.IPBlocklist=peerBlocklist{}
 config.HTTPDialContext=outbound.DialContext
 config.TrackerDialContext=outbound.DialContext
 config.WebTransport=outbound.Transport()
 config.MetainfoSourcesClient=outbound.Client()
 if raw:=os.Getenv("CLOUDFLIX_TORRENT_PORT");raw!=""{
  port,err:=strconv.Atoi(raw);if err!=nil || port<1 || port>65535{return nil,errors.New("invalid CLOUDFLIX_TORRENT_PORT")}
  config.ListenPort=port
 }
 client,err:=torrent.NewClient(config)
 if err!=nil{return nil,err}
 e:=&engine{client:client,db:db,downloads:downloads,cacheDir:filepath.Join(filepath.Dir(downloads),"playback-cache"),libraryDir:filepath.Join(filepath.Dir(downloads),"library"),tmdbKey:key,entries:make(map[string]*entry)}
 if key!=""{_,_=db.Exec("UPDATE torrents SET looked_up=0 WHERE (poster='' OR rating=0) AND looked_up=1")}
 rows,err:=db.Query("SELECT rowid,hash,magnet,paused,title,year,genre,poster,backdrop,rating,looked_up,rejection_reason,library,ownership,overview<>'' FROM torrents ORDER BY rowid ASC")
 if err!=nil{client.Close();return nil,err}
 defer rows.Close()
 for rows.Next(){
  var item entry
  var paused,lookedUp int
  var library,ownership string
  if err:=rows.Scan(&item.queuePosition,&item.hash,&item.magnet,&paused,&item.title,&item.year,&item.genre,&item.poster,&item.backdrop,&item.rating,&lookedUp,&item.rejectionReason,&library,&ownership,&item.hasOverview);err!=nil{client.Close();return nil,err}
  item.paused=paused!=0;item.lookedUp=lookedUp!=0
  if library!=""{
   if err:=json.Unmarshal([]byte(library),&item.library);err!=nil || item.library==nil{client.Close();return nil,fmt.Errorf("invalid library record for %s",item.hash)}
   e.entries[item.hash]=&item
   continue
  }
  item.restoreOwnership(ownership)
  if item.rejectionReason!="" {
   e.entries[item.hash]=&item
   continue
  }
  tt,err:=addMagnetMetadataOnly(client,item.magnet)
  if err!=nil{
   // Keep a broken magnet visible and protect its files until explicitly removed.
   item.rejectionReason="Could not reopen this magnet. Remove it from the queue to keep its files."
  }else{
   item.torrent=tt
  }
  e.entries[item.hash]=&item
 }
 if err:=rows.Err();err!=nil{client.Close();return nil,err}
 if err:=rows.Close();err!=nil{client.Close();return nil,err}
 for _,item:=range e.entries{if item.torrent!=nil{e.startWhenReady(item)}}
 return e,nil
}
func (e *engine) close(){e.client.Close()}
// Request metadata first and select only MP4, MKV and SRT payload files.
func (e *engine) startWhenReady(item *entry){
 tt:=item.torrent
 if tt==nil{return}
 go func(){
  select{
  case <-tt.GotInfo():
  case <-tt.Closed():
   return
  }
  e.mu.Lock()
  defer e.mu.Unlock()
  if e.entries[item.hash]!=item || item.torrent!=tt{return}
  torrentFiles:=tt.Files()
  rawFiles:=make([]manifestFile,0,min(len(torrentFiles),maxManifestFiles))
  hasVideo:=false
  for _,file:=range torrentFiles{
   path:=filepath.ToSlash(file.Path())
   size:=file.Length()
   if len(rawFiles)<maxManifestFiles{
    rawFiles=append(rawFiles,manifestFile{Path:path,Size:size})
   }
   if allowedMediaPath(path) && size>0 && isMovieVideo(path){hasVideo=true}
  }
  // Preserve the actual torrent filename even if the magnet is rejected.
  if item.title=="" && tt.Name()!=""{
   title,year:=identify(tt.Name())
   if title==""{title=tt.Name()}
   item.title=title
   item.year=year
   _,_=e.db.Exec("UPDATE torrents SET title=?,year=? WHERE hash=?",title,year,item.hash)
  }
  manifest:=buildFileManifest(rawFiles,hasVideo)
  manifest.Total=len(torrentFiles)
  // Keep the inspected filenames only until the process restarts or Delete
  // is clicked. Rejected torrents never request payload pieces.
  item.fileManifest=&manifest
  if !hasVideo{
   item.owner=nil
   e.rejectTorrentLocked(item,"Rejected: torrent contains no .mp4 or .mkv movie. Only .mp4, .mkv and .srt files are permitted.")
   return
  }
  // Record all ownership before a single payload piece can be requested.
  // An old download may still own files even when today's capacity check fails.
  if err:=e.recordOwnershipLocked(item);err!=nil{
   e.rejectTorrentLocked(item,"Could not save file ownership. No additional movie content was requested.")
   return
  }
  if err:=e.checkTorrentStorageLocked(item);err!=nil{
   e.rejectTorrentLocked(item,err.Error())
   return
  }
  item.owner=nil
  item.fresh=false
  // Never call DownloadAll. Pieces can straddle a selected and skipped file,
  // so a small number of adjacent boundary bytes may still be transferred.
  for _,file:=range tt.Files(){file.SetPriority(torrent.PiecePriorityNone)}
  for _,file:=range tt.Files(){
   if allowedMediaPath(filepath.ToSlash(file.Path())) && file.Length()>0{file.Download()}
  }
  item.validated=true
  if !item.paused{tt.AllowDataDownload()}
 }()
}

func (e *engine) rejectTorrentLocked(item *entry,reason string){
 if e.entries[item.hash]!=item || item.rejectionReason!=""{return}
 if e.db!=nil{
  if _,err:=e.db.Exec("UPDATE torrents SET rejection_reason=? WHERE hash=?",reason,item.hash);err!=nil{
   reason="Torrent validation failed (could not save rejection)."
  }
 }
 item.rejectionReason=reason
 if item.fileManifest!=nil{
  for i:=range item.fileManifest.Files{item.fileManifest.Files[i].Selected=false}
 }
 if item.torrent!=nil{
  item.torrent.DisallowDataDownload()
  item.torrent.Drop()
  item.torrent=nil
 }
 item.validated=false
}

var errTMDBRequired=errors.New("TMDB API key is required. Open Settings to configure your TMDB API key before downloading.")

func (e *engine) add(magnet string)(string,error){
 if len(magnet)>8192 || len(magnet)<20 || !strings.HasPrefix(magnet,"magnet:?"){return "",errors.New("invalid magnet URI")}
 parsed,err:=url.Parse(magnet)
 if err!=nil || parsed.Scheme!="magnet" || len(parsed.Query()["xt"])==0{return "",errors.New("invalid magnet URI")}
 validXT:=false
 for _,xt:=range parsed.Query()["xt"]{if strings.HasPrefix(xt,"urn:btih:") || strings.HasPrefix(xt,"urn:btmh:"){validXT=true}}
 if !validXT{return "",errors.New("missing BitTorrent infohash")}
 e.mu.Lock()
 defer e.mu.Unlock()
 if strings.TrimSpace(e.tmdbKey)==""{return "",errTMDBRequired}
 spec,err:=metadataSpec(magnet)
 if err!=nil{return "",errors.New("invalid or unsupported magnet")}
 // AddTorrentSpec merges trackers, sources and trusted peers even for an
 // existing torrent. A rejected or published entry has no active handle.
 if !spec.InfoHash.IsZero(){
  if item:=e.entries[spec.InfoHash.HexString()];item!=nil{return item.hash,nil}
 }
 if spec.InfoHashV2.Ok{
  if item:=e.entries[spec.InfoHashV2.Value.ToShort().HexString()];item!=nil{return item.hash,nil}
 }
 if len(e.entries)>=100{return "",errors.New("torrent limit reached (100)")}
 tt,added,err:=e.client.AddTorrentSpec(spec)
 if err!=nil{return "",errors.New("invalid or unsupported magnet")}
 hash:=tt.InfoHash().HexString()
 if _,exists:=e.entries[hash];exists{
  if added{tt.Drop()}
  return hash,nil
 }
 result,err:=e.db.Exec("INSERT INTO torrents(hash,magnet,ownership) VALUES(?,?,'-')",hash,magnet)
 if err!=nil{tt.Drop();return "",err}
 queuePosition,err:=result.LastInsertId()
 if err!=nil{
  // SQLite reports a rowid for every newly inserted torrent.
  _=e.db.QueryRow("SELECT rowid FROM torrents WHERE hash=?",hash).Scan(&queuePosition)
 }
 item:=&entry{hash:hash,magnet:magnet,torrent:tt,queuePosition:queuePosition,fresh:true}
 e.entries[hash]=item
 e.startWhenReady(item)
 return hash,nil
}
// torrentFilesLocked lists the media paths a torrent owns: from live metadata
// when the torrent is still loaded, otherwise from the manifest captured while
// inspecting it. Both are filtered through allowedMediaPath, so a hostile name
// can never point outside the downloads root.
func (e *engine) torrentFilesLocked(item *entry)[]string{
 var paths []string
 for _,path:=range e.torrentAllFilesLocked(item){
  if allowedMediaPath(path){paths=append(paths,path)}
 }
 return paths
}

// torrentAllFilesLocked lists every path a torrent declares, not just the media
// ones. A release ships sidecars too (.nfo, .jpg, .txt, extra subtitles), and
// leaving those behind is what made a deleted movie's folder survive with
// nothing in it the scanner recognised. Paths are still validated for safety.
func (e *engine) torrentAllFilesLocked(item *entry)[]string{
 if item.library!=nil{return item.library.Owned}
 var paths []string
 if item.torrent!=nil && item.torrent.Info()!=nil{
  for _,file:=range item.torrent.Files(){
   if path:=filepath.ToSlash(file.Path());safeTorrentPath(path){paths=append(paths,path)}
  }
  return paths
 }
 if item.fileManifest!=nil{
  for _,file:=range item.fileManifest.Files{
   if safeTorrentPath(file.Path){paths=append(paths,file.Path)}
  }
 }
 return paths
}

// safeTorrentPath reports whether a torrent-declared path may be touched on
// disk. Extension is deliberately not restricted here: the CALLER decides which
// extensions its operation covers. Every path still has to be a clean relative
// path that stays inside the downloads root, so a hostile torrent cannot use
// this to reach outside it.
func safeTorrentPath(path string)bool{
 if path=="" || strings.Contains(path,"\\"){return false}
 for _,part:=range strings.Split(path,"/"){
  if part=="" || part=="." || part==".."{return false}
 }
 local:=filepath.FromSlash(path)
 return filepath.IsLocal(local) && filepath.ToSlash(local)==path
}

// deleteTorrentFilesLocked removes this torrent's payload files from disk. It
// only ever unlinks paths the torrent itself declares, inside an os.Root, and
// skips anything a different queued torrent still owns. owned is passed in
// because the caller has already dropped the torrent handle by this point.
func (e *engine) deleteTorrentFilesLocked(item *entry,owned []string)error{
 if len(owned)==0{return nil}
 foreign,err:=e.claimsLocked(item)
 if err!=nil{return err}
 root,err:=os.OpenRoot(e.downloads)
 if err!=nil{return err}
 defer root.Close()
 directories:=make(map[string]bool)
 var firstErr error
 remove:=func(path string){
  if foreign.contains(path) || !safeTorrentPath(path){return}
  local:=filepath.FromSlash(path)
  if err:=root.Remove(local);err!=nil{
   // A torrent that was queued but never finished has no files on disk.
   if !errors.Is(err,os.ErrNotExist) && firstErr==nil{firstErr=err}
   return
  }
  // Remember every ancestor so emptied release folders get tidied up.
  for dir:=filepath.Dir(local);dir!="." && dir!=string(filepath.Separator);dir=filepath.Dir(dir){
   directories[dir]=true
  }
 }
 for _,path:=range owned{
  remove(path)
  // An interrupted file has not yet been renamed to its final name.
  if item.library==nil{remove(path+partSuffix)}
 }
 // Deepest first: a nested folder can only be removed once its children are gone.
 ordered:=make([]string,0,len(directories))
 for dir:=range directories{ordered=append(ordered,dir)}
 sort.Slice(ordered,func(i,j int)bool{return len(ordered[i])>len(ordered[j])})
 for _,dir:=range ordered{
  // Remove only succeeds on an empty directory, which is exactly the guard we
  // want: a folder still holding another torrent's files is left alone.
  _=root.Remove(dir)
 }
 return firstErr
}

// deletePlaybackCacheLocked drops cached transcodes of this torrent's files.
// Without it, a re-added movie would serve a stale transcode of the old bytes.
// Both container layouts are cached under separate keys, so both are removed.
func (e *engine) deletePlaybackCacheLocked(item *entry,owned []string){
 if e.cacheDir==""{return}
 for _,path:=range owned{
  key:=mkvKey(item.hash,path)
  for _,prefix:=range []string{key,key+faststartSuffix}{
   _=os.Remove(filepath.Join(e.cacheDir,prefix+".mp4"))
   _=os.Remove(filepath.Join(e.cacheDir,prefix+".json"))
   _=os.Remove(filepath.Join(e.cacheDir,prefix+".part.mp4"))
  }
 }
}

// action applies a queue verb. deleteFiles only applies to "remove": true
// (the default at the HTTP layer) removes the payload along with the entry.
func (e *engine) action(hash,action string,deleteFiles bool)error{
 e.mu.Lock();defer e.mu.Unlock()
 item:=e.entries[hash];if item==nil{return errors.New("torrent not found")}
 switch action{
 case "pause":
  if item.rejectionReason!="" || item.torrent==nil{return errors.New("rejected torrent cannot be paused")}
  if _,err:=e.db.Exec("UPDATE torrents SET paused=1 WHERE hash=?",hash);err!=nil{return err}
  item.paused=true
  item.torrent.DisallowDataDownload()
 case "resume":
  if item.rejectionReason!="" || item.torrent==nil{return errors.New("rejected torrent cannot be resumed")}
  if item.validated {
   if err:=e.checkTorrentStorageLocked(item);err!=nil{return err}
  }
  if _,err:=e.db.Exec("UPDATE torrents SET paused=0 WHERE hash=?",hash);err!=nil{return err}
  item.paused=false
  if item.validated{item.torrent.AllowDataDownload()}
 case "remove":
  if deleteFiles && item.deletionPending(e.unknownOwnerLocked()){return errOwnershipPending}
  if _,err:=e.db.Exec("DELETE FROM torrents WHERE hash=?",hash);err!=nil{return err}
  // Collect the payload paths BEFORE dropping the torrent. Drop clears the
  // torrent's handle, and torrentFilesLocked then falls back to fileManifest,
  // which is nil unless the user happened to open the Files dialog -- so
  // deleting first silently left every downloaded file on disk while removing
  // the queue row, which is exactly the bug this ordering fixes.
  //
  // Every declared path is collected, not just media: a release folder also
  // holds .nfo/.jpg/.txt sidecars, and deleting only the movie left an orphan
  // directory no UI surface could see or reclaim.
  ownedAll:=e.torrentAllFilesLocked(item)
  e.cancelPlaybackLocked(item,ownedAll)
  ownedFiles:=make([]string,0,len(ownedAll))
  for _,path:=range ownedAll{
   if allowedMediaPath(path){ownedFiles=append(ownedFiles,path)}
  }
  if item.torrent!=nil{
   item.torrent.DisallowDataDownload()
   item.torrent.Drop()
   item.torrent=nil
  }
  // Stop the torrent before touching its files, then unlink the payload when
  // asked. Rejected torrents never requested payload pieces, so they have
  // nothing to delete. Paths always come from the torrent's own metadata or
  // the inspected manifest, never from the request. All declared files are
  // removed so sidecars cannot strand an otherwise-empty release folder.
  if deleteFiles && !item.fresh && item.rejectionReason==""{
   if err:=errors.Join(e.deleteTorrentFilesLocked(item,ownedAll),e.removeLibraryFilesLocked(item,ownedAll));err!=nil{
    // The queue row is already gone; report the file error rather than
    // pretending the delete was complete.
    item.fileManifest=nil
    delete(e.entries,hash)
    return fmt.Errorf("torrent removed, but some files could not be deleted: %w",err)
   }
   e.deletePlaybackCacheLocked(item,ownedFiles)
  }
  item.fileManifest=nil
  item.fileInspectionError=""
  if item.fileInspectionCancel!=nil {
   close(item.fileInspectionCancel)
   item.fileInspectionCancel=nil
   if e.activeFileInspections>0{e.activeFileInspections--}
  }
  item.inspectingFiles=false
  delete(e.entries,hash)
 default:return errors.New("unknown action")
 }
 return nil
}
// orderedEntries uses the persisted SQLite insertion rowid, not the random
// iteration order of Go maps. Ties fall back to the stable infohash.
func orderedEntries(entries map[string]*entry)[]*entry{
 items:=make([]*entry,0,len(entries))
 for _,item:=range entries{items=append(items,item)}
 sort.Slice(items,func(i,j int)bool{
  a,b:=items[i],items[j]
  if a.queuePosition!=b.queuePosition{
   if a.queuePosition==0{return false}
   if b.queuePosition==0{return true}
   return a.queuePosition<b.queuePosition
  }
  return a.hash<b.hash
 })
 return items
}

func (e *engine) snapshot()[]map[string]any{
 e.mu.Lock();defer e.mu.Unlock()
 movies:=make([]map[string]any,0,len(e.entries))
 unknown:=e.unknownOwnerLocked()
 for _,item:=range orderedEntries(e.entries){
  name:=item.title
  if name==""{name="Fetching movie metadata..."}
  status:="metadata"
  var size,completed int64
  files:=make([]map[string]any,0)
  if item.rejectionReason!=""{
   status="rejected"
  }else if item.library!=nil{
   status="completed"
   for _,file:=range item.library.Files{
    size+=file.Size
    files=append(files,map[string]any{"path":file.Path,"size":file.Size,"completed":file.Size})
   }
   completed=size
  }else if item.torrent!=nil {
   tt:=item.torrent
   if item.title=="" && tt.Name()!=""{name=tt.Name()}
   if tt.Info()!=nil{
    size,completed,files=selectedFileStats(tt)
   }
   if item.validated && e.completedLocked(item,tt,size,completed) {
    status="completed"
   }else if item.paused{
    status="paused"
   }else if item.validated{
    status="downloading"
   }
  }
  progress:=0.0
  if size>0{progress=100*float64(completed)/float64(size)}
  if progress>100{progress=100}
  movies=append(movies,map[string]any{
   "hash":item.hash,"title":name,"year":item.year,"genre":item.genre,"poster":item.poster,
   "backdrop":item.backdrop,"rating":item.rating,"size":size,"completed":completed,
   "converted":item.library!=nil,
   "progress":progress,"status":status,"files":files,"error":item.rejectionReason,
  })
  if item.deletionPending(unknown){movies[len(movies)-1]["ownershipPending"]=true}
  if item.hasOverview{movies[len(movies)-1]["hasOverview"]=true}
 }
 return movies
}
var yearPattern=regexp.MustCompile(`\b(?:19|20)[0-9]{2}\b`)
var qualityPattern=regexp.MustCompile("(?i)\\b(2160p|1080p|720p|480p|bluray|brrip|web-dl|webrip|x264|x265|h264|h265|hevc|remux|hdr|dvdrip)\\b")
func identify(raw string)(string,string){
 title:=filepath.Base(raw)
 switch strings.ToLower(filepath.Ext(title)){
 case ".mp4",".mkv",".avi",".mov",".webm",".m4v",".torrent":title=strings.TrimSuffix(title,filepath.Ext(title))
 }
 title=strings.NewReplacer("."," ","_"," ","-"," ").Replace(title)
 year:=""
 for _,loc:=range yearPattern.FindAllStringIndex(title,-1){
  prefix:=strings.TrimSpace(strings.TrimRight(title[:loc[0]]," ([{"))
  if prefix==""{continue}
  year=title[loc[0]:loc[1]];title=prefix
  break
 }
 title=qualityPattern.ReplaceAllString(title,"")
 title=strings.Join(strings.Fields(title)," ")
 return title,year
}
func (e *engine) run(ctx context.Context){
 go e.runMetadata(ctx)
 ticker:=time.NewTicker(10*time.Second);defer ticker.Stop()
 for{
  e.finalizeLibrary()
  select{case <-ctx.Done():return;case <-ticker.C:}
 }
}

func (e *engine) runMetadata(ctx context.Context){
 ticker:=time.NewTicker(10*time.Second);defer ticker.Stop()
 for{
  e.refreshMetadata(ctx)
  select{case <-ctx.Done():return;case <-ticker.C:}
 }
}

func (e *engine) refreshMetadata(ctx context.Context){
 type candidate struct{hash,title,year string;original *entry}
 pending:=make([]candidate,0)
 e.mu.Lock()
 key:=e.tmdbKey
 for _,item:=range e.entries{
  if item.lookedUp || item.rejectionReason!="" || time.Now().Before(item.retryAt){continue}
  title,year:=item.title,item.year
  if item.library==nil{
   if item.torrent==nil || item.torrent.Info()==nil{continue}
   if title=="" || item.poster==""{title,year=identify(item.torrent.Name())}
  }
  if title==""{continue}
  item.title=title;item.year=year
  _,_=e.db.Exec("UPDATE torrents SET title=?,year=? WHERE hash=?",title,year,item.hash)
  if key==""{
   item.lookedUp=true
  }else{
   item.attempts++
   item.retryAt=time.Now().Add(time.Minute)
   if item.attempts>=5{item.lookedUp=true}
   pending=append(pending,candidate{item.hash,title,year,item})
  }
 }
 e.mu.Unlock()
 if len(pending)==0{return}
 // TMDB lookups are network bound, not CPU bound, so issuing them one at a
 // time made a queue of new magnets pay a full round trip each. Measured with a
 // 2 ms stub: 12.1 ms serial versus 2.9 ms for the same five lookups in
 // parallel. The cap keeps a large backlog from opening dozens of sockets at
 // once, and the engine mutex is only held while writing each result back.
 const maxParallelLookups=4
 workers:=min(maxParallelLookups,len(pending))
 var wg sync.WaitGroup
 next:=make(chan candidate)
 for i:=0;i<workers;i++{
  wg.Add(1)
  go func(){
   defer wg.Done()
   for item:=range next{
    if ctx.Err()!=nil{return}
    info:=searchMovie(ctx,"https://api.themoviedb.org/3/search/movie",item.title,item.year,key)
    if info.Title==""{continue}
    e.mu.Lock()
    if current:=e.entries[item.hash];current==item.original && current.rejectionReason=="" && e.tmdbKey==key{
     if _,err:=e.db.Exec("UPDATE torrents SET title=?,year=?,genre=?,poster=?,backdrop=?,rating=?,overview=?,looked_up=1 WHERE hash=?",info.Title,info.Year,info.Genre,info.Poster,info.Backdrop,info.Rating,info.Overview,item.hash);err==nil{
      current.title=info.Title;current.year=info.Year;current.genre=info.Genre;current.poster=info.Poster;current.backdrop=info.Backdrop
      current.rating=info.Rating;current.hasOverview=info.Overview!="";current.lookedUp=true
     }
    }
    e.mu.Unlock()
   }
  }()
 }
 for _,item:=range pending{
  select{
  case next<-item:
  case <-ctx.Done():
   close(next)
   wg.Wait()
   return
  }
 }
 close(next)
 wg.Wait()
}
// Keep descriptions out of the recurring event stream. Only the featured
// movie needs one, and the metadata lookup already returns it.
func ensureOverviewSchema(db *sql.DB)error{
 var count int
 if err:=db.QueryRow("SELECT count(*) FROM pragma_table_info('torrents') WHERE name='overview'").Scan(&count);err!=nil{return err}
 if count!=0{return nil}
 tx,err:=db.Begin()
 if err!=nil{return err}
 defer tx.Rollback()
 if _,err=tx.Exec("ALTER TABLE torrents ADD COLUMN overview TEXT NOT NULL DEFAULT ''");err!=nil{return err}
 if _,err=tx.Exec("UPDATE torrents SET looked_up=0 WHERE looked_up=1 AND rejection_reason=''");err!=nil{return err}
 return tx.Commit()
}

func (a *application) movieOverview(w http.ResponseWriter,r *http.Request){
 var overview string
 if err:=a.db.QueryRowContext(r.Context(),"SELECT overview FROM torrents WHERE hash=?",r.PathValue("hash")).Scan(&overview);err!=nil{
  fail(w,http.StatusNotFound,"Movie unavailable.")
  return
 }
 w.Header().Set("Cache-Control","private, no-store")
 respond(w,http.StatusOK,map[string]string{"overview":overview})
}

type movieMetadata struct{
 Title string `json:"title"`
 ReleaseDate string `json:"release_date"`
 Poster string `json:"poster_path"`
 Backdrop string `json:"backdrop_path"`
 Rating float64 `json:"vote_average"`
 GenreIDs []int `json:"genre_ids"`
 Overview string `json:"overview"`
 Year,Genre string `json:"-"`
}

func readMovieMetadata(data io.Reader,fallbackYear string)(movieMetadata,error){
 var result struct{Results []movieMetadata `json:"results"`}
 if err:=json.NewDecoder(io.LimitReader(data,1<<20)).Decode(&result);err!=nil{return movieMetadata{},err}
 if len(result.Results)==0{return movieMetadata{},nil}
 first:=result.Results[0]
 first.Year=fallbackYear
 if len(first.ReleaseDate)>=4{first.Year=first.ReleaseDate[:4]}
 if first.Rating<0 || first.Rating>10{first.Rating=0}
 first.Genre=firstMovieGenre(first.GenreIDs)
 first.Overview=strings.TrimSpace(first.Overview)
 return first,nil
}

func searchMovie(ctx context.Context,endpoint,title,year,key string)movieMetadata{
 q:=url.Values{"query":{title},"include_adult":{"false"}}
 if year!=""{q.Set("year",year)}
 reqCtx,cancel:=context.WithTimeout(ctx,8*time.Second);defer cancel()
 request,err:=http.NewRequestWithContext(reqCtx,"GET",endpoint+"?"+q.Encode(),nil)
 if err!=nil{return movieMetadata{}}
 if key!=""{applyTMDBAuthentication(request,key)}
 client:=&http.Client{CheckRedirect:func(_ *http.Request,_ []*http.Request)error{return http.ErrUseLastResponse}}
 response,err:=client.Do(request)
 if err!=nil{return movieMetadata{}}
 defer response.Body.Close()
 if response.StatusCode!=http.StatusOK{return movieMetadata{}}
 info,_:=readMovieMetadata(response.Body,year)
 return info
}
func (a *application) addMagnet(w http.ResponseWriter,r *http.Request){
 var req map[string]string
 if !readJSON(w,r,&req){return}
 hash,err:=a.engine.add(req["magnet"])
 if errors.Is(err,errTMDBRequired){fail(w,http.StatusPreconditionRequired,err.Error());return}
 if err!=nil{fail(w,http.StatusBadRequest,err.Error());return}
 respond(w,201,map[string]string{"hash":hash})
}
func (a *application) torrentAction(w http.ResponseWriter,r *http.Request){
 hash:=r.PathValue("hash");action:=r.PathValue("action")
 if !mediaHashPattern.MatchString(hash){fail(w,400,"invalid torrent hash");return}
 // File deletion is the default. The queue offers keepFiles when ownership
 // is unresolved, and the engine rechecks before any destructive removal.
 var req struct{
  KeepFiles bool `json:"keepFiles"`
  DeleteFiles bool `json:"deleteFiles"`
 }
 if r.ContentLength!=0{
  if !readJSON(w,r,&req){return}
 }
 err:=a.engine.action(hash,action,action=="remove" && !req.KeepFiles)
 if errors.Is(err,errOwnershipPending){fail(w,http.StatusConflict,err.Error());return}
 if err!=nil{fail(w,400,err.Error());return}
 respond(w,200,map[string]bool{"ok":true})
}
func (a *application) downloadFile(w http.ResponseWriter,r *http.Request){
 hash:=r.PathValue("hash");wanted:=r.URL.Query().Get("path")
 if !mediaHashPattern.MatchString(hash) || wanted==""{fail(w,400,"invalid file request");return}
 dir,name,valid:=a.verifiedMediaLocation(hash,wanted)
 if !valid || !filepath.IsLocal(filepath.FromSlash(wanted)){fail(w,404,"file not found");return}
 root,err:=os.OpenRoot(dir)
 if err!=nil{fail(w,500,"storage unavailable");return}
 defer root.Close()
 f,err:=root.Open(filepath.FromSlash(name))
 if err!=nil{fail(w,404,"file not found");return}
 defer f.Close()
 info,err:=f.Stat()
 if err!=nil || !info.Mode().IsRegular(){fail(w,404,"file not found");return}
 w.Header().Set("Content-Disposition","attachment")
 w.Header().Set("Cache-Control","private, no-store")
 w.Header().Set("Content-Type","application/octet-stream")
 http.ServeContent(w,r,filepath.Base(wanted),info.ModTime(),f)
}
