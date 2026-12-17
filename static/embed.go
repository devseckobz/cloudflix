package static

import (
 "bytes"
 "compress/gzip"
 "embed"
 "io/fs"
 "mime"
 "net/http"
 "path"
 "strconv"
 "strings"
 "time"
)

//go:embed all:dist
var embedded embed.FS

func Handler() http.Handler {
 sub, err := fs.Sub(embedded, "dist")
 if err != nil { panic(err) }
 return serveSPA(sub)
}

func serveSPA(sub fs.FS)http.Handler{
 files := http.FileServer(http.FS(sub))
 contents,readErr:=fs.ReadFile(sub,"index.html")
 // Vite names these assets by content. Compress each once for all clients.
 packed:=make(map[string][]byte)
 assets,_:=fs.ReadDir(sub,"assets")
 for _,asset:=range assets{
  name:="assets/"+asset.Name()
  if asset.IsDir() || (path.Ext(name)!=".js" && path.Ext(name)!=".css"){continue}
  data,err:=fs.ReadFile(sub,name)
  if err!=nil || len(data)<1024{continue}
  var buf bytes.Buffer
  z:=gzip.NewWriter(&buf)
  _,_=z.Write(data)
  if z.Close()==nil && buf.Len()<len(data){packed[name]=buf.Bytes()}
 }
 return http.HandlerFunc(func(w http.ResponseWriter,r *http.Request) {
  if r.Method!=http.MethodGet && r.Method!=http.MethodHead{
   w.Header().Set("Allow","GET, HEAD")
   http.Error(w,"method not allowed",http.StatusMethodNotAllowed)
   return
  }
  name:=strings.TrimPrefix(r.URL.Path,"/")
  if name=="api" || strings.HasPrefix(name,"api/"){http.NotFound(w,r);return}
  if name!="" && name!="index.html"{
   info,err:=fs.Stat(sub,name)
   if err==nil && info.Mode().IsRegular(){
    if data,ok:=packed[name];ok{
     w.Header().Set("Vary","Accept-Encoding")
     w.Header().Set("Cache-Control","public, max-age=31536000, immutable")
     if r.Header.Get("Range")=="" && AcceptsGzip(r.Header.Get("Accept-Encoding")){
      w.Header().Set("Content-Encoding","gzip")
      w.Header().Set("Content-Type",mime.TypeByExtension(path.Ext(name)))
      w.Header().Set("Content-Length",strconv.Itoa(len(data)))
      if r.Method!=http.MethodHead{_,_=w.Write(data)}
      return
     }
    }
    files.ServeHTTP(w,r)
    return
   }
   // A stale asset URL must not return a successful HTML document.
   if err==nil || strings.HasPrefix(name,"assets/") || strings.Contains(name,"."){
    http.NotFound(w,r)
    return
   }
  }
  if readErr!=nil {http.Error(w,"frontend build unavailable",503);return}
  w.Header().Set("Content-Type","text/html; charset=utf-8")
  w.Header().Set("Cache-Control","no-store, must-revalidate")
  http.ServeContent(w,r,"cloudflix.html",time.Time{},bytes.NewReader(contents))
 })
}

// AcceptsGzip checks for an explicit gzip preference with nonzero weight.
func AcceptsGzip(header string)bool{
 for token:=range strings.SplitSeq(header,","){
  encoding,param,weighted:=strings.Cut(token,";")
  if !strings.EqualFold(strings.TrimSpace(encoding),"gzip"){continue}
  if !weighted{return true}
  key,value,ok:=strings.Cut(param,"=")
  q,err:=strconv.ParseFloat(strings.TrimSpace(value),64)
  return ok && strings.EqualFold(strings.TrimSpace(key),"q") && err==nil && q>0 && q<=1
 }
 return false
}
