#!/usr/bin/env bash
# Root-owned bridge. Only fixed local verbs are accepted from Cloudflix.
# The release and its digest come from the same reviewed installer revision.
set -Eeuo pipefail
umask 077
[[ "$EUID" == 0 ]] || exit 1
VERSION=3.2.1.5871
SHA256=70997b717873236879c997141d52d30f767aad8f5c0bdb230559262a7c675593
URL="https://github.com/Prowlarr/Prowlarr/releases/download/v$VERSION/Prowlarr.master.$VERSION.linux-core-x64.tar.gz"
STATE=/var/lib/cloudflix-prowlarr
DATA=/var/lib/cloudflix-prowlarr-data
BIN=/opt/cloudflix-prowlarr
REQUEST=/var/lib/cloudflix/prowlarr.request
ACCOUNT=cloudflix-prowlarr
SERVICE=cloudflix-prowlarr.service
UNITS=/etc/systemd/system
PORT=19696

# The systemd registration is local only. No Prowlarr package, user or
# running process is needed until an administrator opts in.
register(){
 local unit
 for unit in cloudflix-prowlarr.path cloudflix-prowlarr-worker.service "$SERVICE";do
  [[ ! -L "$UNITS/$unit" ]]
 done
 cat > "$UNITS/cloudflix-prowlarr.path" <<'UNIT'
[Unit]
Description=Watch for Cloudflix search service requests
After=cloudflix.service

[Path]
PathExists=/var/lib/cloudflix/prowlarr.request
Unit=cloudflix-prowlarr-worker.service

[Install]
WantedBy=multi-user.target
UNIT
 cat > "$UNITS/cloudflix-prowlarr-worker.service" <<'UNIT'
[Unit]
Description=Manage the optional Cloudflix search service
After=network-online.target
Wants=network-online.target

[Service]
Type=oneshot
User=root
Group=root
ExecStart=/usr/local/libexec/cloudflix/prowlarr-worker.sh
PrivateTmp=true
ProtectHome=true
TimeoutStartSec=900
UNIT
 cat > "$UNITS/$SERVICE" <<'UNIT'
[Unit]
Description=Cloudflix managed Prowlarr
After=network-online.target
Wants=network-online.target

[Service]
User=cloudflix-prowlarr
Group=cloudflix-prowlarr
WorkingDirectory=/var/lib/cloudflix-prowlarr-data
EnvironmentFile=/var/lib/cloudflix-prowlarr/service.env
Environment=PROWLARR__SERVER__BINDADDRESS=127.0.0.1 PROWLARR__SERVER__PORT=19696 PROWLARR__SERVER__ENABLESSL=false
Environment=PROWLARR__AUTH__REQUIRED=Enabled PROWLARR__UPDATE__AUTOMATICALLY=false PROWLARR__LOG__ANALYTICSENABLED=false
Environment=PROWLARR__LOG__LEVEL=info DOTNET_PROCESSOR_COUNT=2 DOTNET_GCHeapHardLimit=0x10000000
ExecStart=/opt/cloudflix-prowlarr/Prowlarr -nobrowser -data=/var/lib/cloudflix-prowlarr-data
Restart=on-failure
RestartSec=10
TimeoutStopSec=45
NoNewPrivileges=true
PrivateTmp=true
ProtectSystem=strict
ProtectHome=true
ReadWritePaths=/var/lib/cloudflix-prowlarr-data
InaccessiblePaths=-/var/lib/cloudflix -/etc/cloudflix
UMask=0077
MemoryHigh=300M
MemoryMax=384M
CPUWeight=30
Nice=5

[Install]
WantedBy=multi-user.target
UNIT
 chmod 0644 "$UNITS/cloudflix-prowlarr.path" "$UNITS/cloudflix-prowlarr-worker.service" "$UNITS/$SERVICE"
 systemctl daemon-reload
 systemctl enable --now cloudflix-prowlarr.path
}

installed(){
 [[ -f "$BIN/.cloudflix-version" && -x "$BIN/Prowlarr" ]]
}
status(){
 local tmp enabled=false version=''
 if installed;then
  version="$(<"$BIN/.cloudflix-version")"
  [[ "$version" =~ ^[0-9.]+$ ]] || version=''
  if systemctl is-enabled --quiet "$SERVICE";then enabled=true;fi
 fi
 tmp="$(mktemp "$STATE/.status.XXXXXXXX")"
 printf '{"state":"%s","enabled":%s,"version":"%s","message":"%s","updatedAt":%s}\n' "$1" "$enabled" "$version" "$2" "$(date +%s)" > "$tmp"
 chgrp cloudflix "$tmp"
 chmod 0640 "$tmp"
 mv -fT "$tmp" "$STATE/status.json"
}

