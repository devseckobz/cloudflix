package main

import (
 "context"
 "crypto/sha256"
 "encoding/hex"
 "encoding/json"
 "log"
 "os"
 "path/filepath"
 "syscall"
 "time"
)

// The v0.1.76/77 web updater replaces only the binary. Its existing worker
// accepts a fixed "disable" action (systemctl disable --now). Only use that
// bridge for the exact root-owned files shipped with these two releases.
var legacySearchFiles=map[string]string{
 "usr/local/libexec/cloudflix/prowlarr-worker.sh":"879b8a37fd19f880b7a3e168648475233b6ea2669ea6704241ed7b742d0c5580",
 "etc/systemd/system/cloudflix-prowlarr.path":"a562e11e7fa24844aad3a04ba801ee1cfca6ddf00a85ed5b4e64f1a70b041aa2",
 "etc/systemd/system/cloudflix-prowlarr-worker.service":"db4e91f2c7f87152eeb8e0097dd7c64848c3fbe105d653f4a24ee578744d2fc4",
 "etc/systemd/system/cloudflix-prowlarr.service":"da3fb4606a569d40fa411d7de5d40db4c76674b6cb748da6da12bf741d21439a",
}

func trustedLegacyFile(path string,uid uint32)[]byte{
 f,err:=os.Lstat(path)
 if err!=nil || !f.Mode().IsRegular() || f.Mode().Perm()&0022!=0 || f.Size()>32<<10{return nil}
 if stat,ok:=f.Sys().(*syscall.Stat_t);!ok || stat.Uid!=uid{return nil}
 data,err:=os.ReadFile(path)
 if err!=nil{return nil}
 return data
}

func legacySearchReady(root string,uid uint32,files map[string]string)bool{
 for name,want:=range files{
  path:=filepath.Join(root,name)
  if _,err:=os.Lstat(path+".d");!os.IsNotExist(err){return false}
  data:=trustedLegacyFile(path,uid)
  if data==nil{return false}
  sum:=sha256.Sum256(data)
  if hex.EncodeToString(sum[:])!=want{return false}
 }
 return true
}

// An atomic link prevents partial reads and never overwrites an existing
// request, even when a service update and application startup overlap.
func requestSearchRetirement(dir string)error{
 f,err:=os.CreateTemp(dir,".retire-*")
 if err!=nil{return err}
 defer os.Remove(f.Name())
 _,err=f.WriteString("disable\n")
 closeErr:=f.Close()
 if err!=nil{return err}
 if closeErr!=nil{return closeErr}
 return os.Link(f.Name(),filepath.Join(dir,"prowlarr.request"))
}

func legacySearchStatus()(enabled,busy bool){
 const statusPath="/var/lib/cloudflix-prowlarr/status.json"
 var status struct{State string;Enabled bool}
 if json.Unmarshal(trustedLegacyFile(statusPath,0),&status)!=nil{return false,false}
 return status.Enabled,status.State=="running"
}

func retireManagedProwlarr(ctx context.Context,dir string){
 if dir!="/var/lib/cloudflix"{return}
 // No helper, disabled service or independent installation: no timer, no writes.
 enabled,busy:=legacySearchStatus()
 if !enabled && !busy{return}
 if !legacySearchReady("/",0,legacySearchFiles){return}
 // An updater can still roll back until it accepts this candidate's health.
 // Old web workers mark success explicitly. For a direct upgrade allow the
 // full 20 x (2 s probe + 1 s wait) readiness window before any change.
 web:=readUpdateStatus().State=="running"
 grace:=time.Now().Add(75*time.Second)
 ticker:=time.NewTicker(2*time.Second)
 defer ticker.Stop()
 until:=time.Now().Add(16*time.Minute)
 for time.Now().Before(until){
  select{
  case <-ctx.Done():return
  case <-ticker.C:
  }
  update:=readUpdateStatus()
  if web && update.State!="running" && update.State!="success"{return}
  if update.State=="running" || (!web && time.Now().Before(grace)){continue}
  enabled,busy=legacySearchStatus()
  if busy{continue}
  if !enabled || !legacySearchReady("/",0,legacySearchFiles){return}
  err:=requestSearchRetirement(dir)
  if os.IsExist(err){continue}
  if err!=nil{log.Print("Cloudflix Search: could not request legacy service retirement. Refresh the installer helpers.")}
  return
 }
 log.Print("Cloudflix Search: legacy service still busy. Refresh the installer helpers.")
}
