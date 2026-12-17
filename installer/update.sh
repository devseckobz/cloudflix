#!/usr/bin/env bash
set -Eeuo pipefail
umask 077

REPO="devseckobz/cloudflix"
BIN="/usr/local/bin/cloudflix"
SERVICE="/etc/systemd/system/cloudflix.service"
CONFIG="/etc/cloudflix/cloudflix.env"
DATA="/var/lib/cloudflix"
VERSION="${CLOUDFLIX_VERSION:-latest}"

die(){ printf '[cloudflix update] ERROR: %s\n' "$*" >&2; exit 1; }
info(){ printf '[cloudflix update] %s\n' "$*"; }

# Display the VPS's actual IP after setup (advisory only; never changes routing).
valid_ipv4(){
 local addr="$1" a b c d extra n
 [[ "$addr" =~ ^[0-9]+[.][0-9]+[.][0-9]+[.][0-9]+$ ]] || return 1
 IFS=. read -r a b c d extra <<< "$addr"
 for n in "$a" "$b" "$c" "$d";do
   (("${#n}" <= 3 && 10#$n <= 255)) || return 1
 done
}
detect_vps_ip(){
 local remote="" local_ip="" candidate=""
 if command -v curl >/dev/null 2>&1;then
   remote="$(curl -4fsS --connect-timeout 3 --max-time 6 https://api.ipify.org 2>/dev/null || true)"
 elif command -v wget >/dev/null 2>&1;then
   remote="$(wget -4 -q -T 6 -O - https://api.ipify.org 2>/dev/null || true)"
 fi
 if valid_ipv4 "$remote";then
   printf '%s' "$remote"
   return 0
 fi
 if command -v ip >/dev/null 2>&1;then
   candidate="$(ip -4 route get 1.1.1.1 2>/dev/null || true)"
   if [[ "$candidate" =~ [[:space:]]src[[:space:]]([0-9.]+) ]];then
      local_ip="${BASH_REMATCH[1]}"
   fi
 fi
 if ! valid_ipv4 "$local_ip" && command -v hostname >/dev/null 2>&1;then
   local_ip="$(hostname -I 2>/dev/null | awk '{print $1}' || true)"
 fi
 if valid_ipv4 "$local_ip";then
   printf '%s' "$local_ip"
   return 0
 fi
 return 1
}
print_access_url(){
 local address=""
 address="$(detect_vps_ip)" || address=""
 if [[ -n "$address" ]];then
   info "Open http://$address and sign in with your 6-digit PIN."
 else
   info "Could not detect the VPS IP; check 'ip -4 addr' or your VPS provider dashboard."
 fi
}

[[ "$EUID" -eq 0 ]] || die "Run with sudo."
[[ -f "$SERVICE" && ! -L "$SERVICE" && -x "$BIN" && ! -L "$BIN" ]] || die "Cloudflix is not installed in the expected locations."
[[ -f "$CONFIG" && ! -L "$CONFIG" ]] || die "Cloudflix configuration file is missing or a symlink."
[[ "$(uname -s)" == "Linux" ]] || die "Linux is required."
case "$(uname -m)" in
 x86_64|amd64) ARCH=amd64;;
 aarch64|arm64) ARCH=arm64;;
 *) die "Unsupported architecture. Only linux/amd64 and linux/arm64 are available.";;
esac
[[ "$VERSION" == "latest" || "$VERSION" =~ ^v[0-9]+\.[0-9]+\.[0-9]+([-.][a-zA-Z0-9.]+)?$ ]] || die "Invalid version."
for command_name in ss sha256sum tar systemctl runuser flock;do
 command -v "$command_name" >/dev/null || die "Required command not found: $command_name"
done
command -v curl >/dev/null || command -v wget >/dev/null || die "curl or wget is required."
# Root-owned lock path prevents overlapping shell and Settings updates.
exec 9>/run/cloudflix-update.lock
flock -n 9 || die "Another Cloudflix update is already running."

# Port 80 must not be owned by unrelated software. During an update, the
# existing Cloudflix service itself is allowed to occupy this port.
verify_port80(){
 local listeners mainpid line pid allpids foreign
 listeners="$(ss -H -ltnp '( sport = :80 )')" || die "Could not inspect TCP port 80."
 [[ -n "$listeners" ]] || return 0
 mainpid="$(systemctl show cloudflix.service -p MainPID --value)" || die "Cannot identify Cloudflix PID."
 foreign=0
 while IFS= read -r line;do
   [[ -z "$line" ]] && continue
   allpids="$(grep -oE 'pid=[0-9]+' <<< "$line" || true)"
   if [[ -z "$allpids" || ! "$mainpid" =~ ^[0-9]+$ || "$mainpid" == 0 ]];then
     foreign=1
     continue
   fi
   while IFS= read -r pid;do
     [[ "${pid#pid=}" == "$mainpid" ]] || foreign=1
   done <<< "$allpids"
 done <<< "$listeners"
 if [[ "$foreign" == 1 ]];then
   printf '\n[cloudflix update] TCP port 80 is used by another process:\n%s\n\n' "$listeners" >&2
   die "Stop or reconfigure that service first. Nothing was updated."
 fi
}

