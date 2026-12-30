package main

import (
 "bufio"
 "context"
 "crypto/sha256"
 "database/sql"
 "encoding/json"
 "fmt"
 "log"
 "math"
 "os"
 "path/filepath"
 "slices"
 "strconv"
 "strings"
)

type libraryFile struct{
 Path string
 Size int64
 Stored string
}

type libraryMovie struct{
 Files []libraryFile
 Owned []string
 Originals []libraryOriginal
}

type libraryOriginal struct{
 Path string
 Size int64
 Modified int64
}

func (original libraryOriginal) matches(info os.FileInfo)bool{
 return info.Mode().IsRegular() && info.Size()==original.Size && info.ModTime().UnixNano()==original.Modified
}

type preparedLibraryFile struct{
 Source libraryOriginal
 Tracks []mkvTrack
}

func readPreparedLibrary(dir,key string)(preparedLibraryFile,bool){
 var prepared preparedLibraryFile
 raw,err:=os.ReadFile(filepath.Join(dir,key+".json"))
 if err!=nil || len(raw)>16<<10 || json.Unmarshal(raw,&prepared)!=nil ||
  prepared.Source.Path=="" || prepared.Source.Size<=0 || prepared.Tracks==nil || len(prepared.Tracks)>maxMKVTracks{
  return prepared,false
 }
 return prepared,true
}

func (prepared preparedLibraryFile) hasOutputs(dir,key string)bool{
 valid:=func(name string)bool{
  info,err:=os.Stat(filepath.Join(dir,name))
  return err==nil && info.Mode().IsRegular() && info.Size()>0
 }
 if !valid(key+".mp4"){return false}
 for _,track:=range prepared.Tracks{
  if !valid(key+"."+strconv.Itoa(track.Index)+".vtt"){return false}
 }
 return true
}

func ensureLibrarySchema(db *sql.DB)error{
 var count int
 if err:=db.QueryRow("SELECT count(*) FROM pragma_table_info('torrents') WHERE name='library'").Scan(&count);err!=nil{return err}
 if count!=0{return nil}
 _,err:=db.Exec("ALTER TABLE torrents ADD COLUMN library TEXT NOT NULL DEFAULT ''")
 return err
}

func (m *libraryMovie) file(path string)(libraryFile,bool){
 if m!=nil{
  for _,file:=range m.Files{if file.Path==path{return file,true}}
 }
 return libraryFile{},false
}

func (e *engine) saveLibraryLocked(hash string,movie *libraryMovie)error{
 raw,err:=json.Marshal(movie)
 if err!=nil{return err}
 result,err:=e.db.Exec("UPDATE torrents SET library=? WHERE hash=?",string(raw),hash)
 if err!=nil{return err}
 rows,err:=result.RowsAffected()
 if err!=nil{return err}
 if rows!=1{return fmt.Errorf("library row missing for %s",hash)}
 return nil
}

func syncLibraryFile(path string)error{
 file,err:=os.Open(path)
 if err!=nil{return err}
 defer file.Close()
 return file.Sync()
}

func verifyLibraryAudioTrackCount(ctx context.Context,ffprobe,path string,count int)bool{
 file,err:=os.Open(path)
 if err!=nil{return false}
 defer file.Close()
 parsed,err:=probeVideo(ctx,ffprobe,file)
 return err==nil && len(parsed.audioStreams())==count
}

