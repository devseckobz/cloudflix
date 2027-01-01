"""Isolated Cloudflix Search load driver. Never contacts real indexers."""
import hashlib,http.client,http.server,json,math,os,subprocess,sys,threading,time
from concurrent.futures import ThreadPoolExecutor
from urllib.parse import parse_qs,urlsplit,quote
from urllib.request import Request,urlopen
from xml.sax.saxutils import escape

clock=time.monotonic
counts={}
class Indexer(http.server.BaseHTTPRequestHandler):
 protocol_version='HTTP/1.1'
 def log_message(self,*args): pass
 def do_GET(self):
  path=urlsplit(self.path)
  name=path.path.split('/')[1]
  params=parse_qs(path.query)
  title=params.get('q',['Fixture'])[0]
  if params.get('t')==['caps']:
   body='<caps><server title="Fixture"/><limits max="100" default="50"/><searching><search available="yes" supportedParams="q"/><movie-search available="yes" supportedParams="q"/></searching><categories><category id="2000" name="Movies"/></categories></caps>'
  else:
   with lock: counts[name]=counts.get(name,0)+1
   if title.startswith('Offline'):
    self.send_error(503)
    return
   time.sleep(.08)
   body='<rss xmlns:torznab="http://torznab.com/schemas/2015/feed" version="2.0"><channel><title>Test fixture</title>'
   for i in range(5):
    h=hashlib.sha1(f'{name}-{title}-{i}'.encode()).hexdigest()
    label=escape(title)+' '+['2160p','1080p','720p','480p','1080p'][i]+' WEB-DL x264 AAC'
    magnet='magnet:?xt=urn:btih:'+h
    body+=f'<item><title>{label}</title><guid isPermaLink="false">{h}</guid><link>{magnet}</link><size>1024000000</size><pubDate>Mon, 01 Jan 2024 00:00:00 +0000</pubDate><enclosure url="{magnet}" length="1024000000" type="application/x-bittorrent"/><torznab:attr name="category" value="2000"/><torznab:attr name="seeders" value="{i+1}"/><torznab:attr name="infohash" value="{h}"/><torznab:attr name="magneturl" value="{magnet}"/></item>'
   body+='</channel></rss>'
  raw=body.encode()
  self.send_response(200)
  self.send_header('Content-Type','application/rss+xml')
  self.send_header('Content-Length',str(len(raw)))
  self.end_headers()
  self.wfile.write(raw)

lock=threading.Lock()
def start_indexer(host='127.0.0.1'):
 server=http.server.ThreadingHTTPServer((host,8914),Indexer)
 threading.Thread(target=server.serve_forever,daemon=True).start()
 return server

def configure():
 def api(path,data=None):
  req=Request('http://127.0.0.1:19696/api/v1/'+path,headers={'X-Api-Key':os.environ['FIXTURE_KEY'],'Content-Type':'application/json'},data=json.dumps(data).encode() if data else None)
  return json.load(urlopen(req,timeout=60))
 for _ in range(240):
  try:
   version=api('system/status')['version']
   break
  except OSError: time.sleep(.25)
 else: raise RuntimeError('Prowlarr unavailable')
 if not api('indexer'):
  cfg=next(p for p in api('indexer/schema') if p['name']=='Generic Torznab')
  cfg.update(name='Local Movie Fixture',enable=True,appProfileId=1)
  for f in cfg['fields']:
   if f['name']=='baseUrl':f['value']='http://127.0.0.1:8914/relay'
   if f['name']=='apiPath':f['value']='/api'
   if f['name']=='apiKey':f['value']='local-test-only'
  api('indexer',cfg)
 result=api('search?query=Fixture&categories=2000&type=search')
 assert result and result[0].get('infoHash'), 'missing fixture results'
 print(json.dumps({'prowlarr':version,'preflight':len(result)}),flush=True)