fetch(){
 if command -v curl >/dev/null;then
   curl --proto '=https' -fL --connect-timeout 15 --max-time 300 --retry 3 --silent --show-error "$1" -o "$2"
 else
   wget -q --timeout=30 --tries=3 -O "$2" "$1"
 fi
}
parse_listen(){
 local listen="$1" port
 [[ "$listen" == *:* ]] || die "Invalid configured listen address."
 port="${listen##*:}"
 [[ "$port" =~ ^[0-9]{1,5}$ ]] && ((10#$port>0 && 10#$port<=65535)) || die "Invalid configured listen port."
 health_port=$((10#$port))
 health_host="${listen%:*}"
 case "$health_host" in
  ''|0.0.0.0) health_host=127.0.0.1;;
  '[::]') health_host='[::1]';;
 esac
}

check_health(){
 local host="$1" port="$2" response pid listeners url
 url="http://$host:$port/api/health"
 # A Type=simple unit can be active before it starts listening. Require
 # Cloudflix's own process to own a listener on the port we are probing.
 systemctl is-active --quiet cloudflix.service || return 1
 pid="$(systemctl show cloudflix.service -p MainPID --value)" || return 1
 [[ "$pid" =~ ^[1-9][0-9]*$ ]] || return 1
 listeners="$(ss -H -ltnp "( sport = :$port )")" || return 1
 grep -Eq "(^|[^[:alnum:]_])pid=$pid([,)]|$)" <<< "$listeners" || return 1
 local health_json='^[[:space:]]*\{[[:space:]]*"status"[[:space:]]*:[[:space:]]*"ok"[[:space:]]*,[[:space:]]*"version"[[:space:]]*:[[:space:]]*"[^"[:cntrl:]]+"[[:space:]]*\}[[:space:]]*$'
 if command -v curl >/dev/null;then
   response="$(curl --noproxy '*' -fsS --max-time 2 "$url" 2>/dev/null)" || return 1
 else
   response="$(timeout 2 wget --no-proxy -q --tries=1 -O - "$url")" || return 1
 fi
 [[ "$response" =~ $health_json ]]
}

wait_for_health(){
 local i
 for ((i=0;i<20;i++));do
   if check_health "$@";then return 0;fi
   sleep 1
 done
 return 1
}

# Keep failed recovery data outside systemd's private temporary directory.
work="$(mktemp -d /var/backups/cloudflix-update.XXXXXXXX)"
candidate_staged=0
service_touched=0
database_touched=0
files_touched=0
candidate_started=0
sqlite_files=(cloudflix.db cloudflix.db-wal cloudflix.db-journal)

rollback(){
 local failed=0
 info "Rolling back the update."
 # Never put old data underneath a running candidate.
 if [[ "$candidate_started" == 1 ]];then
   systemctl stop cloudflix.service || return 1
 fi
 if [[ "$database_touched" == 1 ]];then
   # SHM holds no durable SQLite data and is rebuilt from the restored WAL.
   # Do not use root to write through paths in the service-owned directory.
   if runuser -u cloudflix -- rm -f -- "$DATA/cloudflix.db" "$DATA/cloudflix.db-wal" "$DATA/cloudflix.db-journal" "$DATA/cloudflix.db-shm";then
     runuser -u cloudflix -- tar -xpf - -C "$DATA" < "$work/sqlite.previous.tar" || failed=1
   else
     failed=1
   fi
 fi
 if [[ "$files_touched" == 1 ]];then
   cp -p -- "$work/cloudflix.previous" "$BIN" || failed=1
   cp -p -- "$work/cloudflix.env.previous" "$CONFIG" || failed=1
   cp -p -- "$work/cloudflix.service.previous" "$SERVICE" || failed=1
   systemctl daemon-reload || failed=1
 fi
 if [[ "$failed" != 0 ]];then return 1;fi
 if [[ "$previous_state" == active ]];then
   systemctl start cloudflix.service || return 1
   if ! wait_for_health "$previous_health_host" "$previous_health_port";then
     printf '[cloudflix update] ERROR: The restored service did not become healthy.\n' >&2
     return 1
   fi
 fi
}

cleanup(){
 local status=$? keep_work=0
 trap '' HUP INT TERM
 if [[ "$service_touched" == 1 ]];then
   if rollback;then
     info "Rollback completed."
   else
     keep_work=1
     printf '[cloudflix update] ERROR: Rollback failed; recovery files retained in %s.\n' "$work" >&2
   fi
   if [[ "$status" == 0 ]];then status=1;fi
 fi
 if [[ "$candidate_staged" == 1 ]];then rm -f -- "$BIN.new" || true;fi
 if [[ "$keep_work" == 0 ]];then rm -rf -- "$work" || true;fi
 exit "$status"
}
trap cleanup EXIT
trap 'exit 129' HUP
trap 'exit 130' INT
trap 'exit 143' TERM
if [[ "$VERSION" == "latest" ]];then
  BASE="https://github.com/$REPO/releases/latest/download"
else
  BASE="https://github.com/$REPO/releases/download/$VERSION"
fi
ASSET="cloudflix-linux-$ARCH.tar.gz"
info "Downloading $ASSET"
fetch "$BASE/$ASSET" "$work/$ASSET" || die "Release download failed."
fetch "$BASE/$ASSET.sha256" "$work/$ASSET.sha256" || die "Release checksum download failed."
actual="$(cd "$work" && sha256sum -- "$ASSET")" || die "Cannot hash release."
[[ "$actual" == "$(<"$work/$ASSET.sha256")" ]] || die "Checksum mismatch. Update aborted."
tar -xzf "$work/$ASSET" -C "$work" cloudflix
[[ -f "$work/cloudflix" ]] || die "Release archive did not contain the Cloudflix binary."
# Plan and validate every file change before taking the service offline.
if ! grep -Fxq "ExecStart=$BIN" "$SERVICE" || ! grep -Fxq "EnvironmentFile=$CONFIG" "$SERVICE";then
  die "Nonstandard Cloudflix systemd unit; refusing automatic modification."
fi
configured_data="$(sed -n -E '/^[[:space:]]*CLOUDFLIX_DATA_DIR[[:space:]]*=/p' "$CONFIG")"
[[ "$configured_data" == "CLOUDFLIX_DATA_DIR=$DATA" && -d "$DATA" && ! -L "$DATA" ]] || die "Nonstandard Cloudflix data directory; refusing automatic modification."
cp -p -- "$BIN" "$work/cloudflix.previous"
cp -p -- "$SERVICE" "$work/cloudflix.service.previous"
cp -p -- "$CONFIG" "$work/cloudflix.env.previous"
cp -p -- "$work/cloudflix.service.previous" "$work/cloudflix.service.next"
cp -p -- "$work/cloudflix.env.previous" "$work/cloudflix.env.next"

# Add just the permission needed for a non-root process to bind port 80.
if ! grep -q '^AmbientCapabilities=CAP_NET_BIND_SERVICE$' "$work/cloudflix.service.next";then
  grep -q '^NoNewPrivileges=true$' "$work/cloudflix.service.next" || die "Unexpected systemd service layout; cannot safely add port-80 capability."
  sed -i '/^NoNewPrivileges=true$/a AmbientCapabilities=CAP_NET_BIND_SERVICE\nCapabilityBoundingSet=CAP_NET_BIND_SERVICE' "$work/cloudflix.service.next"
fi

# Only migrate standard previous defaults. Leave explicitly customized binds
# untouched and retain all other configuration (including environment secrets).
listen="$(sed -n 's/^CLOUDFLIX_LISTEN=//p' "$work/cloudflix.env.next" | tail -n 1)"
[[ -n "$listen" ]] || listen="0.0.0.0:80"
parse_listen "$listen"
previous_health_host="$health_host"
previous_health_port="$health_port"
moved_port=0
if [[ "$listen" == 127.0.0.1:3000 || "$listen" == 0.0.0.0:3000 ]];then
  sed -i -E 's/^CLOUDFLIX_LISTEN=(127[.]0[.]0[.]1|0[.]0[.]0[.]0):3000$/CLOUDFLIX_LISTEN=0.0.0.0:80/' "$work/cloudflix.env.next"
  listen=0.0.0.0:80
  moved_port=1
fi
parse_listen "$listen"

# Drop-ins could point the candidate at a different database than the snapshot.
fragment="$(systemctl show cloudflix.service -p FragmentPath --value)" || die "Could not check the loaded Cloudflix unit."
drop_ins="$(systemctl show cloudflix.service -p DropInPaths --value)" || die "Could not check Cloudflix systemd drop-ins."
[[ "$fragment" == "$SERVICE" && -z "$drop_ins" ]] || die "Nonstandard effective Cloudflix systemd unit or drop-ins; update it manually."

# The root-only work directory is not traversable by the service account.
[[ ! -L "$BIN.new" ]] || die "Unexpected symlink at $BIN.new"
candidate_staged=1
install -m 0755 "$work/cloudflix" "$BIN.new"

if [[ "$health_port" == 80 ]];then verify_port80;fi
previous_state="$(systemctl show cloudflix.service -p ActiveState --value)"
case "$previous_state" in
 active|inactive|failed) ;;
 *) die "Cloudflix service is changing state; retry the update later.";;