# The app owns the request directory. Move the entry out of that directory
# before inspecting it and never read its contents under root privileges.
read_request(){
 local name="$STATE/.pending"
 [[ -f "$REQUEST" && ! -L "$REQUEST" ]] || { rm -f -- "$REQUEST"; return 1; }
 mv -fT -- "$REQUEST" "$name" || return 1
 if [[ -f "$name" && ! -L "$name" && "$(stat -c %U "$name")" == cloudflix && "$(stat -c %s "$name")" -le 8 ]];then
  verb="$(runuser -u cloudflix -- head -c 9 -- "$name")"
 fi
 rm -f -- "$name"
 [[ "$verb" == enable || "$verb" == disable || "$verb" == update ]]
}

dependencies(){
 local icu='' libs
 local -a packages=()
 command -v curl >/dev/null || packages+=(curl)
 libs="$(ldconfig -p)"
 if [[ "$libs" != *libicuuc.so.* ]];then
  icu="$(apt-cache pkgnames | grep -E '^libicu[0-9]+$' | sort -V | tail -1 || true)"
  if [[ -z "$icu" ]];then
   apt-get -qq update
   icu="$(apt-cache pkgnames | grep -E '^libicu[0-9]+$' | sort -V | tail -1)"
  fi
  [[ "$icu" =~ ^libicu[0-9]+$ ]] || return 1
  packages+=("$icu")
 fi
 if ((${#packages[@]}));then
  DEBIAN_FRONTEND=noninteractive apt-get install -qy --no-install-recommends --no-remove --no-upgrade "${packages[@]}"
 fi
}
account(){
 if ! getent passwd "$ACCOUNT" >/dev/null;then
  [[ ! -e "$DATA" && ! -L "$DATA" ]]
  useradd -r -U -M -d "$DATA" -s /usr/sbin/nologin "$ACCOUNT"
 fi
 [[ "$(getent passwd "$ACCOUNT"|cut -d: -f6-7)" == "$DATA:/usr/sbin/nologin" && "$(id -gn "$ACCOUNT")" == "$ACCOUNT" ]]
 [[ ! -L "$DATA" ]]
 install -d -o "$ACCOUNT" -g "$ACCOUNT" -m 0700 "$DATA"
 if [[ ! -f "$STATE/api-key" ]];then
  tr -d '-' </proc/sys/kernel/random/uuid > "$STATE/.key"
  chgrp cloudflix "$STATE/.key"
  chmod 0640 "$STATE/.key"
  mv -fT "$STATE/.key" "$STATE/api-key"
 fi
 key="$(<"$STATE/api-key")"
 [[ "$key" =~ ^[[:xdigit:]]{32}$ ]]
 printf 'PROWLARR__AUTH__APIKEY=%s\n' "$key" > "$STATE/service.env"
}
fetch_release(){
 curl -q --proto '=https' --proto-redir '=https' --tlsv1.2 -fsSL --connect-timeout 15 --max-time 240 --retry 2 "$URL" -o "$work/package.tgz"
 printf '%s  %s\n' "$SHA256" "$work/package.tgz" | sha256sum -c -
 tar --no-same-owner --no-same-permissions -xzf "$work/package.tgz" -C "$work"
 [[ -x "$work/Prowlarr/Prowlarr" ]]
 chmod -R u+rwX,go+rX,go-w "$work/Prowlarr"
 printf '%s\n' "$VERSION" > "$work/Prowlarr/.cloudflix-version"
}
ready(){
 local pid sockets
 for _ in {1..60};do
  pid="$(systemctl show -p MainPID --value "$SERVICE")"
  sockets="$(runuser -u "$ACCOUNT" -- ss -H -ltnp "( sport = :$PORT )")"
  if [[ "$pid" =~ ^[1-9][0-9]*$ && "$sockets" != *$'\n'* && "$sockets" == *"127.0.0.1:$PORT "* && "$sockets" == *"pid=$pid,"* ]];then
   if printf 'X-Api-Key: %s\n' "$key" | curl -q --noproxy '*' --max-time 3 -fsS -H @- -o /dev/null "http://127.0.0.1:$PORT/api/v1/system/status";then
    return 0
   fi
  fi
  sleep 1
 done
 return 1
}

[[ ! -L "$STATE" && ! -L "$BIN" && ! -L /var/lib/cloudflix ]]
if [[ -e "$STATE" ]];then
 [[ -d "$STATE" && "$(stat -c %u:%a "$STATE")" == 0:750 ]]
fi
install -d -o root -g cloudflix -m 0750 "$STATE"
exec 9>>"$STATE/lock"
flock -w 15 9
verb=''
case "${1:-}" in
 --setup)
  if [[ ! -f "$UNITS/cloudflix-prowlarr.path" ]];then
   rm -f -- "$REQUEST"
   status success "Managed Prowlarr is off."
  fi
  register
  exit 0;;
 --enable) verb=enable;;
 '') [[ -e "$REQUEST" || -L "$REQUEST" ]] || exit 0
  read_request || { status error "Invalid management request."; exit 1; };;
 *) exit 1;;