def bench(mode):
 sources=['open','indexer','custom-extra']
 if mode=='automatic':
  from auto_fixture import start_bridge
  bridge=start_bridge(start_indexer)
  sources.append('managed')
 if mode=='hybrid':
  configure()
  sources.append('prowlarr')
 # Keep the client, fixture trackers and playback simulation outside the
 # resource-limited cgroup. Both applications share the same CPU and RAM.
 local=threading.local()
 def get(i,path,payload=None):
  if not hasattr(local,'conn'):
   local.conn=http.client.HTTPConnection('127.0.0.1',8912,timeout=10)
  token=hashlib.sha256(f'fixture-{i}'.encode()).hexdigest()
  start=clock()
  local.conn.request('POST' if payload else 'GET','/api/'+path,body=json.dumps(payload) if payload else None,
   headers={'Cookie':'cloudflix_session='+token,'Content-Type':'application/json'})
  r=local.conn.getresponse()
  data=json.loads(r.read())
  return r.status,data,(clock()-start)*1000
 for _ in range(180):
  try:
   if get(0,'health')[0]==200:break
  except OSError: local.conn.close()
  time.sleep(.1)
 else: raise RuntimeError('Cloudflix unavailable')
 if mode=='automatic':
  start=clock()
  code,result,_=get(0,'search-providers/managed',{'action':'enable'})
  assert code==200,result
  for _ in range(240):
   code,result,_=get(0,'search-providers')
   auto=result['automatic']
   if auto['lastCheck'] and not auto['running']:break
   time.sleep(.25)
  assert auto['active']==5 and bridge.total()==5,auto
  print(json.dumps(dict(automatic=auto,setupSeconds=round(clock()-start,2))),flush=True)
  code,result,_=get(0,'search-providers/automatic',{'refresh':True})
  assert code==200 and result['automatic']['running'],result
  for _ in range(120):
   code,result,_=get(0,'search-providers')
   if not result['automatic']['running']:break
   time.sleep(.25)
  assert result['automatic']['active']==5 and bridge.total()==5 and not result['automatic']['running'],result
  print('PASS automatic refresh without duplicate registration',flush=True)
 code,body,_=get(0,'search-providers')
 assert code==200 and set(sources)<={p['id'] for p in body['providers'] if p['enabled']},body
 def report(label,rows,elapsed):
  times=sorted(ms for ok,ms in rows if ok)
  print(json.dumps(dict(case=label,requests=len(rows),failed=len(rows)-len(times),seconds=round(elapsed,2),
   p95ms=round(times[math.ceil(len(times)*.95)-1],1) if times else None,
   upstream=dict(counts))),flush=True)
  assert len(rows)==len(times),label
 def batch(label,n,query):
  counts.clear()
  def one(task):
   i,source=task
   code,data,ms=get(i,'search/'+source+'?q='+quote(query))
   hits=data.get('results',[])
   ok=code==200 and len(hits)==(1 if source=='open' else 5) and all('magnet' in h and 'hash' in h for h in hits)
   if not ok and i==0:print('Unexpected',source,code,len(hits),data.get('error'),flush=True)
   return ok,ms
  tasks=[(i,s) for i in range(n) for s in sources]
  start=clock()
  with ThreadPoolExecutor(max_workers=min(96,len(tasks))) as workers:
   rows=list(workers.map(one,tasks))
  report(label,rows,clock()-start)
  return rows
 batch('same-title cold',64,'Big Buck Bunny 2008')
 assert counts['native']==counts['extra']==1,counts
 if mode=='hybrid':assert counts['relay']==1,counts
 if mode=='automatic':assert 1<=counts['relay']<=5,counts
 batch('same-title cached',256,'Big Buck Bunny 2008')
 assert not counts
 # Exercise the queue with distinct queries and verify recovery.
 def distinct(i):
  code,data,ms=get(i,'search/indexer?q=Unique%20'+str(i))
  return code==200 and len(data.get('results',[]))==5,ms
 counts.clear()
 start=clock()
 with ThreadPoolExecutor(max_workers=48) as workers:
  rows=list(workers.map(distinct,range(48)))
 report('distinct-title burst',rows,clock()-start)
 assert distinct(100)[0]
 for i in range(3):assert get(i,'search/indexer?q=Offline'+str(i))[0]==502
 assert get(0,'search/indexer?q=Cooldown')[0]==503
 assert get(0,'search/custom-extra?q=Fallback')[0]==200
 assert get(0,'search/open?q=Sintel')[0]==200
 print('PASS cooldown and fallback',flush=True)
 # Cached pages stay available during cooldown. Keep active searches
 # on Torznab and real Prowlarr while direct clients consume media.
 # Four uncached Prowlarr calls keep its paced indexer requests within
 # the playback window. The other lookups run at the normal client rate.
 counts.clear()
 relay=[]
 playback=subprocess.Popen(['python3','/stress/viewers.py','direct','64','24','independent'],stdout=subprocess.PIPE,text=True)
 def search(i):
  results=[]
  for j in range(32):
   source=sources[(i+j)%len(sources)]
   cold=mode!='native' and i==1 and j<4
   if cold:
    path='search/'+sources[-1]+'?q=Relay%20'+str(j)
   elif i%8==0:
    path='search/custom-extra?q=Mixed%20'+str(j)
   else:
    path='search/'+source+'?q=Big%20Buck%20Bunny%202008'
   code,data,ms=get(100+i,path)
   if cold:relay.append(round(ms,1))
   results.append((code==200 and bool(data.get('results')),ms))
   time.sleep(.33)
  return results
 start=clock()
 with ThreadPoolExecutor(max_workers=48) as workers:
  rows=[r for group in workers.map(search,range(48)) for r in group]
 report('mixed cached + cold with playback',rows,clock()-start)
 if mode!='native':
  assert 4<=counts.get('relay',0)<=(20 if mode=='automatic' else 4),counts
  print(json.dumps(dict(coldRelayMs=relay)),flush=True)
 out,_=playback.communicate(timeout=40)
 assert playback.returncode==0
 print(out.strip(),flush=True)
 stats=json.loads(out)
 assert stats['affected']==stats['errors']==stats['stalls']==0

if __name__=='__main__':
 start_indexer()
 if sys.argv[1]=='probe':configure()
 else:bench(sys.argv[1])
