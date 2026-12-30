#!/usr/bin/env bash
# Test only a rewritten updater with fixture paths and mock privileged commands.
set -euo pipefail
[[ "$EUID" != 0 ]] || { echo 'Run this fixture as a non-root user.' >&2; exit 1; }
repo="$(cd -- "$(dirname -- "$0")/.." && pwd)"
work="$(mktemp -d)"
trap '[[ "$work" == /* && -d "$work/mock" ]] && rm -rf -- "$work"' EXIT
mkdir -- "$work/mock" "$work/release"
# Replace all host write targets and test the PIN prompt through fixture stdin.
# Require the rewrites to succeed before a mock updater can run.
sed \
 -e 's@^BIN=.*@BIN="$FIXTURE/bin/cloudflix"@' \
 -e 's@^SERVICE=.*@SERVICE="$FIXTURE/cloudflix.service"@' \
 -e 's@^CONFIG=.*@CONFIG="$FIXTURE/cloudflix.env"@' \
 -e 's@^DATA=.*@DATA="$FIXTURE/data"@' \
 -e 's@^\[\[ "\$EUID" -eq 0 \]\].*@[[ "$EUID" != 0 ]] || exit 99@' \
 -e 's@^exec 9>.*@exec 9>"$FIXTURE/update.lock"@' \
 -e 's@^work=.*@work="$(mktemp -d "$FIXTURE/tmp/cloudflix-update.XXXXXXXX")"@' \
 -e 's@^ *\[\[ -r /dev/tty .*@  :@' \
 -e 's@ </dev/tty@@g' -e 's@>/dev/tty@>\&2@g' \
 "$repo/installer/update.sh" > "$work/update.sh"
if grep -Eq '/(usr/local|etc/|var/lib|var/backups|run/|dev/tty)' "$work/update.sh";then
 echo 'An updater host path escaped the fixture rewrite.' >&2
 exit 1
fi

cat > "$work/mock/systemctl" <<'MOCK'
#!/usr/bin/env bash
set -eu
printf '%s\n' "$1" >> "$FIXTURE/events"
case "$1" in
 show)
  [[ "$2 $3 $5" == 'cloudflix.service -p --value' ]]
  case "$4" in
   FragmentPath)
    if [[ "$SCENARIO" == fragment ]];then echo "$FIXTURE/other.service";else echo "$FIXTURE/cloudflix.service";fi;;
   DropInPaths)
    if [[ "$SCENARIO" == dropin ]];then echo "$FIXTURE/override.conf";fi;;
   ActiveState) cat "$FIXTURE/state";;
   MainPID) echo 123;;
   *) exit 99;;
  esac;;
 stop)
  [[ "$SCENARIO" != stop ]] || exit 1
  if [[ "$SCENARIO" == rollback-stop && -f "$FIXTURE/candidate-started" ]];then exit 1;fi
  echo inactive > "$FIXTURE/state";;
 daemon-reload)
  if [[ "$SCENARIO" == reload && ! -f "$FIXTURE/reload-failed" ]];then
   touch "$FIXTURE/reload-failed"
   exit 1
  fi;;
 start)
  if ! cmp -s "$FIXTURE/bin/cloudflix" "$FIXTURE/previous-bin";then
   touch "$FIXTURE/candidate-started"
   sqlite3 "$FIXTURE/data/cloudflix.db" 'CREATE TABLE candidate_started (id INTEGER);'
   if [[ "$SCENARIO" == start ]];then exit 1;fi
  fi
  echo active > "$FIXTURE/state";;
 is-active)
  [[ "$(<"$FIXTURE/state")" == active ]]
  [[ "$SCENARIO" != inactive-health ]] || cmp -s "$FIXTURE/bin/cloudflix" "$FIXTURE/previous-bin";;
 *) exit 99;;
