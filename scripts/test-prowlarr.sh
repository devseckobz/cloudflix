#!/usr/bin/env bash
# Opt-in smoke fixture. Run as root only in a fresh prowlarr-test container
# with --network none and the pinned release at /tmp/prowlarr.tar.gz.
# The manager is real, but PID 1 is not systemd. Emulate service supervision
# and GitHub delivery while using the real Prowlarr executable and HTTP API.
set -Eeuo pipefail
[[ $EUID == 0 && -f /.dockerenv && "${CLOUDFLIX_PROWLARR_FIXTURE:-}" == 1 ]] || exit 2
export SOURCE="$(cd "$(dirname "$0")/../installer" && pwd)"
export UNIT=/etc/systemd/system/cloudflix-prowlarr.service
export STATE=/var/lib/cloudflix-prowlarr
export PROFILE=/var/lib/cloudflix-prowlarr-data
export BIN=/opt/cloudflix-prowlarr
export TEST_RELEASE=/tmp/prowlarr.tar.gz
[[ -s "$TEST_RELEASE" ]]
for path in /var/lib/cloudflix "$PROFILE" "$STATE" "$BIN" "$UNIT" /etc/systemd/system/cloudflix.service /usr/local/libexec/cloudflix /usr/local/bin/cloudflix /etc/cloudflix;do
 [[ ! -e "$path" ]] || { echo "Use a fresh disposable container"; exit 2; }
done
useradd -r -U -M -d /var/lib/cloudflix -s /usr/sbin/nologin cloudflix
install -d -m 0700 -o cloudflix -g cloudflix /var/lib/cloudflix
install -d /etc/systemd/system /tmp/fixture
touch /etc/systemd/system/cloudflix.service
export PATH=/tmp/fixture:$PATH
export REAL_CURL="$(command -v curl)"
cat > /tmp/fixture/curl <<'SH'
#!/usr/bin/env bash
set -eu
while (($#));do
 case "$1" in
  https://raw.githubusercontent.com/devseckobz/cloudflix/main/installer/*.sh)
   cp "$SOURCE/${1##*/}" "$3";exit;;
  https://github.com/Prowlarr/Prowlarr/releases/download/*)
   echo download >> /tmp/packages
   if [[ -e /tmp/bad-digest ]];then echo invalid > "$3";else cp "$TEST_RELEASE" "$3";fi;exit;;
  -q) if [[ ${2:-} == --noproxy ]];then exec "$REAL_CURL" "$@";fi;;
 esac
 shift
done
exit 2
SH
cat > /tmp/fixture/systemctl <<'SH'
#!/usr/bin/env bash
set -eu
[[ "${!#}" == cloudflix-prowlarr.service || "$1" == show ]] || {
 case "$1" in is-active|is-enabled)returnCode=1;; *)returnCode=0;; esac
 exit "$returnCode"
}
running(){
 [[ -s /tmp/pr-pid && "$(ps -p "$(< /tmp/pr-pid)" -o stat=)" != Z* ]] && kill -0 "$(< /tmp/pr-pid)" 2>/dev/null
}
case "$1" in
 show) cat /tmp/pr-pid;;
 is-enabled) [[ -e /tmp/pr-enabled ]];;
 is-active) running;;
 enable)
  touch /tmp/pr-enabled
  running && exit 0
  if [[ -e /tmp/fail-once ]];then rm /tmp/fail-once; exit 1;fi
  cd "$PROFILE"
  set -a
  source "$STATE/service.env"
  while read -r line;do
   read -ra vars <<< "${line#Environment=}"
   export "${vars[@]}"
  done < <(grep '^Environment=' "$UNIT")
  read -ra exec_line <<< "$(sed -n 's/^ExecStart=//p' "$UNIT")"
  setpriv --reuid=cloudflix-prowlarr --regid=cloudflix-prowlarr --init-groups -- "${exec_line[@]}" </dev/null >/tmp/service.log 2>&1 9>&- &
  echo "$!" >/tmp/pr-pid;;
 stop|disable)
  if running;then
   kill "$(< /tmp/pr-pid)"
   for _ in {1..100};do running || break;sleep .1;done
   ! running
  fi
  rm -f /tmp/pr-pid
  if [[ "$1" == disable ]];then rm -f /tmp/pr-enabled;fi;;
 *) exit 1;;