esac
service_touched=1
systemctl stop cloudflix.service

# PIN status itself can change the schema. Snapshot before either PIN command
# while the service is stopped; copying the main DB alone can lose WAL commits.
snapshot=()
for state_file in "${sqlite_files[@]}" cloudflix.db-shm;do
  if [[ -e "$DATA/$state_file" || -L "$DATA/$state_file" ]];then
    [[ -f "$DATA/$state_file" && ! -L "$DATA/$state_file" ]] || die "Unexpected SQLite file type: $state_file."
    if [[ "$state_file" != cloudflix.db-shm ]];then snapshot+=("$state_file");fi
  fi
done
runuser -u cloudflix -- tar -cf - -C "$DATA" --hard-dereference --files-from /dev/null -- "${snapshot[@]}" > "$work/sqlite.previous.tar"
database_touched=1

# Older password-based installations are migrated to PIN authentication only
# when needed; do not ask existing PIN users for a new code.
pin_status=0
runuser -u cloudflix -- env CLOUDFLIX_DATA_DIR="$DATA" "$BIN.new" pin status >/dev/null 2>&1 || pin_status=$?
if [[ "$pin_status" == 3 ]];then
  if [[ "${CLOUDFLIX_NONINTERACTIVE:-0}" == 1 ]];then
    die "The existing installation needs a 6-digit PIN. Run update.sh from the VPS terminal first."
  fi
  [[ -r /dev/tty && -w /dev/tty ]] || die "An interactive terminal is required for the six-digit PIN migration."
  info "Your old login must be replaced with a six-digit PIN."
  while true;do
    IFS= read -r -s -p "New Cloudflix PIN (6 digits): " PIN </dev/tty || die "Could not read PIN."
    printf '\n' >/dev/tty
    [[ "$PIN" =~ ^[0-9]{6}$ ]] || { printf 'Exactly six digits required.\n' >/dev/tty;continue; }
    IFS= read -r -s -p "Confirm new PIN: " PIN_CONFIRM </dev/tty || die "Could not confirm PIN."
    printf '\n' >/dev/tty
    if [[ "$PIN" == "$PIN_CONFIRM" ]];then break;fi
    printf 'PINs did not match.\n' >/dev/tty
  done
  printf '%s\n' "$PIN" | runuser -u cloudflix -- env CLOUDFLIX_DATA_DIR="$DATA" "$BIN.new" pin set || die "PIN migration failed."
  unset PIN PIN_CONFIRM