func verifyLibraryMP4(ctx context.Context,ffprobe,path,sourceDuration string,source *os.File,copyVideo bool,mappedStreams ...int)bool{
 original,err:=strconv.ParseFloat(sourceDuration,64)
 if err!=nil || original<=0 || math.IsInf(original,0) || math.IsNaN(original){return false}
 file,err:=os.Open(path)
 if err!=nil{return false}
 defer file.Close()
 if fragmented,known:=mp4Layout(file);!known || fragmented{return false}
 if len(mappedStreams)>0{
  raw,err:=commandFromMKV(ctx,ffprobe,file,"-v","error","-show_entries","format=duration","-of","csv=p=0","-i","/proc/self/fd/3")
  actual,parseErr:=strconv.ParseFloat(strings.TrimSpace(string(raw)),64)
  if err!=nil || parseErr!=nil{return false}
  if !sameLibraryDuration(original,actual){
   // The container may measure through the end of an alternate audio or
   // subtitle track. Verify against timestamps of the streams we actually mux.
   original,err=mappedMKVDuration(ctx,ffprobe,source,mappedStreams)
   if err!=nil || !sameLibraryDuration(original,actual){return false}
  }
 }
 if copyVideo && verifyCopiedLibraryVideo(ctx,ffprobe,source,file,original){return true}
 return verifyLibraryFrames(ctx,ffprobe,file,original,true)
}

func sameLibraryDuration(expected,actual float64)bool{
 return math.Abs(expected-actual)<=max(0.2,min(2,expected*0.05))
}

func mappedMKVDuration(ctx context.Context,ffprobe string,source *os.File,streams []int)(float64,error){
 cmd,err:=mkvCommand(ctx,ffprobe,source,"-v","error","-show_packets","-show_format",
  "-show_entries","packet=stream_index,pts_time,duration_time:format=start_time","-of","compact","-i","/proc/self/fd/3")
 if err!=nil{return 0,err}
 var diagnostic boundedCommandOutput
 cmd.Stderr=&diagnostic
 pipe,err:=cmd.StdoutPipe()
 if err!=nil{return 0,err}
 if err:=cmd.Start();err!=nil{pipe.Close();return 0,err}
 scanner:=bufio.NewScanner(pipe)
 selected:=make(map[int]bool,len(streams))
 for _,index:=range streams{selected[index]=false}
 start,end:=math.NaN(),math.Inf(-1)
 for scanner.Scan(){
  kind,fields,_:=strings.Cut(scanner.Text(),"|")
  if kind=="format"{
   field,_,_:=strings.Cut(fields,"|")
   raw,ok:=strings.CutPrefix(field,"start_time=")
   if value,err:=strconv.ParseFloat(raw,64);ok && err==nil{start=value}
   continue
  }
  if kind!="packet"{continue}
  index:=-1
  pts,duration:=math.NaN(),0.0
  for field:=range strings.SplitSeq(fields,"|"){
   name,raw,_:=strings.Cut(field,"=")
   switch name{
   case "stream_index":
    if value,err:=strconv.Atoi(raw);err==nil{index=value}
   case "pts_time":
    if value,err:=strconv.ParseFloat(raw,64);err==nil{pts=value}
   case "duration_time":
    if value,err:=strconv.ParseFloat(raw,64);err==nil && value>0{duration=value}
   }
  }
  if _,ok:=selected[index];ok && !math.IsNaN(pts){
   selected[index]=true
   end=max(end,pts+duration)
  }
 }
 scanErr:=scanner.Err()
 if scanErr!=nil{pipe.Close()}
 if err:=cmd.Wait();err!=nil{return 0,err}
 if scanErr!=nil{return 0,scanErr}
 for _,found:=range selected{
  if !found{return 0,fmt.Errorf("cannot measure selected MKV streams")}
 }
 if duration:=end-start;diagnostic.data.Len()==0 && duration>0 && !math.IsInf(duration,0){return duration,nil}
 return 0,fmt.Errorf("cannot measure selected MKV duration")
}