esac
MOCK
cat > "$work/mock/runuser" <<'MOCK'
#!/usr/bin/env bash
set -eu
[[ "$1 $2 $3" == '-u cloudflix --' ]]
shift 3
printf 'runuser %s\n' "$1" >> "$FIXTURE/events"
[[ "$(<"$FIXTURE/state")" == inactive ]]
exec "$@"
MOCK
cat > "$work/mock/curl" <<'MOCK'
#!/usr/bin/env bash
set -eu
direct=0
while (($#));do
 case "$1" in
  --noproxy) [[ "$2" == '*' ]]; direct=1; shift;;
  https://github.com/*) cp -- "$RELEASE/${1##*/}" "$3"; exit;;
  http://*/api/health)
   [[ "$direct" == 1 && "$(<"$FIXTURE/state")" == active ]]
   if cmp -s "$FIXTURE/bin/cloudflix" "$FIXTURE/previous-bin";then
    [[ "$1" == http://127.0.0.1:3000/api/health && "$SCENARIO" != rollback-health ]] || exit 1
   else
    case "$SCENARIO:$1" in
     ipv4-wildcard:http://127.0.0.1:8080/api/health|ipv6-wildcard:'http://[::1]:8081/api/health'|success:http://127.0.0.1:80/api/health|foreign-health:http://127.0.0.1:80/api/health) ;;
     *) echo '<html>not Cloudflix</html>'; exit 0;;
    esac
   fi
   echo '{"status":"ok","version":"v1.2.3"}'
   exit 0;;
 esac
 shift
done
exit 1
MOCK
cat > "$work/mock/ss" <<'MOCK'
#!/usr/bin/env bash
if [[ "$*" == *':80 )' && "$SCENARIO" =~ ^(occupied|ipv4-wildcard|ipv6-wildcard)$ ]];then
 echo 'LISTEN 0 128 0.0.0.0:80 0.0.0.0:* users:(("nginx",pid=999,fd=3))'
 exit 0
fi
if [[ "$(<"$FIXTURE/state")" != active ]];then exit 0;fi
if cmp -s "$FIXTURE/bin/cloudflix" "$FIXTURE/previous-bin";then
 [[ "$*" == *':3000 )' ]] || exit 0
else
 case "$SCENARIO" in
  ipv4-wildcard) [[ "$*" == *':8080 )' ]] || exit 0;;
  ipv6-wildcard) [[ "$*" == *':8081 )' ]] || exit 0;;
  *) [[ "$*" == *':80 )' ]] || exit 0;;
 esac
 if [[ "$SCENARIO" == foreign-health ]];then
  echo 'LISTEN 0 128 0.0.0.0:80 0.0.0.0:* users:(("other",pid=1234,fd=3))'
  exit 0
 fi
fi
echo 'LISTEN 0 128 0.0.0.0:* 0.0.0.0:* users:(("cloudflix",pid=123,fd=3))'
MOCK
cat > "$work/mock/sleep" <<'MOCK'
#!/usr/bin/env bash
if [[ "$SCENARIO" == signal ]];then kill -TERM "$PPID";fi
MOCK
cat > "$work/release/cloudflix" <<'MOCK'
#!/usr/bin/env bash
set -eu
printf 'pin %s\n' "$2" >> "$FIXTURE/events"
db="$CLOUDFLIX_DATA_DIR/cloudflix.db"
case "$2" in
 status)
  sqlite3 "$db" 'ALTER TABLE users ADD COLUMN pin_enabled INTEGER NOT NULL DEFAULT 0; CREATE TABLE pin_attempts (id INTEGER);'
  [[ "$SCENARIO" != status ]] || exit 1
  exit 3;;
 set)
  read -r pin
  [[ "$pin" == 123456 ]]
  sqlite3 "$db" "UPDATE users SET password_hash='new-pin-hash', pin_enabled=1; DELETE FROM sessions;"
  [[ "$SCENARIO" != pin-set ]] || exit 1;;
 *) exit 99;;
