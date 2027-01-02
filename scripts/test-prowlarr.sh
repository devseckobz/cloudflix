#!/usr/bin/env bash
# Non-root fixture. Run only a relocated copy of the cleanup function against
# stand-in files and a mock service manager. No archive or network is needed.
set -euo pipefail
[[ $EUID != 0 ]] || exit 1
repo="$(cd -- "$(dirname "$0")/.." && pwd)"
setup="$repo/installer/setup-web-updater.sh"
base="$(mktemp -d)"
trap 'rm -rf -- "$base"' EXIT
export HELPERS="$base/helpers" UNITS="$base/units" STATE="$base/state" EVENTS="$base/events"
mkdir -p "$HELPERS" "$UNITS" "$base/mock"
export PATH="$base/mock:$PATH"
cat > "$base/mock/systemctl" <<'MOCK'
#!/usr/bin/env bash
set -eu
if [[ $1 == show ]];then
 case "$4" in
  FragmentPath) echo "$UNITS/$2";;
  DropInPaths) echo "${OVERRIDE:-}";;
  *) exit 98;;
 esac
 exit 0
fi
echo "$*" >> "$EVENTS"
if [[ "${FAIL_STOP:-0}" == 1 && "$*" == 'disable --now cloudflix-prowlarr.service' ]];then exit 1;fi
MOCK
chmod 0755 "$base/mock/systemctl"
# Keep the unprivileged migration and privileged cleanup pins in sync.
pins=0
while read -r digest;do
 grep -Fq "$digest" "$repo/cmd/cloudflix/retire_prowlarr.go"
 ((pins+=1))
done < <(grep -Eo 'expected=[0-9a-f]{64}' "$setup" | cut -d= -f2)
[[ $pins == 4 ]]
fixture_sha="$(printf 'owned\n'|sha256sum|cut -d' ' -f1)"
sed -n '/^retire_legacy_search(){/,$p' "$setup" |sed -E \
 -e 's@state=/var/lib/cloudflix-prowlarr@state="$STATE"@' \
 -e "s/ == 0:750/ == $EUID:750/;s/ == 0 \]\]/ == $EUID ]]/" \
 -e "s/expected=[a-f0-9]{64}/expected=$fixture_sha/g" > "$base/retire.sh"
if grep -Eq '/(usr/local|etc/|var/lib|opt/)' "$base/retire.sh";then exit 1;fi
run(){ bash -eu -o pipefail "$base/retire.sh"; }
reject(){ if run 2>/dev/null;then echo 'Unexpected cleanup of unknown installation';exit 1;fi; }
echo independent > "$UNITS/prowlarr.service"
run
[[ ! -e "$EVENTS" && ! -e "$STATE" ]]
echo 'PASS: fresh install and independent service untouched'
mkdir -m 0750 "$STATE"
touch "$STATE/lock"
echo saved > "$STATE/api-key"
echo profile > "$base/profile"
worker="$HELPERS/prowlarr-worker.sh"
service="$UNITS/cloudflix-prowlarr.service"
watch="$UNITS/cloudflix-prowlarr.path"
task="$UNITS/cloudflix-prowlarr-worker.service"
for file in "$worker" "$service" "$watch" "$task";do echo owned > "$file";done
echo changed > "$service"
reject
rm -- "$service"
ln -s "$UNITS/prowlarr.service" "$service"
reject
rm -- "$service"
echo owned > "$service"
OVERRIDE=dropin reject
[[ ! -e "$EVENTS" && -e "$worker" && -e "$watch" ]]
echo 'PASS: modified files, symlinks and overrides are skipped'
FAIL_STOP=1 reject
[[ -e "$worker" && -e "$watch" && -e "$task" && -e "$service" ]]
echo 'PASS: failed service stop preserves recovery files'
: > "$EVENTS"
run
run
[[ ! -e "$worker" && ! -e "$watch" && ! -e "$task" && ! -e "$service" ]]
[[ "$(<"$UNITS/prowlarr.service")" == independent && "$(<"$STATE/api-key")" == saved && "$(<"$base/profile")" == profile ]]
diff -u - "$EVENTS" <<'EXPECTED'
disable --now cloudflix-prowlarr.path
stop cloudflix-prowlarr-worker.service
disable --now cloudflix-prowlarr.service
daemon-reload
EXPECTED
echo 'PASS: legacy search retired once, existing profile and independent service retained'
