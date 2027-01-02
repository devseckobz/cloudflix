package main

import (
 "context"
 "crypto/sha256"
 "fmt"
 "os"
 "path/filepath"
 "testing"
)

func TestRetireLegacyIdentity(t *testing.T){
 root:=t.TempDir()
 uid:=uint32(os.Getuid())
 path:=filepath.Join(root,"worker")
 data:=[]byte("managed")
 files:=map[string]string{"worker":fmt.Sprintf("%x",sha256.Sum256(data))}
 if legacySearchReady(root,uid,files){t.Fatal("missing worker")}
 if err:=os.WriteFile(path,data,0755);err!=nil{t.Fatal(err)}
 if !legacySearchReady(root,uid,files){t.Fatal("expected exact match")}
 if legacySearchReady(root,uid+1,files){t.Fatal("unexpected owner")}
 if err:=os.Mkdir(path+".d",0755);err!=nil{t.Fatal(err)}
 if legacySearchReady(root,uid,files){t.Fatal("local override")}
 if err:=os.Remove(path+".d");err!=nil{t.Fatal(err)}
 if err:=os.Chmod(path,0775);err!=nil{t.Fatal(err)}
 if legacySearchReady(root,uid,files){t.Fatal("group writable worker")}
 if err:=os.Chmod(path,0755);err!=nil{t.Fatal(err)}
 if err:=os.Rename(path,path+".real");err!=nil{t.Fatal(err)}
 if err:=os.Symlink(path+".real",path);err!=nil{t.Fatal(err)}
 if legacySearchReady(root,uid,files){t.Fatal("symlinked worker")}
 if err:=os.Remove(path);err!=nil{t.Fatal(err)}
 if err:=os.WriteFile(path,[]byte("modified"),0755);err!=nil{t.Fatal(err)}
 if legacySearchReady(root,uid,files){t.Fatal("modified worker")}
}

func TestRetireLegacyRequest(t *testing.T){
 root:=t.TempDir()
 retireManagedProwlarr(context.Background(),root)
 request:=filepath.Join(root,"prowlarr.request")
 if _,err:=os.Lstat(request);!os.IsNotExist(err){t.Fatal("nonstandard data directory touched")}
 if err:=requestSearchRetirement(root);err!=nil{t.Fatal(err)}
 if s,err:=os.Stat(request);err!=nil || s.Mode().Perm()!=0600{t.Fatalf("unsafe permissions: %v %v",s,err)}
 if data,err:=os.ReadFile(request);err!=nil || string(data)!="disable\n"{t.Fatalf("invalid request %q: %v",data,err)}
 if err:=os.WriteFile(request,[]byte("update\n"),0600);err!=nil{t.Fatal(err)}
 if err:=requestSearchRetirement(root);!os.IsExist(err){t.Fatalf("queued action: %v",err)}
 if data,err:=os.ReadFile(request);err!=nil || string(data)!="update\n"{t.Fatal("replaced a queued action")}
 if entries,err:=os.ReadDir(root);err!=nil || len(entries)!=1{t.Fatal("leaked temporary files")}
}
