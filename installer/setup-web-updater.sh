#!/usr/bin/env bash
# Install the root-owned, fixed-purpose service responsible for web updates.
set -Eeuo pipefail
umask 022
[[ "$EUID" -eq 0 ]] || { echo '[cloudflix] Root privileges required for updater setup.' >&2; exit 1; }

BASE='https://raw.githubusercontent.com/devseckobz/cloudflix/main/installer'
HELPERS=/usr/local/libexec/cloudflix
UNITS=/etc/systemd/system
STATUS=/var/lib/cloudflix-update

fetch(){
 if command -v curl >/dev/null 2>&1;then
  curl --proto '=https' --tlsv1.2 -fLsS --connect-timeout 12 --retry 3 "$1" -o "$2"
 elif command -v wget >/dev/null 2>&1;then
  wget -q --timeout=30 --tries=3 -O "$2" "$1"
 else
  echo '[cloudflix] curl or wget required' >&2
  return 1
 fi
}

[[ -f /etc/systemd/system/cloudflix.service ]] || { echo '[cloudflix] Cloudflix must be installed first.' >&2;exit 1; }
work="$(mktemp -d)"
trap 'rm -rf -- "$work"' EXIT
fetch "$BASE/update.sh" "$work/update.sh"
fetch "$BASE/web-update-worker.sh" "$work/web-update-worker.sh"
for name in update.sh web-update-worker.sh;do
 /bin/bash -n "$work/$name"
done
install -d -o root -g root -m 0755 "$HELPERS" "$STATUS"
# Atomically replace the helpers, preserving any script already executing.
for name in update.sh web-update-worker.sh;do
 install -o root -g root -m 0755 "$work/$name" "$HELPERS/$name.next"
 mv -f -- "$HELPERS/$name.next" "$HELPERS/$name"
done
cat > "$UNITS/cloudflix-update.service" <<'UNIT'
[Unit]
Description=Cloudflix GitHub Release updater
After=network-online.target
Wants=network-online.target

[Service]
Type=oneshot
User=root
Group=root
ExecStart=/usr/local/libexec/cloudflix/web-update-worker.sh
NoNewPrivileges=true
PrivateTmp=true
ProtectHome=true
TimeoutStartSec=300
UNIT

cat > "$UNITS/cloudflix-update.path" <<'UNIT'
[Unit]
Description=Watch for authorized Cloudflix web update requests
After=cloudflix.service

[Path]
PathExists=/var/lib/cloudflix/update.request
Unit=cloudflix-update.service

[Install]
WantedBy=multi-user.target
UNIT

chmod 0644 "$UNITS/cloudflix-update.path" "$UNITS/cloudflix-update.service"
systemctl daemon-reload
systemctl enable --now cloudflix-update.path
printf '[cloudflix] Web updater enabled. Use Settings > Software Updates.\n'

# v0.1.76–77 used an opt-in Cloudflix-owned indexer and fixed-purpose
# worker. Only retire the exact, unmodified legacy installation. Keep the
# disabled package, profile and credentials for recovery or an older binary.
retire_legacy_search(){
 local state=/var/lib/cloudflix-prowlarr helper="$HELPERS/prowlarr-worker.sh"
 local unit path expected
 [[ -e "$helper" || -L "$helper" ]] || return 0
 [[ -d "$state" && ! -L "$state" && "$(stat -c %u:%a "$state")" == 0:750 ]] || return 1
 [[ -f "$state/lock" && ! -L "$state/lock" ]] || return 1
 exec 8<"$state/lock" || return 1
 flock -w 15 8 || return 1
 for unit in prowlarr-worker.sh cloudflix-prowlarr.path cloudflix-prowlarr-worker.service cloudflix-prowlarr.service;do
  path="$UNITS/$unit"
  case "$unit" in
   prowlarr-worker.sh)
    path="$helper"
    expected=879b8a37fd19f880b7a3e168648475233b6ea2669ea6704241ed7b742d0c5580;;
   cloudflix-prowlarr.path) expected=a562e11e7fa24844aad3a04ba801ee1cfca6ddf00a85ed5b4e64f1a70b041aa2;;
   cloudflix-prowlarr-worker.service) expected=db4e91f2c7f87152eeb8e0097dd7c64848c3fbe105d653f4a24ee578744d2fc4;;
   cloudflix-prowlarr.service) expected=da3fb4606a569d40fa411d7de5d40db4c76674b6cb748da6da12bf741d21439a;;
  esac
  [[ -f "$path" && ! -L "$path" && "$(stat -c %u "$path")" == 0 ]] || return 1
  printf '%s  %s\n' "$expected" "$path" | sha256sum -c - >/dev/null || return 1
  if [[ "$path" != "$helper" ]];then
   [[ "$(systemctl show "$unit" -p FragmentPath --value)" == "$path" ]] || return 1
   local overrides
   overrides="$(systemctl show "$unit" -p DropInPaths --value)" || return 1
   [[ -z "$overrides" ]] || return 1
  fi
 done
 systemctl disable --now cloudflix-prowlarr.path || return 1
 systemctl stop cloudflix-prowlarr-worker.service || return 1
 systemctl disable --now cloudflix-prowlarr.service || return 1
 rm -f -- "$UNITS"/cloudflix-prowlarr{.path,-worker.service,.service} "$helper" || return 1
 systemctl daemon-reload || return 1
 printf '[cloudflix] Legacy search service retired. Its settings are preserved.\n'
}

if ! retire_legacy_search;then
 printf '[cloudflix] Legacy search cleanup incomplete. Check for modifications and retry updater setup.\n' >&2
 exit 1
fi