// A remux must preserve every coded video packet and its decoder configuration.
// Decode sample windows to check playback through the new container, and still
// decode all audio because it may have been re-encoded.
func verifyCopiedLibraryVideo(ctx context.Context,ffprobe string,source,output *os.File,duration float64)bool{
 before,ok:=libraryVideoDigest(ctx,ffprobe,source)
 if !ok{return false}
 after,ok:=libraryVideoDigest(ctx,ffprobe,output)
 if !ok || before!=after{return false}
 intervals:="%+3"
 if duration>9{
  intervals=fmt.Sprintf("%%+3,%.3f%%+3,%.3f%%+3",duration/2,max(0,duration-3))
 }
 return verifyLibraryFrames(ctx,ffprobe,output,duration,true,"-read_intervals",intervals) &&
  verifyLibraryFrames(ctx,ffprobe,output,duration,false,"-select_streams","a")
}

func libraryVideoDigest(ctx context.Context,ffprobe string,file *os.File)(string,bool){
 cmd,err:=mkvCommand(ctx,ffprobe,file,"-v","error","-select_streams","v:0","-show_packets","-show_streams",
  "-show_data_hash","sha256","-show_entries","packet=data_hash:stream=extradata_hash",
  "-of","compact","-i","/proc/self/fd/3")
 if err!=nil{return "",false}
 var diagnostic boundedCommandOutput
 cmd.Stderr=&diagnostic
 pipe,err:=cmd.StdoutPipe()
 if err!=nil{return "",false}
 if err:=cmd.Start();err!=nil{pipe.Close();return "",false}
 digest:=sha256.New()
 scanner:=bufio.NewScanner(pipe)
 packets,configs:=0,0
 valid:=true
 for scanner.Scan(){
  field,rest,_:=strings.Cut(scanner.Text(),"|")
  if field!="packet" && field!="stream"{continue}
  prefix:="data_hash=SHA256:"
  if field=="stream"{prefix="extradata_hash=SHA256:"}
  found:=false
  for value:=range strings.SplitSeq(rest,"|"){
   if strings.HasPrefix(value,prefix) && len(value)==len(prefix)+2*sha256.Size{
    _,_=digest.Write([]byte(value))
    found=true
    break
   }
  }
  if !found{valid=false;continue}
  if field=="packet"{packets++}else{configs++}
 }
 scanErr:=scanner.Err()
 if scanErr!=nil{pipe.Close()}
 err=cmd.Wait()
 return string(digest.Sum(nil)),err==nil && scanErr==nil && diagnostic.data.Len()==0 && valid && packets>0 && configs==1
}

func verifyLibraryFrames(ctx context.Context,ffprobe string,file *os.File,original float64,requireVideo bool,options ...string)bool{
 args:=[]string{"-v","error","-err_detect","explode","-threads",strconv.Itoa(transcodeThreads()),"-count_frames"}
 args=append(args,options...)
 args=append(args,"-show_entries","stream=codec_type,codec_name,nb_read_frames:format=duration","-of","json","-i","/proc/self/fd/3")
 cmd,err:=mkvCommand(ctx,ffprobe,file,args...)
 if err!=nil{return false}
 var output,diagnostic boundedCommandOutput
 cmd.Stdout,cmd.Stderr=&output,&diagnostic
 if err:=cmd.Run();err!=nil || diagnostic.data.Len()!=0{return false}
 var report struct{
  Streams []struct{
   Type string `json:"codec_type"`
   Codec string `json:"codec_name"`
   Frames string `json:"nb_read_frames"`
  } `json:"streams"`
  Format struct{Duration string `json:"duration"`} `json:"format"`
 }
 if json.Unmarshal(output.data.Bytes(),&report)!=nil{return false}
 duration,err:=strconv.ParseFloat(report.Format.Duration,64)
 if err!=nil || !sameLibraryDuration(original,duration){return false}
 video:=false
 for _,stream:=range report.Streams{
  frames,_:=strconv.ParseInt(stream.Frames,10,64)
  if frames<=0{return false}
  if stream.Type=="video" && stream.Codec=="h264"{video=true
  }else if stream.Type!="audio" || stream.Codec!="aac"{return false}
 }
 return video==requireVideo
}

