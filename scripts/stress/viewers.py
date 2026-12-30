"""Paced HTTP playback clients for the private Docker fixture only."""
import hashlib, http.client, json, math, select, sys, threading, time
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

mode, count, seconds, layout = sys.argv[1:]
n, length = int(count), int(seconds)
assert 0<n<=256 and 4<=length<=120 and length%4==0
assert layout in ('independent','shared','offset')
assert mode in ('mixed','direct','audio','remux','720','480','360','240')
clock = time.monotonic
barrier = threading.Barrier(n,timeout=20)
def connect():
 return http.client.HTTPConnection('127.0.0.1',8912,timeout=20)

def viewer(i):
 headers = {'Cookie':'cloudflix_session='+hashlib.sha256(f'fixture-{i}'.encode()).hexdigest()}
 conn = connect()
 events = connect()
 stats = dict(stalls=0,delay=0,served=0,probe=0)
 def get(path,extra=None,post=None):
  h = headers.copy()
  if extra: h.update(extra)
  if post: h['Content-Type']='application/json'
  conn.request('POST' if post else 'GET',path,body=post,headers=h)
  r = conn.getresponse()
  buf = r.read()
  if r.status>=400: raise ValueError(str(r.status)+' '+path.split('?')[0].split('/')[-1])
  return buf
 try:
  kind = mode if mode!='mixed' else ['direct','direct','audio','480'][i%4]
  name = 'source.mp4' if kind in ('direct','remux') else 'source.mkv'
  k = (i%64 if layout=='independent' else 0)+(1 if name.endswith('mp4') else 1001)
  key = f'{k:040x}'
  prefix = '/api/playback/'+key+'/'
  start = (i*4)%(124-length) if layout=='offset' else 0
  events.request('GET','/api/events',headers=headers)
  stream = events.getresponse()
  if stream.status!=200: raise RuntimeError('events')
  barrier.wait()
  t0 = clock()
  index = start//4
  if kind=='direct':
   size = Path('/bench/'+name).stat().st_size
   url = '/api/media/'+key+'?path='+name
  else:
   manifest = 'copy' if kind in ('audio','remux') else 'hls'
   url = prefix+manifest+'.m3u8?path='+name+'&start='+str(start)
   if manifest=='hls': url+='&quality='+kind
   for retry in range(2):
    try:
     playlist = get(url).decode()
     break
    except ValueError as e:
     if retry or not str(e).startswith('503'): raise
     stats['probe']+=1
     time.sleep(0.5)
   segments = [line for line in playlist.splitlines() if line.startswith('/api/')]
   durations = [float(line.split(':')[1].split(',')[0]) for line in playlist.splitlines() if line.startswith('#EXTINF:')]
   assert len(segments)==len(durations) and len(segments)>index
  elapsed=0
  beat=5
  while elapsed<length-0.02:
   # Drain available catalog updates as the page would. Keep this separate
   # from the time spent waiting on actual media requests.
   if events.sock is not None and select.select([events.sock],[],[],0)[0]:
    if not stream.read1(256*1024): raise RuntimeError('events ended')
   if elapsed:
    # At most two complete segments queued. Every segment after the first
    # must arrive before its scheduled start, even if a previous one stalled.
    while True:
     age=clock()-first
     if age>=beat:
      get('/api/session/watching',post=json.dumps({'hash':key,'position':start+age}))
      beat+=5
     elif age>=elapsed-8: break
     else: time.sleep(min(beat,elapsed-8)-age)
   if kind=='direct':
    a,b = size*(start+elapsed)//124,size*(start+elapsed+4)//124
    buf=get(url,{'Range':f'bytes={a}-{b-1}'})
    assert len(buf)==b-a
    duration=4
   else:
    buf=get(segments[index])
    assert buf[0]==71 and len(buf)%188==0
    duration=durations[index]
   now=clock()
   stats['served']+=len(buf)
   if elapsed==0:
    first=now
    stats['start']=now-t0
   elif now>first+elapsed+stats['delay']:
    stats['stalls']+=1
    stats['delay']=now-first-elapsed
   elapsed+=duration
   index+=1
   if stats['delay']>5: raise RuntimeError('overload')
  # Stop once the last byte is available, without waiting through the tail.
 except Exception as exc:
  stats['error']=str(exc) or type(exc).__name__
 finally:
  conn.close()
  events.close()
 return stats

for _ in range(240):
 try:
  c=connect()
  c.request('GET','/api/health')
  if c.getresponse().status==200:
   c.close()
   break
 except OSError: pass
 time.sleep(.1)
else: raise RuntimeError('server not ready')
t=clock()
with ThreadPoolExecutor(max_workers=n) as pool:
 rows=list(pool.map(viewer,range(n)))
times=sorted(s['start'] for s in rows if 'start' in s)
failed=[s['error'] for s in rows if 'error' in s]
print(json.dumps(dict(mode=mode,n=n,seconds=length,layout=layout,
 startupMax=round(max(times,default=0),3),startupP95=round(times[math.ceil(len(times)*.95)-1],3) if times else None,
 affected=sum(bool(s['stalls'] or s.get('error')) for s in rows),stalls=sum(s['stalls'] for s in rows),
 delayMax=round(max(s['delay'] for s in rows),3),retries=sum(s['probe'] for s in rows),
 errors=len(failed),reason=sorted(set(failed))[:4],MB=round(sum(s['served'] for s in rows)/1e6,2),
 run=round(clock()-t,2))))