elif [[ "$pin_status" != 0 ]];then
  die "Could not check existing PIN configuration (exit status $pin_status)."
fi

files_touched=1
cp -p -- "$work/cloudflix.service.next" "$SERVICE"
cp -p -- "$work/cloudflix.env.next" "$CONFIG"
mv -f -- "$BIN.new" "$BIN"
systemctl daemon-reload
candidate_started=1
systemctl start cloudflix.service || die "Cloudflix failed to start."
wait_for_health "$health_host" "$health_port" || die "The health check failed."
service_touched=0
if [[ "$moved_port" == 1 ]];then info "Moved Cloudflix from port 3000 to HTTP port 80.";fi
info "Update completed. Movies, PIN and TMDB settings preserved."
# Release binaries carry private, static media tools, including for web updates.

# Use only root-owned helper scripts for browser-triggered updates.
# A setup failure must not roll back an otherwise healthy application.
if [[ "${CLOUDFLIX_NONINTERACTIVE:-0}" != "1" ]];then
 if fetch "https://raw.githubusercontent.com/$REPO/main/installer/setup-web-updater.sh" "$work/setup-web-updater.sh";then
 if ! /bin/bash "$work/setup-web-updater.sh";then
  info "WARNING: Could not enable the Settings updater. The one-line updater still works."
 fi
else
 info "WARNING: Could not fetch the Settings updater service. Retry the one-line updater later."
 fi
fi
print_access_url
info "Allow inbound TCP 80 only from trusted IP addresses where possible."
info "WARNING: HTTP does not encrypt PINs, session cookies or API tokens."
