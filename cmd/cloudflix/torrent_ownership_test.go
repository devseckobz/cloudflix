package main

import (
 "errors"
 "net/http"
 "net/http/httptest"
 "os"
 "path/filepath"
 "strings"
 "testing"

 "github.com/anacrolix/torrent"
 "github.com/anacrolix/torrent/bencode"
 "github.com/anacrolix/torrent/metainfo"
)

func TestNumericTitlesAndExtensionlessYears(t *testing.T){
 for _,tc:=range [][3]string{
  {"1917.2019.1080p.mkv","1917","2019"},
  {"2001.A.Space.Odyssey.1968.mkv","2001 A Space Odyssey","1968"},
  {"The.Matrix.1999","The Matrix","1999"},
  {"Film (2022).MP4","Film","2022"},
  {"1917.mkv","1917",""},
  {"Movie2024.1080p.mkv","Movie2024",""},
 }{
  title,year:=identify(tc[0])
  if title!=tc[1] || year!=tc[2]{t.Errorf("%q -> %q %q",tc[0],title,year)}
 }
}

func TestLegacyTimeoutRestoresAndRetries(t *testing.T){
 db:=testPINDB(t)
 downloads:=filepath.Join(t.TempDir(),"downloads")
 if err:=os.Mkdir(downloads,0700);err!=nil{t.Fatal(err)}
 if _,err:=db.Exec("CREATE TABLE torrents(hash TEXT PRIMARY KEY, magnet TEXT, paused INTEGER DEFAULT 1, title TEXT DEFAULT '', year TEXT DEFAULT '', poster TEXT DEFAULT '', backdrop TEXT DEFAULT '', looked_up INTEGER DEFAULT 0, rejection_reason TEXT DEFAULT '')");err!=nil{t.Fatal(err)}
 raw,err:=bencode.Marshal(metainfo.Info{Name:"Offline.mp4",Length:32,PieceLength:16384,Pieces:make([]byte,20)})
 if err!=nil{t.Fatal(err)}
 hash:=metainfo.HashBytes(raw).HexString()
 if _,err:=db.Exec("INSERT INTO torrents(hash,magnet,rejection_reason) VALUES(?,?,?)",hash,"magnet:?xt=urn:btih:"+hash,legacyMetadataTimeout);err!=nil{t.Fatal(err)}
 file:=filepath.Join(downloads,"Offline.mp4.part")
 if err:=os.WriteFile(file,[]byte("partial"),0600);err!=nil{t.Fatal(err)}
 for attempt:=0;attempt<2;attempt++{
  func(){
   e,err:=newEngine(downloads,db,"")
   if err!=nil{t.Fatal(err)}
   defer e.close()
   item:=e.entries[hash]
   if item==nil || item.torrent==nil || item.rejectionReason!="" || !item.paused{t.Fatal("timed-out magnet was not restored as retryable")}
   if _,err:=e.removeLeftovers();!errors.Is(err,errOwnershipPending) || !exists(file){t.Fatalf("unresolved cleanup: %v",err)}
   if err:=e.action(hash,"remove",true);!errors.Is(err,errOwnershipPending){t.Fatalf("unresolved removal: %v",err)}
   if attempt==0{return}
   // Supply the exact peer metadata without waiting for an external swarm.
   _,_,err=e.client.AddTorrentSpec(&torrent.TorrentSpec{AddTorrentOpts:torrent.AddTorrentOpts{InfoHash:metainfo.HashBytes(raw),InfoBytes:raw,DisallowDataDownload:true,DisallowDataUpload:true}})
   if err!=nil{t.Fatal(err)}
   awaitStorageDecision(t,e,[]*entry{item})
   var owner,reason string
   if err:=db.QueryRow("SELECT ownership,rejection_reason FROM torrents WHERE hash=?",hash).Scan(&owner,&reason);err!=nil{t.Fatal(err)}
   if !item.validated || item.owner!=nil || reason!="" || !strings.Contains(owner,pathFingerprint("Offline.mp4")) || strings.Contains(owner,"Offline.mp4"){
    t.Fatalf("recovery failed: %q %q",owner,reason)
   }
  }()
 }
}