esac
MOCK
cat > "$work/mock/uname" <<'MOCK'
#!/bin/bash
if [[ "$1" == -m ]];then echo "${FIXTURE_ARCH:-x86_64}";else /usr/bin/uname "$@";fi
MOCK
chmod +x "$work/mock/"* "$work/release/cloudflix"
asset="cloudflix-linux-amd64.tar.gz"
(cd "$work/release" && tar -czf "$asset" cloudflix && sha256sum "$asset" > "$asset.sha256")

fixture(){
 FIXTURE="$work/$1"
 mkdir -p "$FIXTURE/"{bin,data,tmp}
 printf '#!/bin/sh\nexit 0\n' > "$FIXTURE/bin/cloudflix"
 chmod 0751 "$FIXTURE/bin/cloudflix"
 printf '[Service]\nEnvironmentFile=%s/cloudflix.env\nExecStart=%s/bin/cloudflix\nNoNewPrivileges=true\n' "$FIXTURE" "$FIXTURE" > "$FIXTURE/cloudflix.service"
 local bind=127.0.0.1:3000
 case "$1" in
  ipv4-wildcard) bind=:8080;;
  ipv6-wildcard) bind='[::]:8081';;
 esac
 printf 'CLOUDFLIX_DATA_DIR=%s/data\nCLOUDFLIX_LISTEN=%s\nTMDB_API_KEY=secret-literal\n' "$FIXTURE" "$bind" > "$FIXTURE/cloudflix.env"
 if [[ "$1" == invalid ]];then printf 'CLOUDFLIX_LISTEN=localhost:70000\n' >> "$FIXTURE/cloudflix.env";fi
 echo "${2:-active}" > "$FIXTURE/state"
 cp -p "$FIXTURE/bin/cloudflix" "$FIXTURE/previous-bin"
 cp -p "$FIXTURE/cloudflix.env" "$FIXTURE/previous-config"
 cp -p "$FIXTURE/cloudflix.service" "$FIXTURE/previous-unit"
 # Leave committed legacy credentials and session in the WAL only, as can
 # happen when systemd stops a process without closing SQLite gracefully.
 python3 - "$FIXTURE/data/cloudflix.db" <<'PY'
import os, sqlite3, sys
with sqlite3.connect(sys.argv[1]) as db:
    db.executescript("CREATE TABLE users (id INTEGER PRIMARY KEY, password_hash TEXT);"
                     "INSERT INTO users VALUES (1, 'old-checkpoint');"
                     "CREATE TABLE sessions (id TEXT);"
                     "CREATE TABLE settings (value TEXT); INSERT INTO settings VALUES ('saved');")
    db.execute("PRAGMA journal_mode=WAL")
    db.execute("UPDATE users SET password_hash='legacy-wal-password'")
    db.execute("INSERT INTO sessions VALUES ('legacy-wal-session')")
    db.commit()
    os._exit(0)
PY
 chmod 0640 "$FIXTURE/data/cloudflix.db" "$FIXTURE/data/cloudflix.db-wal"
 cp -p "$FIXTURE/data/cloudflix.db" "$FIXTURE/previous-db"
 cp -p "$FIXTURE/data/cloudflix.db-wal" "$FIXTURE/previous-wal"
}

run_update(){
 local scenario="$1" noninteractive="${2:-0}"
 printf '123456\n123456\n' | env FIXTURE="$FIXTURE" SCENARIO="$scenario" RELEASE="$work/release" \
  PATH="$work/mock:$PATH" CLOUDFLIX_NONINTERACTIVE="$noninteractive" \
  bash "$work/update.sh" > "$FIXTURE/output" 2>&1
}

