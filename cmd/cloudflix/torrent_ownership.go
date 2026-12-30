package main

import (
 "crypto/sha256"
 "database/sql"
 "encoding/hex"
 "encoding/json"
 "errors"
 "path/filepath"
 "strings"
)

const legacyMetadataTimeout="Could not fetch torrent metadata. No movie was downloaded."
var errOwnershipPending=errors.New("Waiting for torrent file details. Try again later or remove the queue entry and keep the files.")

// The Files dialog is deliberately transient. Persist only fingerprints for
// matching existing files, never a list of filenames or paths to delete.
type storedOwnership struct{
 Paths []string
 Playback []string
}

func ensureOwnershipSchema(db *sql.DB)error{
 var count int
 if err:=db.QueryRow("SELECT count(*) FROM pragma_table_info('torrents') WHERE name='ownership'").Scan(&count);err!=nil{return err}
 if count!=0{return nil}
 _,err:=db.Exec("ALTER TABLE torrents ADD COLUMN ownership TEXT NOT NULL DEFAULT ''")
 return err
}

func pathFingerprint(path string)string{
 sum:=sha256.Sum256([]byte(path))
 return hex.EncodeToString(sum[:])
}

func (item *entry) restoreOwnership(raw string){
 // A new magnet with no payload yet is safe to cancel. An older catalog has
 // no such guarantee, except for torrents that never contained a movie.
 if raw=="-" || raw=="" && strings.HasPrefix(item.rejectionReason,"Rejected:"){
  item.fresh=true
  return
 }
 item.owner=&storedOwnership{}
 if raw==""{return}
 var saved storedOwnership
 if json.Unmarshal([]byte(raw),&saved)!=nil{return}
 for _,set:=range [][]string{saved.Paths,saved.Playback}{
  for _,key:=range set{
   if len(key)!=sha256.Size*2{return}
   if _,err:=hex.DecodeString(key);err!=nil{return}
  }
 }
 item.owner=&saved
}

func (e *engine) recordOwnershipLocked(item *entry)error{
 // An infohash fixes the torrent's file list. Restoring the same torrent
 // doesn't require rewriting the catalog.
 if item.owner!=nil && len(item.owner.Paths)>0{return nil}
 if err:=ensureOwnershipSchema(e.db);err!=nil{return err}
 saved:=&storedOwnership{}
 for _,path:=range e.torrentAllFilesLocked(item){
  saved.Paths=append(saved.Paths,pathFingerprint(path))
  if strings.EqualFold(filepath.Ext(path),".mkv"){saved.Playback=append(saved.Playback,mkvKey(item.hash,path))}
 }
 if len(saved.Paths)==0{return errOwnershipPending}
 raw,err:=json.Marshal(saved)
 if err!=nil{return err}
 result,err:=e.db.Exec("UPDATE torrents SET ownership=? WHERE hash=?",string(raw),item.hash)
 if err!=nil{return err}
 if n,err:=result.RowsAffected();err!=nil || n!=1{return errOwnershipPending}
 item.owner=saved
 return nil
}

func (item *entry) unresolved()bool{
 return item.owner!=nil || item.torrent!=nil && item.torrent.Info()==nil
}

func (e *engine) unknownOwnerLocked()bool{
 for _,item:=range e.entries{
  if item!=nil && item.unresolved() && (item.owner==nil || len(item.owner.Paths)==0){return true}
 }
 return false
}

func (item *entry) deletionPending(unknown bool)bool{
 if item.fresh || item.rejectionReason!="" && item.owner==nil{return false}
 return item.unresolved() || unknown
}

type fileClaims struct{
 paths map[string]bool
 fingerprints map[string]bool
}

// A partial file belongs to the same owner as its completed counterpart.
func (c fileClaims) contains(path string)bool{
 base:=strings.TrimSuffix(path,partSuffix)
 if c.paths[path] || c.paths[base]{return true}
 if len(c.fingerprints)==0{return false}
 return c.fingerprints[pathFingerprint(path)] || base!=path && c.fingerprints[pathFingerprint(base)]
}

// Use the same ownership rules for cleanup, explicit deletion and removal of
// converted originals. A partial manifest from the Files dialog is insufficient
// to reconstruct an offline torrent's full set of paths.
func (e *engine) claimsLocked(skip *entry)(fileClaims,error){
 claims:=fileClaims{make(map[string]bool),make(map[string]bool)}
 for _,item:=range e.entries{
  if item==nil || item==skip{continue}
  if item.unresolved(){
   if item.owner==nil || len(item.owner.Paths)==0{return fileClaims{},errOwnershipPending}
   for _,key:=range item.owner.Paths{claims.fingerprints[key]=true}
   continue
  }
  for _,path:=range e.torrentAllFilesLocked(item){claims.paths[path]=true}
 }
 return claims,nil
}