// Publish a durable catalog before dropping the torrent and unlinking any
// source. On restart a published movie never re-adds its original magnet.
func (e *engine) finalizeLibrary(){
 if e.libraryDir==""{return}
 e.mu.Lock()
 defer e.mu.Unlock()
 for _,item:=range e.entries{
  if item.library==nil{
   movie:=e.preparedLibraryLocked(item)
   if movie==nil{continue}
   err:=syncLibraryFile(e.libraryDir)
   if err==nil{err=syncLibraryFile(filepath.Dir(e.libraryDir))}
   if err!=nil{
    log.Printf("Could not sync converted movie %s: %v",item.hash,err)
    continue
   }
   if err:=e.saveLibraryLocked(item.hash,movie);err!=nil{
    log.Printf("Could not publish converted movie %s: %v",item.hash,err)
    continue
   }
   item.library=movie
   item.torrent.DisallowDataDownload()
   item.torrent.Drop()
   item.torrent=nil
   item.fileManifest=nil
  }
  e.removeLibraryOriginalsLocked(item)
 }
}

func (e *engine) preparedLibraryLocked(item *entry)*libraryMovie{
 if item.torrent==nil || item.paused || !item.validated || item.rejectionReason!=""{return nil}
 tt:=item.torrent
 if tt.Info()==nil{return nil}
 movie:=&libraryMovie{}
 for _,file:=range tt.Files(){
  path:=filepath.ToSlash(file.Path())
  if !allowedMediaPath(path) || file.Length()<=0 || !strings.EqualFold(filepath.Ext(path),".mkv"){continue}
  key:=mkvKey(item.hash,path)
  prepared,ready:=readPreparedLibrary(e.libraryDir,key)
  if !ready || prepared.Source.Path!=path{return nil}
  info,err:=os.Lstat(filepath.Join(e.downloads,filepath.FromSlash(path)))
  if err!=nil || !prepared.Source.matches(info){return nil}
  dir:="converted/"+key+"/"
  stem:=strings.TrimSuffix(filepath.Base(path),filepath.Ext(path))
  if !appendLibraryFile(movie,e.libraryDir,dir+stem+".mp4",key+".mp4"){return nil}
  for _,track:=range prepared.Tracks{
   index:=strconv.Itoa(track.Index)
   if !appendLibraryFile(movie,e.libraryDir,dir+stem+"."+index+"."+mkvLanguage(track.Language)+".vtt",key+"."+index+".vtt"){return nil}
  }
  movie.Originals=append(movie.Originals,prepared.Source)
 }
 if len(movie.Originals)==0{return nil}
 // Only check download completion once every MKV output is ready. MP4-only
 // rows and unfinished conversions never need progress snapshots here.
 for _,file:=range tt.Files(){
  path:=filepath.ToSlash(file.Path())
  if !allowedMediaPath(path) || file.Length()<=0{continue}
  if !e.fileVerifiedLocked(item,tt,path){return nil}
  if !strings.EqualFold(filepath.Ext(path),".mkv"){movie.Files=append(movie.Files,libraryFile{Path:path,Size:file.Length()})}
 }
 movie.Owned=e.torrentAllFilesLocked(item)
 return movie
}

func appendLibraryFile(movie *libraryMovie,dir,path,stored string)bool{
 info,err:=os.Stat(filepath.Join(dir,stored))
 if err!=nil || !info.Mode().IsRegular() || info.Size()<=0{return false}
 movie.Files=append(movie.Files,libraryFile{Path:path,Size:info.Size(),Stored:stored})
 return true
}