func TestOfflineOwnerProtectsSharedFilesAndConvertedOutput(t *testing.T){
 hash:=strings.Repeat("a",40)
 e,item,dir:=deleteTestEngine(t,hash,[]string{"shared.mkv","own.mp4","poster.jpg"})
 other:=strings.Repeat("b",40)
 original:=&entry{hash:other,fileManifest:&torrentFileManifest{Files:[]manifestFile{{Path:"shared.mkv"},{Path:"poster.jpg"}}}}
 if _,err:=e.db.Exec("INSERT INTO torrents(hash) VALUES(?)",other);err!=nil{t.Fatal(err)}
 if err:=e.recordOwnershipLocked(original);err!=nil{t.Fatal(err)}
 var saved string
 if err:=e.db.QueryRow("SELECT ownership FROM torrents WHERE hash=?",other).Scan(&saved);err!=nil{t.Fatal(err)}
 if strings.Contains(saved,"poster.jpg") || strings.Contains(saved,"shared.mkv"){t.Fatal("ownership leaked filenames")}
 e.libraryDir=t.TempDir()
 output:=filepath.Join(e.libraryDir,mkvKey(other,"shared.mkv")+".mp4")
 partial:=filepath.Join(dir,"shared.mkv.part")
 orphan:=filepath.Join(dir,"orphan.mp4")
 for _,path:=range []string{output,partial,orphan}{
  if err:=os.WriteFile(path,[]byte("fixture"),0600);err!=nil{t.Fatal(err)}
 }
 for attempt:=0;attempt<2;attempt++{
  restored:=&entry{hash:other}
  restored.restoreOwnership(saved)
  e.entries[other]=restored
  if _,err:=e.removeLeftovers();err!=nil{t.Fatal(err)}
  if !exists(output) || !exists(partial) || exists(orphan){t.Fatal("offline cleanup did not respect ownership")}
 }
 if err:=e.action(item.hash,"remove",true);err!=nil{t.Fatal(err)}
 if exists(filepath.Join(dir,"own.mp4")){t.Fatal("unshared file survived removal")}
 for _,path:=range []string{partial,output,filepath.Join(dir,"shared.mkv"),filepath.Join(dir,"poster.jpg")}{
  if !exists(path){t.Fatalf("shared file removed: %s",path)}
 }
 if err:=e.action(other,"remove",false);err!=nil{t.Fatal(err)}
 if !exists(partial) || !exists(output){t.Fatal("queue-only removal deleted a file")}
}

func TestUnknownOwnerBlocksFileDeletionBeforeRemovingQueueRow(t *testing.T){
 hash:=strings.Repeat("c",40)
 e,_,dir:=deleteTestEngine(t,hash,[]string{"movie.mp4"})
 other:=strings.Repeat("d",40)
 pending:=&entry{hash:other}
 pending.restoreOwnership("bad record")
 e.entries[other]=pending
 for _,row:=range e.snapshot(){
  if row["ownershipPending"]!=true{t.Fatal("queue must offer keep-files removal")}
 }
 r:=httptest.NewRequest(http.MethodPost,"/api/torrents/"+hash+"/remove",nil)
 r.SetPathValue("hash",hash)
 r.SetPathValue("action","remove")
 w:=httptest.NewRecorder()
 (&application{engine:e}).torrentAction(w,r)
 if w.Code!=http.StatusConflict{t.Fatalf("expected 409, got %d",w.Code)}
 var count int
 if err:=e.db.QueryRow("SELECT COUNT(*) FROM torrents WHERE hash=?",hash).Scan(&count);err!=nil || count!=1{t.Fatal("row removed during conflict")}
 if err:=e.action(hash,"remove",false);err!=nil{t.Fatal(err)}
 if !exists(filepath.Join(dir,"movie.mp4")){t.Fatal("queue-only removal deleted the movie")}
}