assert_restored(){
 cmp "$FIXTURE/previous-bin" "$FIXTURE/bin/cloudflix"
 cmp "$FIXTURE/previous-config" "$FIXTURE/cloudflix.env"
 cmp "$FIXTURE/previous-unit" "$FIXTURE/cloudflix.service"
 cmp "$FIXTURE/previous-db" "$FIXTURE/data/cloudflix.db"
 cmp "$FIXTURE/previous-wal" "$FIXTURE/data/cloudflix.db-wal"
 [[ "$(stat -c %a "$FIXTURE/bin/cloudflix")" == 751 ]]
 [[ "$(stat -c %a "$FIXTURE/data/cloudflix.db")" == 640 ]]
 [[ ! -e "$FIXTURE/bin/cloudflix.new" ]]
 [[ "$(sqlite3 "$FIXTURE/data/cloudflix.db" 'SELECT password_hash FROM users; SELECT id FROM sessions; SELECT value FROM settings;')" == $'legacy-wal-password\nlegacy-wal-session\nsaved' ]]
}

fixture unsupported-architecture
if FIXTURE_ARCH=aarch64 run_update unsupported-architecture;then exit 1;fi
grep -Fq 'require a Linux amd64' "$FIXTURE/output"
assert_restored
echo 'PASS: unsupported architecture leaves the installation unchanged'

# A valid checksum for another file cannot certify the candidate archive.
fixture wrong-checksum
mv "$work/release/$asset.sha256" "$work/release/expected"
sha256sum "$work/release/cloudflix" > "$work/release/$asset.sha256"
if run_update wrong-checksum;then exit 1;fi
grep -Fq 'Checksum mismatch' "$FIXTURE/output"
[[ ! -e "$FIXTURE/events" ]]
assert_restored
mv "$work/release/expected" "$work/release/$asset.sha256"
echo 'PASS: wrong-checksum'

for scenario in invalid fragment dropin stop status pin-set reload start health foreign-health inactive-health signal noninteractive inactive;do
 before=active noninteractive=0
 if [[ "$scenario" == inactive ]];then before=inactive;fi
 if [[ "$scenario" == noninteractive ]];then noninteractive=1;fi
 fixture "$scenario" "$before"
 if run_update "$scenario" "$noninteractive";then
  echo "Expected update to fail: $scenario" >&2
  exit 1
 fi
 if [[ "$scenario" == invalid ]];then
  grep -Fq 'Invalid configured listen port' "$FIXTURE/output"
  [[ ! -e "$FIXTURE/events" ]]
 elif [[ "$scenario" == fragment || "$scenario" == dropin ]];then
  grep -Fq 'Nonstandard effective Cloudflix systemd unit or drop-ins' "$FIXTURE/output"
  [[ "$(<"$FIXTURE/events")" == $'show\nshow' ]]
 elif [[ "$scenario" == stop ]];then
  [[ "$(<"$FIXTURE/events")" == $'show\nshow\nshow\nstop\nstart\nis-active\nshow' ]]
 else
  grep -Fq 'Rollback completed' "$FIXTURE/output"
  grep -Fxq 'pin status' "$FIXTURE/events"
  if [[ "$scenario" == reload || "$scenario" == start || "$scenario" == health || "$scenario" == signal ]];then
   grep -Fxq 'pin set' "$FIXTURE/events"
  fi
 fi
 [[ "$(<"$FIXTURE/state")" == "$before" ]]
 assert_restored
 echo "PASS: $scenario"
done

fixture rollback-stop
if run_update rollback-stop;then exit 1;fi
grep -Fq 'Rollback failed; recovery files retained in' "$FIXTURE/output"
[[ "$(<"$FIXTURE/state")" == active ]]
recovery=("$FIXTURE"/tmp/*/sqlite.previous.tar)
[[ "${#recovery[@]}" == 1 && -f "${recovery[0]}" ]]
[[ "$(tar -tf "${recovery[0]}")" == $'cloudflix.db\ncloudflix.db-wal' ]]

echo 'PASS: rollback stop failure preserves recovery files'

fixture rollback-health
if run_update rollback-health;then exit 1;fi
grep -Fq 'The restored service did not become healthy' "$FIXTURE/output"
grep -Fq 'Rollback failed; recovery files retained in' "$FIXTURE/output"
recovery=("$FIXTURE"/tmp/*/sqlite.previous.tar)
[[ "${#recovery[@]}" == 1 && -f "${recovery[0]}" ]]
assert_restored
echo 'PASS: old service fails readiness; recovery files retained'
fixture success
if ! run_update success;then
 printf '%s\n' "$(<"$FIXTURE/output")" >&2
 exit 1
