"""Disposable Docker-only fixture. No live database, media or credentials."""
import hashlib, json, os, shutil, sqlite3, subprocess, sys, tempfile, time
from pathlib import Path
from urllib.request import urlopen

exe = '/bench/' + sys.argv[1]
automatic = os.getenv('AUTOMATIC_FIXTURE')=='1' and Path('/.dockerenv').exists()
root = Path('/var/lib/cloudflix') if automatic else Path(tempfile.mkdtemp(prefix='cf-fixture-'))
if automatic:
 assert not (root/'cloudflix.db').exists()
os.environ.update(CLOUDFLIX_LISTEN='127.0.0.1:8913', CLOUDFLIX_DATA_DIR=str(root))
subprocess.run([exe,'pin','set'], input=b'342851\n',check=True)
app = subprocess.Popen([exe])
for _ in range(100):
 try:
  urlopen('http://127.0.0.1:8913/api/health',timeout=1).close()
  break
 except OSError:
  time.sleep(0.08)
else:
 raise RuntimeError('fixture failed to start')
app.terminate()
app.wait()
# The container network is isolated. Seed independent disposable test viewers
# to exclude login cost. No cookie or database comes from a running service.
db = sqlite3.connect(root/'cloudflix.db')
now = int(time.time())
for i in range(256):
 token = hashlib.sha256(f'fixture-{i}'.encode()).hexdigest()
 db.execute('INSERT INTO sessions(token_hash,expires_at,created_at,last_seen) VALUES(?,?,?,?)',
            (hashlib.sha256(token.encode()).hexdigest(),now+7200,now,now))
(root/'library').mkdir()
for name,base in [('source.mp4',1),('source.mkv',1001)]:
 # The server requires files within its library root. Use local copies.
 shutil.copyfile('/bench/'+name,root/'library'/name)
 size = (root/'library'/name).stat().st_size
 for i in range(64):
  key = f'{base+i:040x}'
  library = json.dumps({'Files':[{'Path':name,'Stored':name,'Size':size}]})
  db.execute('INSERT INTO torrents(hash,magnet,title,looked_up,library) VALUES(?,?,?,?,?)',
             (key,'fixture-'+key,'Fixture '+key[-4:],1,library))
db.commit()
db.close()
os.environ['CLOUDFLIX_LISTEN']='127.0.0.1:8912'
os.execv(exe,[exe])