func (e *engine) removeLibraryOriginalsLocked(item *entry){
 movie:=item.library
 if len(movie.Originals)==0{return}
 for _,file:=range movie.Files{
  if file.Stored==""{continue}
  info,err:=os.Stat(filepath.Join(e.libraryDir,file.Stored))
  if err!=nil || !info.Mode().IsRegular() || info.Size()!=file.Size{return}
 }
 // An unresolved magnet may share an on-disk path with this movie.
 if e.unknownOwnerLocked(){return}
 // Force the committed library row out of WAL before unlinking its source.
 var busy,frames,checkpointed int
 if err:=e.db.QueryRow("PRAGMA wal_checkpoint(FULL)").Scan(&busy,&frames,&checkpointed);err!=nil || busy!=0 || checkpointed<frames{return}
 root,err:=os.OpenRoot(e.downloads)
 if err!=nil{return}
 defer root.Close()
 originals:=make([]string,0,len(movie.Originals))
 replaced:=make(map[string]bool,len(movie.Originals))
 for _,source:=range movie.Originals{
  if !safeTorrentPath(source.Path){return}
  info,err:=root.Lstat(filepath.FromSlash(source.Path))
  if err!=nil && !os.IsNotExist(err){return}
  if err==nil && source.matches(info){originals=append(originals,source.Path)}
  replaced[source.Path]=true
 }
 if err:=e.deleteTorrentFilesLocked(item,originals);err!=nil{
  log.Printf("Could not remove converted MKV for %s: %v",item.hash,err)
  return
 }
 next:=*movie
 next.Originals=nil
 next.Owned=nil
 for _,path:=range movie.Owned{if !replaced[path]{next.Owned=append(next.Owned,path)}}
 if err:=e.saveLibraryLocked(item.hash,&next);err!=nil{
  log.Printf("Could not record removal of converted MKV for %s: %v",item.hash,err)
  return
 }
 item.library=&next
}

func (e *engine) removeLibraryFilesLocked(item *entry,owned []string)error{
 if e.libraryDir==""{return nil}
 keys:=map[string]bool{}
 if item.library!=nil{
  for _,file:=range item.library.Files{
   if file.Stored!=""{keys[strings.SplitN(file.Stored,".",2)[0]]=true}
  }
 }else{
  for _,path:=range owned{
   if strings.EqualFold(filepath.Ext(path),".mkv"){keys[mkvKey(item.hash,path)]=true}
  }
 }
 if len(keys)==0{return nil}
 root,err:=os.OpenRoot(e.libraryDir)
 if os.IsNotExist(err){return nil}
 if err!=nil{return err}
 defer root.Close()
 entries,err:=os.ReadDir(e.libraryDir)
 if err!=nil{return err}
 for _,entry:=range entries{
  match:=playbackArtifact.FindStringSubmatch(entry.Name())
  if match==nil || !keys[match[1]] || !entry.Type().IsRegular(){continue}
  if err:=root.Remove(entry.Name());err!=nil && !os.IsNotExist(err){return fmt.Errorf("remove converted movie: %w",err)}
 }
 return nil
}

func (e *engine) cancelPlaybackLocked(item *entry,owned []string){
 if e.playback==nil{return}
 e.playback.mu.Lock()
 defer e.playback.mu.Unlock()
 for id,stream:=range e.playback.hls{
  if stream.hash==item.hash{delete(e.playback.hls,id)}
 }
 e.playback.segments=slices.DeleteFunc(e.playback.segments,func(s hlsSegment)bool{return s.playback.hash==item.hash})
 e.playback.probes=slices.DeleteFunc(e.playback.probes,func(p playbackProbe)bool{return p.hash==item.hash})
 e.playback.cancelInspectionsLocked(item.hash)
 for key,job:=range e.playback.pending{
  if key.playback.hash==item.hash{job.cancel()}
 }
 for _,path:=range owned{
  if !strings.EqualFold(filepath.Ext(path),".mkv"){continue}
  key:=mkvKey(item.hash,path)
  for _,variant:=range []string{key,key+faststartSuffix}{
   if job:=e.playback.jobs[variant];job!=nil{
    if job.cancel!=nil{job.cancel()}
    delete(e.playback.jobs,variant)
   }
  }
 }
}