fi
cmp "$work/release/cloudflix" "$FIXTURE/bin/cloudflix"
grep -Fxq 'AmbientCapabilities=CAP_NET_BIND_SERVICE' "$FIXTURE/cloudflix.service"
grep -Fxq 'CLOUDFLIX_LISTEN=0.0.0.0:80' "$FIXTURE/cloudflix.env"
grep -Fxq 'TMDB_API_KEY=secret-literal' "$FIXTURE/cloudflix.env"
[[ "$(sqlite3 "$FIXTURE/data/cloudflix.db" 'SELECT password_hash, pin_enabled FROM users; SELECT count(*) FROM sessions; SELECT value FROM settings;')" == $'new-pin-hash|1\n0\nsaved' ]]
[[ "$(<"$FIXTURE/state")" == active ]]
grep -Fq 'Update completed' "$FIXTURE/output"
echo 'PASS: success'

fixture occupied
if run_update occupied;then exit 1;fi
grep -Fq 'TCP port 80 is used by another process' "$FIXTURE/output"
if grep -Fxq stop "$FIXTURE/events";then
 echo 'Updater stopped Cloudflix despite the occupied target port.' >&2
 exit 1
fi
assert_restored
echo 'PASS: occupied target port rejected before service stop'

for scenario in ipv4-wildcard ipv6-wildcard;do
 fixture "$scenario"
 if ! run_update "$scenario";then
  printf '%s\n' "$(<"$FIXTURE/output")" >&2
  exit 1
 fi
 cmp "$FIXTURE/previous-config" "$FIXTURE/cloudflix.env"
 grep -Fq 'Update completed' "$FIXTURE/output"
 echo "PASS: $scenario with unrelated port-80 listener"
done

# Exercise the public PIN reset helper while the updater holds its lock.
fixture pin-reset-locked
sed \
 -e 's@^\[\[ "\$EUID" -eq 0 \]\].*@[[ "$EUID" != 0 ]] || exit 99@' \
 -e 's@^\[\[ -r /dev/tty .*@:@' \
 -e 's@ < /dev/tty@@g' -e 's@> /dev/tty@>\&2@g' \
 -e 's@/usr/local/bin/cloudflix@"$FIXTURE/bin/cloudflix"@g' \
 -e 's@/var/lib/cloudflix@"$FIXTURE/data"@g' \
 -e 's@^exec 9>.*@exec 9>"$FIXTURE/update.lock"@' \
 "$repo/installer/pin.sh" > "$work/pin.sh"
if grep -Eq '/(usr/local|etc/|var/lib|var/backups|run/|dev/tty)' "$work/pin.sh";then
 echo 'A PIN reset host path escaped the fixture rewrite.' >&2
 exit 1
fi
(
 exec 8>"$FIXTURE/update.lock"
 flock -n 8
 if printf '123456\n123456\n' | FIXTURE="$FIXTURE" PATH="$work/mock:$PATH" bash "$work/pin.sh" > "$FIXTURE/output" 2>&1;then
  echo 'PIN reset ran during an update.' >&2
  exit 1
 fi
)
grep -Fq 'Another Cloudflix update or PIN reset is in progress' "$FIXTURE/output"
[[ ! -e "$FIXTURE/events" ]]
assert_restored
echo 'PASS: PIN reset cannot modify the database during an update'