esac

work=''
backup=''
replaced=0
stopped=0
starting=0
previously_enabled=0
failure='Prowlarr setup failed. Check the search service log.'
finish(){
 local result=$?
 trap - EXIT
 set +e
 if ((result!=0));then
  if ((starting && (replaced || !previously_enabled)));then systemctl stop "$SERVICE";fi
  if ((replaced));then
   if [[ -d "$BIN" ]];then mv -T "$BIN" "$work/failed";fi
   if [[ -d "$work/previous" ]];then mv -T "$work/previous" "$BIN" || work='';fi
  fi
  if [[ -n "$backup" && -d "$backup/data" ]];then
   if [[ -d "$DATA" ]];then mv -T "$DATA" "$backup/failed";fi
   mv -T "$backup/data" "$DATA" || backup=''
  fi
  if ((stopped && previously_enabled));then
   systemctl enable --now "$SERVICE"
  elif ((starting && !previously_enabled));then
   systemctl disable "$SERVICE"
  fi
  status error "$failure"
 fi
 if [[ -n "$work" ]];then rm -rf --one-file-system -- "$work";fi
 if [[ -n "$backup" ]];then rm -rf --one-file-system -- "$backup";fi
 exit "$result"
}
trap finish EXIT
trap 'exit 1' INT TERM
status running 'Applying the managed Prowlarr request.'
if [[ "$verb" == disable ]];then
 systemctl disable --now "$SERVICE"
 status success 'Prowlarr is off. Its settings are preserved.'
 exit 0
fi
if systemctl is-enabled --quiet "$SERVICE";then previously_enabled=1;fi
if [[ "$verb" == update && "$previously_enabled" == 0 ]];then
 failure='Enable Prowlarr before updating it.'
 exit 1
fi
if ! systemctl is-active --quiet "$SERVICE" && [[ -n "$(ss -H -ltn "( sport = :$PORT )")" ]];then
 failure='Port 19696 is in use. No existing service was changed.'
 exit 1
fi
[[ ! -e "$BIN" ]] || installed
failure='Missing runtime dependencies. Install curl and the system ICU library.'
dependencies
failure='Unable to set up the dedicated Prowlarr account.'
account
if ! installed || [[ "$(<"$BIN/.cloudflix-version")" != "$VERSION" ]];then
 failure='Could not download or verify the pinned Prowlarr build.'
 work="$(mktemp -d /opt/.cloudflix-prowlarr.XXXXXXXX)"
 fetch_release
 failure='Unable to replace the Prowlarr build. Check available disk space.'
 if installed;then
  systemctl stop "$SERVICE"
  stopped=1
  # Preserve the original SQLite databases in case a migration fails.
  backup="$(mktemp -d /var/lib/.cloudflix-prowlarr.XXXXXXXX)"
  chmod 0711 "$backup"
  mv -T "$DATA" "$backup/data"
  install -d -o "$ACCOUNT" -g "$ACCOUNT" -m 0700 "$DATA"
  runuser -u "$ACCOUNT" -- cp -a "$backup/data/." "$DATA/"
  mv -T "$BIN" "$work/previous"
 fi
 replaced=1
 mv -T "$work/Prowlarr" "$BIN"
fi
failure='Prowlarr did not become ready. Check the search service log.'
starting=1
systemctl enable --now "$SERVICE"
ready
status success 'Managed Prowlarr is running.'