esac
SH
chmod +x /tmp/fixture/{systemctl,curl}
worker=/usr/local/libexec/cloudflix/prowlarr-worker.sh
request(){
 printf '%s\n' "$1" | runuser -u cloudflix -- tee /var/lib/cloudflix/prowlarr.request >/dev/null
 "$worker"
}
# Exercise the app account and the worker-generated key with no browser,
# login session or user-supplied configuration, including after migration.
check_indexer_api(){
 runuser -u cloudflix -- python3 - "$STATE" <<'PY'
import json, sys
from pathlib import Path
from urllib.request import Request, urlopen
state = Path(sys.argv[1])
assert json.loads((state / 'status.json').read_text())['enabled']
key = (state / 'api-key').read_text().strip()
def api(path):
 request = Request('http://127.0.0.1:19696/api/v1/' + path, headers={'X-Api-Key': key})
 with urlopen(request, timeout=30) as response:
  assert response.status == 200
  return json.load(response)
assert api('indexer') == []
assert any(row.get('name') == 'Generic Torznab' for row in api('indexer/schema'))
PY
}
trap 'systemctl stop cloudflix-prowlarr.service' EXIT
bash "$SOURCE/setup-web-updater.sh"
[[ ! -e /tmp/packages && ! -d "$BIN" && ! -d "$PROFILE" ]]
[[ -e /etc/systemd/system/cloudflix-prowlarr.path ]]
if request other;then exit 1;fi
ln -s /etc/hosts /var/lib/cloudflix/prowlarr.request
if "$worker";then exit 1;fi
[[ ! -e /tmp/packages && ! -e /var/lib/cloudflix/prowlarr.request ]]
if flock "$STATE/lock" bash "$SOURCE/uninstall.sh";then exit 1;fi
[[ -e "$UNIT" && -x "$worker" ]]
touch /tmp/bad-digest
if request enable;then exit 1;fi
grep -q '"state":"error"' "$STATE/status.json"
[[ ! -d "$BIN" ]]
rm /tmp/bad-digest
echo 'PASS: opt-in, request validation and bad checksum rejection'
request enable
grep -q '"enabled":true' "$STATE/status.json"
grep -q '"state":"success"' "$STATE/status.json"
[[ "$(stat -c '%U:%G:%a' "$STATE/api-key")" == root:cloudflix:640 ]]
runuser -u cloudflix -- test -r "$STATE/api-key"
if runuser -u cloudflix-prowlarr -- test -w "$STATE";then exit 1;fi
if runuser -u cloudflix -- test -r "$PROFILE";then exit 1;fi
if runuser -u cloudflix -- test -w "$STATE/status.json";then exit 1;fi
if runuser -u cloudflix -- test -w "$STATE/api-key";then exit 1;fi
[[ "$(ss -H -ltn '( sport = :19696 )' | awk '{print $4}')" == 127.0.0.1:19696 ]]
[[ "$("$REAL_CURL" --noproxy '*' -s -o /dev/null -w '%{http_code}' http://127.0.0.1:19696/api/v1/indexer)" == 401 ]]
echo 'PASS: real loopback Prowlarr, health and key permissions'
check_indexer_api
echo 'PASS: Cloudflix can discover indexers before Prowlarr UI login'
touch "$PROFILE/preserved"
key="$(<"$STATE/api-key")"
bash "$SOURCE/setup-web-updater.sh"
[[ "$(cat "$STATE/api-key")" == "$key" && -e "$PROFILE/preserved" ]]
check_indexer_api
echo 'PASS: refreshing installed helpers preserves active source management'
request disable
grep -q '"enabled":false' "$STATE/status.json"
[[ ! -s /tmp/pr-pid ]]
request enable
request update
[[ "$(wc -l < /tmp/packages)" == 2 && "$(cat "$STATE/api-key")" == "$key" && -e "$PROFILE/preserved" ]]
echo 'PASS: disable, cached enable, idempotent update'
echo 1.0 > "$BIN/.cloudflix-version"
touch /tmp/fail-once
if request update;then exit 1;fi
[[ "$(< "$BIN/.cloudflix-version")" == 1.0 && -f "$PROFILE/preserved" ]]
systemctl is-active --quiet cloudflix-prowlarr.service
request update
grep -q '"state":"success"' "$STATE/status.json"
[[ -f "$PROFILE/preserved" && "$(< "$BIN/.cloudflix-version")" != 1.0 ]]
check_indexer_api
echo 'PASS: failed upgrade rollback and successful replacement'
CLOUDFLIX_KEEP_DATA=1 bash "$SOURCE/uninstall.sh"
[[ -f "$PROFILE/preserved" && ! -e "$BIN" && ! -e "$UNIT" ]]
touch /etc/systemd/system/cloudflix.service
CLOUDFLIX_PROWLARR=1 bash "$SOURCE/setup-web-updater.sh"
[[ -f "$PROFILE/preserved" && "$(cat "$STATE/api-key")" == "$key" ]]
check_indexer_api
bash "$SOURCE/uninstall.sh"
[[ ! -d "$PROFILE" && ! -d "$STATE" && ! -e "$UNIT" && ! -d "$BIN" ]]
echo 'PASS: retained profile, installer opt-in, full uninstall'
