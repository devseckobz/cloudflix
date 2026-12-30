package main

import (
 "context"
 "path/filepath"
 "sort"
 "strings"

 "github.com/anacrolix/torrent"
)

// Retain the old selection, benchmark and prewarm fixtures only in test builds.
func selectedMediaFiles(paths []string)(selected []string,hasVideo bool){
 for _,path:=range paths{
  if !allowedMediaPath(path){continue}
  selected=append(selected,path)
  if isMovieVideo(path){hasVideo=true}
 }
 return
}

func selectedFilesVerified(tt *torrent.Torrent)bool{
 if tt==nil || tt.Info()==nil{return false}
 foundVideo:=false
 for _,file:=range tt.Files(){
  if !allowedMediaPath(filepath.ToSlash(file.Path())) || file.Length()<=0{continue}
  if !verifiedFile(file){return false}
  if isMovieVideo(file.Path()){foundVideo=true}
 }
 return foundVideo
}

// completedMKVFilesLocked lists the verified .mkv files of every finished
// torrent, keyed by hash. Only files that are fully downloaded and verified
// qualify: a partial file cannot be transcoded.
func (e *engine) completedMKVFilesLocked()map[string][]string{
 finished:=make(map[string][]string)
 for hash,item:=range e.entries{
  if item==nil || item.rejectionReason!="" || !item.validated || item.torrent==nil{continue}
  tt:=item.torrent
  if tt.Info()==nil{continue}
  if e.libraryDir!=""{
   if item.paused{continue}
   complete:=tt.Complete().Bool()
   for _,file:=range tt.Files(){
    path:=filepath.ToSlash(file.Path())
    if item.prewarmed[path] || !allowedMediaPath(path) || !strings.EqualFold(filepath.Ext(path),".mkv"){continue}
    if !complete && !item.verifiedFiles[path] && file.BytesCompleted()<file.Length(){continue}
    if e.fileVerifiedLocked(item,tt,path){finished[hash]=append(finished[hash],path)}
   }
   continue
  }
  size,completed,_:=selectedFileStats(tt)
  if size<=0 || !e.completedLocked(item,tt,size,completed){continue}
  for _,path:=range e.torrentFilesLocked(item){
   if strings.EqualFold(filepath.Ext(path),".mkv"){finished[hash]=append(finished[hash],path)}
  }
 }
 return finished
}

// Start converting verified MKVs without waiting for a Watch request.
func (e *engine) prewarmCompleted(ctx context.Context){
 if e.prewarm==nil{return}
 files:=e.finishedMKVs()
 if len(files)==0{return}
 for _,target:=range files{
  select{case <-ctx.Done():return;default:}
  e.prewarm(target.hash,target.path)
 }
}

// finishedMKV is one completed .mkv awaiting preparation.
type finishedMKV struct{hash,path string}

// finishedMKVs returns the completed MKV files not yet handed to the transcoder.
func (e *engine) finishedMKVs()[]finishedMKV{
 e.mu.Lock()
 defer e.mu.Unlock()
 if e.libraryDir!="" && e.playback!=nil{
  e.playback.mu.Lock()
  busy:=false
  for _,job:=range e.playback.jobs{
   if job.state=="queued" || job.state=="processing"{busy=true;break}
  }
  e.playback.mu.Unlock()
  if busy{return nil}
 }
 pending:=make([]finishedMKV,0)
 for hash,paths:=range e.completedMKVFilesLocked(){
  item:=e.entries[hash]
  if item==nil{continue}
  for _,path:=range paths{
   if item.prewarmed[path]{continue}
   pending=append(pending,finishedMKV{hash:hash,path:path})
  }
 }
 sort.Slice(pending,func(i,j int)bool{
  if pending[i].hash!=pending[j].hash{return pending[i].hash<pending[j].hash}
  return pending[i].path<pending[j].path
 })
 if e.libraryDir!="" && len(pending)>1{pending=pending[:1]}
 for _,target:=range pending{
  item:=e.entries[target.hash]
  if item.prewarmed==nil{item.prewarmed=make(map[string]bool,2)}
  item.prewarmed[target.path]=true
 }
 return pending
}
