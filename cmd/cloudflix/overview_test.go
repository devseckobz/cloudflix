package main

import (
 "context"
 "database/sql"
 "io"
 "net/http/httptest"
 "strings"
 "testing"
)

// Keep the original parser and lookup fixtures on the same production paths.
func parseTMDBMovie(data io.Reader,year string)(string,string,string,string,float64,string,error){
 m,err:=readMovieMetadata(data,year)
 return m.Title,m.Year,m.Poster,m.Backdrop,m.Rating,m.Genre,err
}
func lookupMovieURL(ctx context.Context,endpoint,title,year string,key ...string)(string,string,string,string,float64,string){
 token:=""
 if len(key)>0{token=key[0]}
 m:=searchMovie(ctx,endpoint,title,year,token)
 return m.Title,m.Year,m.Poster,m.Backdrop,m.Rating,m.Genre
}

func TestPremiereOverviewMigrationAndRead(t *testing.T){
 db,err:=sql.Open("sqlite",":memory:")
 if err!=nil{t.Fatal(err)}
 defer db.Close()
 if _,err=db.Exec("CREATE TABLE torrents(hash TEXT PRIMARY KEY,looked_up INTEGER,rejection_reason TEXT); INSERT INTO torrents VALUES('film',1,'')");err!=nil{t.Fatal(err)}
 if err=ensureOverviewSchema(db);err!=nil{t.Fatal(err)}
 var lookedUp int
 if err=db.QueryRow("SELECT looked_up FROM torrents").Scan(&lookedUp);err!=nil||lookedUp!=0{t.Fatal("existing movie not queued for metadata refresh",err)}
 info,err:=readMovieMetadata(strings.NewReader(`{"results":[{"title":"Film","overview":" Rain at dusk. "}]}`),"2025")
 if err!=nil||info.Overview!="Rain at dusk."{t.Fatal(info,err)}
 if _,err=db.Exec("UPDATE torrents SET overview=?,looked_up=1",info.Overview);err!=nil{t.Fatal(err)}
 if err=ensureOverviewSchema(db);err!=nil{t.Fatal(err)}
 if err=db.QueryRow("SELECT looked_up FROM torrents").Scan(&lookedUp);err!=nil||lookedUp!=1{t.Fatal("repeat migration reset metadata",err)}
 a:=&application{db:db}
 r:=httptest.NewRequest("GET","/api/movies/film/overview",nil)
 r.SetPathValue("hash","film")
 w:=httptest.NewRecorder()
 a.movieOverview(w,r)
 if w.Code!=200||!strings.Contains(w.Body.String(),info.Overview){t.Fatal(w.Code,w.Body)}
}
