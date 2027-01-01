"""Offline management bridge. Only the indexer definition is substituted.
Prowlarr validates, saves and queries five Generic Torznab indexers locally.
Neither Cloudflix's URL allowlist nor its management code has test exceptions.
"""
import copy,http.client,http.server,json,os,threading,time

def request(method,path,body=None):
 conn=http.client.HTTPConnection('127.0.0.1',19697,timeout=30)
 try:
  conn.request(method,path,json.dumps(body) if body else None,
   {'X-Api-Key':os.environ['FIXTURE_KEY'],'Content-Type':'application/json'})
  response=conn.getresponse()
  return response.status,json.loads(response.read() or b'{}')
 finally:
  conn.close()

class Bridge(http.server.BaseHTTPRequestHandler):
 created={}
 def log_message(self,*args):pass
 @staticmethod
 def total():
  status,rows=request('GET','/api/v1/indexer')
  assert status==200
  return len(rows)
 def handle_request(self):
  if self.headers.get('X-Api-Key')!=os.environ['FIXTURE_KEY']:
   self.send_error(401)
   return
  path=self.path
  body=None
  if self.command=='POST':
   payload=json.loads(self.rfile.read(int(self.headers['Content-Length'])))
   assert payload['definitionName'] in self.public
   body=copy.deepcopy(self.generic)
   for field in body['fields']:
    if field['name']=='baseUrl':
     host=self.hosts[payload['definitionName']]
     field['value']='http://'+host+':8914/relay/'+payload['definitionName']
   for key in ('id','name','enable','appProfileId'):
    if key in payload:body[key]=payload[key]
   if path=='/api/v1/indexer':
    Bridge.created[payload['name']]=payload
  if path=='/api/v1/indexer/schema':
   status,data=200,list(self.public.values())
  else:
   status,data=request(self.command,path,body)
   if status<300 and path=='/api/v1/indexer':
    def public(row):
     return dict(self.created[row['name']],id=row['id'],name=row['name'],enable=row['enable'])
    data=[public(row) for row in data] if isinstance(data,list) else public(data)
  raw=json.dumps(data).encode()
  self.send_response(status)
  self.send_header('Content-Type','application/json')
  self.send_header('Content-Length',str(len(raw)))
  self.end_headers()
  try:self.wfile.write(raw)
  except (BrokenPipeError,ConnectionResetError):pass # Slow source canceled.
 do_GET=handle_request
 do_POST=handle_request

def start_bridge(start_indexer):
 for _ in range(240):
  try:
   code,_=request('GET','/api/v1/system/status')
   if code==200:break
  except OSError:pass
  time.sleep(.25)
 else:raise RuntimeError('Prowlarr unavailable')
 assert Bridge.total()==0
 status,schemas=request('GET','/api/v1/indexer/schema')
 assert status==200
 Bridge.public={s['definitionName']:s for s in schemas if s.get('definitionName') in ('Knaben','SubsPlease')}
 for name,origin in [('internetarchive','archive.org'),('nyaasi','nyaa.si'),('bangumi-moe','bangumi.moe')]:
  Bridge.public[name]=dict(name=name,definitionName=name,configContract='CardigannSettings',
   implementation='Cardigann',protocol='torrent',privacy='public',supportsSearch=True,
   indexerUrls=['https://'+origin+'/'],capabilities={'categories':[{'id':2000}]},
   fields=[dict(name='baseUrl'),dict(name='definitionFile',value=name)])
 assert len(Bridge.public)==5
 # Model separate public hosts. SharedOrigin deliberately makes all five
 # fixtures contend for one Prowlarr per-host request budget.
 Bridge.hosts={}
 for i,name in enumerate(Bridge.public,2):
  host='127.0.0.1' if os.getenv('SHARED_ORIGIN') else '127.0.0.'+str(i)
  if host!='127.0.0.1':start_indexer(host)
  Bridge.hosts[name]=host
 Bridge.generic=next(s for s in schemas if s['name']=='Generic Torznab')
 for f in Bridge.generic['fields']:
  if f['name']=='apiPath':f['value']='/api'
  if f['name']=='apiKey':f['value']='local-test-only'
 server=http.server.ThreadingHTTPServer(('127.0.0.1',19696),Bridge)
 threading.Thread(target=server.serve_forever,daemon=True).start()
 return Bridge
