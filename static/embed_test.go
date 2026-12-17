package static

import (
 "compress/gzip"
 "io"
 "net/http/httptest"
 "strings"
 "testing"
 "testing/fstest"
)

func TestAssetCompression(t *testing.T){
 content:=strings.Repeat("const test = true\n",100)
 h:=serveSPA(fstest.MapFS{"assets/index-hash.js":{Data:[]byte(content)}})
 for encoding,want:=range map[string]bool{"":false,"br":false,"gzip;q=0":false,"br, GZip; q=0.5":true,"gzip":true}{
  req:=httptest.NewRequest("GET","/assets/index-hash.js",nil)
  req.Header.Set("Accept-Encoding",encoding)
  w:=httptest.NewRecorder()
  h.ServeHTTP(w,req)
  if w.Header().Get("Vary")!="Accept-Encoding" || (w.Header().Get("Content-Encoding")=="gzip")!=want{t.Fatal(encoding,w.Header())}
  var body io.Reader=w.Body
  if want{
   reader,err:=gzip.NewReader(body)
   if err!=nil{t.Fatal(err)}
   defer reader.Close()
   body=reader
  }
  raw,err:=io.ReadAll(body)
  if err!=nil || string(raw)!=content{t.Fatal("asset mismatch",err)}
 }
}

func TestSPAFallback(t *testing.T){
 h:=serveSPA(fstest.MapFS{
  "index.html":{Data:[]byte("shell")},
  "assets/movie.js":{Data:[]byte("bundle")},
 })
 for _,tc:=range []struct{method,path string;code int;body string}{
  {"GET","/",200,"shell"},{"HEAD","/settings",200,""},{"GET","/downloader",200,"shell"},
  {"GET","/assets/movie.js",200,"bundle"},{"GET","/assets/missing.js",404,""},
  {"GET","/api/missing",404,""},{"GET","/assets/",404,""},{"POST","/settings",405,""},
 }{
  w:=httptest.NewRecorder()
  h.ServeHTTP(w,httptest.NewRequest(tc.method,tc.path,nil))
  if w.Code!=tc.code || (tc.code==200 && w.Body.String()!=tc.body){t.Errorf("%s %s: %d %q",tc.method,tc.path,w.Code,w.Body.String())}
 }
}
