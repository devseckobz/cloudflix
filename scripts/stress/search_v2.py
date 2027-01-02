"""Offline Knaben/TMDB simulator and concurrent Search v2 playback workload."""
import hashlib, http.client, json, math, subprocess, sys, threading, time
from concurrent.futures import ThreadPoolExecutor
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from urllib.parse import parse_qs, quote, urlsplit

lock=threading.Lock()
calls=active=peak=0

class Fixture(BaseHTTPRequestHandler):
 def log_message(self,*args): pass
 def do_GET(self):
  global calls,active,peak
  with lock:
   calls+=1
   active+=1
   peak=max(peak,active)
  url=urlsplit(self.path)
  term=parse_qs(url.query).get('q',['Sintel 2010'])[0]
  time.sleep(.08)
  if url.path=='/tmdb':
   data={'results':[{'id':101,'title':'Sintel','original_title':'Sintel','release_date':'2010-09-27','genre_ids':[16],'vote_average':7.5}]}
  else:
   hits=[]
   for i,(label,seeds) in enumerate([('1080p H.264 AAC MP4',25),('2160p HEVC HDR DTS',42),('720p H.264 AAC MP4',10),('480p XviD',0),('1080p AV1',5)]):
    key=hashlib.sha1((term+str(i)).encode()).hexdigest()
    hits.append(dict(title=term+' '+label,hash=key,magnetUrl='magnet:?xt=urn:btih:'+key,bytes=600000000+i*123000000,seeders=seeds,date=f'2026-01-0{i+1}T00:00:00Z',categoryId=[3001000,3000000]))
   data={'hits':hits}
  payload=json.dumps(data).encode()
  with lock: active-=1
  self.send_response(200)
  self.send_header('Content-Type','application/json')
  self.send_header('Content-Length',str(len(payload)))
  self.end_headers()
  self.wfile.write(payload)

def batch(n,rounds,title):
 before=calls
 barrier=threading.Barrier(n,timeout=10)
 def client(i):
  conn=http.client.HTTPConnection('127.0.0.1',8912,timeout=8)
  headers={'Cookie':'cloudflix_session='+hashlib.sha256(f'fixture-{i}'.encode()).hexdigest()}
  samples=[]
  try:
   barrier.wait()
   for j in range(rounds):
    path='/api/search/knaben?q='+quote(title(i,j)+' 2010')
    start=time.monotonic()
    conn.request('GET',path,headers=headers)
    res=conn.getresponse()
    data=json.loads(res.read())
    assert res.status==200 and len(data.get('results',[]))==5 and not data.get('stale'),(res.status,str(data)[:120])
    samples.append((time.monotonic()-start)*1000)
    if rounds>8: time.sleep(.33)
  finally: conn.close()
  return samples
 with ThreadPoolExecutor(max_workers=n) as pool:
  times=sorted(x for row in pool.map(client,range(n)) for x in row)
 return dict(requests=len(times),upstream=calls-before,p95ms=round(times[math.ceil(.95*len(times))-1],2),maxms=round(times[-1],2))

def run():
 for _ in range(150):
  try:
   conn=http.client.HTTPConnection('127.0.0.1',8912,timeout=1)
   conn.request('GET','/api/health')
   if conn.getresponse().status==200: break
  except OSError: pass
  finally: conn.close()
  time.sleep(.1)
 else: raise RuntimeError('app unavailable')
 for label,n,rounds,title,want in [
  ('cold',64,1,lambda i,j:'Sintel',1),
  ('warm',64,4,lambda i,j:'Sintel',0),
  ('distinct',48,1,lambda i,j:f'Fixture Movie {i}',48)]:
  result=batch(n,rounds,title)
  print(label,result,flush=True)
  assert result['upstream']==want
 for n in (64,100,150,200):
  with subprocess.Popen(['python3','/stress/viewers.py','direct',str(n),'24','independent'],stdout=subprocess.PIPE,text=True) as viewers:
   result=batch(48,32,lambda i,j:f'Cloud Movie {n} Part {j}' if i%8==0 else 'Sintel')
   playback=json.loads(viewers.communicate(timeout=60)[0])
   print('mixed',result,playback,flush=True)
   assert viewers.returncode==0 and playback['affected']==0 and result['upstream']==32
 print('peak upstream concurrency',peak)
 assert peak<=4

if __name__=='__main__':
 server=ThreadingHTTPServer(('127.0.0.1',8914),Fixture)
 if sys.argv[1:]==['serve']: server.serve_forever()
 else:
  threading.Thread(target=server.serve_forever,daemon=True).start()
  run()
