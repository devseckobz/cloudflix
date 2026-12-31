#!/usr/bin/env bash
# Uninstall Cloudflix from its standard VPS locations.
# Destructive: full removal by default, including movies and database.
set -Eeuo pipefail
umask 077

BIN="/usr/local/bin/cloudflix"
UNIT="/etc/systemd/system/cloudflix.service"
CONFIG_DIR="/etc/cloudflix"
DATA_DIR="/var/lib/cloudflix"
HELPER_DIR="/usr/local/libexec/cloudflix"
UPDATER_STATE="/var/lib/cloudflix-update"
UPDATER_PATH="/etc/systemd/system/cloudflix-update.path"
UPDATER_UNIT="/etc/systemd/system/cloudflix-update.service"
CADDY_SNIPPET="/etc/caddy/conf.d/cloudflix.caddy"
KEEP_DATA="${CLOUDFLIX_KEEP_DATA:-0}"
PROWLARR_BIN=/opt/cloudflix-prowlarr
PROWLARR_STATE=/var/lib/cloudflix-prowlarr
PROWLARR_DATA=/var/lib/cloudflix-prowlarr-data

log(){ printf '[cloudflix] %s\n' "$*"; }
die(){ printf '[cloudflix] ERROR: %s\n' "$*" >&2; exit 1; }

[[ "$EUID" -eq 0 ]] || die "Run as root (e.g. wget ... | sudo bash)"
[[ "$(uname -s)" == "Linux" ]] || die "This uninstaller supports Linux only."
command -v systemctl >/dev/null 2>&1 || die "systemd is required."
[[ "$KEEP_DATA" == "0" || "$KEEP_DATA" == "1" ]] || die "CLOUDFLIX_KEEP_DATA must be 0 or 1."

# Never follow an unexpected symlink or traverse into other filesystems when
# removing persistent data. User-selected download locations are not touched.
guard_directory(){
  local dir="$1" resolved mount
  [[ -e "$dir" || -L "$dir" ]] || return 0
  [[ -d "$dir" && ! -L "$dir" ]] || die "Unexpected directory type at $dir. Review manually."
  resolved="$(realpath -e -- "$dir")" || die "Unable to resolve $dir."
  [[ "$resolved" == "$dir" ]] || die "Refusing to delete a redirected directory: $dir -> $resolved"
  # Protect both configuration and downloaded data from mounted external
  # filesystems. Command substitution preserves findmnt's failure status.
  command -v findmnt >/dev/null 2>&1 || die "findmnt is required for a safe uninstall."
  local mounts
  mounts="$(findmnt -rn -o TARGET)" || die "Cannot inspect mounted filesystems."
  while IFS= read -r mount;do
    if [[ "$mount" == "$dir" || "$mount" == "$dir/"* ]];then
      die "Mount found inside Cloudflix path ($mount). Unmount it before uninstalling."
    fi
  done <<< "$mounts"
}
guard_directory "$CONFIG_DIR"
guard_directory "$HELPER_DIR"
guard_directory "$UPDATER_STATE"
guard_directory "$PROWLARR_BIN"
guard_directory "$PROWLARR_STATE"
guard_directory "$PROWLARR_DATA"
if [[ -d "$PROWLARR_BIN" && ! -f "$PROWLARR_BIN/.cloudflix-version" ]];then
 die "Unexpected directory $PROWLARR_BIN. Review it before uninstalling."
fi
if [[ -d "$PROWLARR_DATA" && "$(getent passwd cloudflix-prowlarr | cut -d: -f6-7 || true)" != "$PROWLARR_DATA:/usr/sbin/nologin" ]];then
 die "Unexpected account for $PROWLARR_DATA. Review it before uninstalling."
fi
for unit in cloudflix-prowlarr.path cloudflix-prowlarr-worker.service cloudflix-prowlarr.service;do
 [[ ! -L "/etc/systemd/system/$unit" ]] || die "Unexpected symlink for $unit."
done
if [[ "$KEEP_DATA" == "0" ]];then guard_directory "$DATA_DIR";fi
[[ ! -L "$UPDATER_PATH" && ! -L "$UPDATER_UNIT" ]] || die "Unexpected symlink at updater systemd unit; review manually."
[[ ! -L "$UNIT" && ! -L "$BIN" ]] || die "Unexpected symlink at the service or binary path. Review manually."

# Do not remove an installation mid-upgrade.
if systemctl is-active --quiet cloudflix-update.service;then
 die "A Cloudflix update is in progress. Uninstall after it finishes."
fi
if [[ -d "$PROWLARR_STATE" ]];then
 [[ -f "$PROWLARR_STATE/lock" && ! -L "$PROWLARR_STATE/lock" && "$(stat -c %u "$PROWLARR_STATE")" == 0 ]] || die "Unexpected managed Prowlarr state directory."
 exec 9<"$PROWLARR_STATE/lock"
 flock -n 9 || die "Prowlarr management in progress. Uninstall after it finishes."
fi
if [[ -f /etc/systemd/system/cloudflix-prowlarr.path ]];then
 systemctl disable --now cloudflix-prowlarr.path || die "Unable to stop the Prowlarr watcher."
 systemctl stop cloudflix-prowlarr-worker.service || die "Unable to stop the Prowlarr worker."
fi
if [[ -f "$UPDATER_PATH" ]];then
 systemctl disable --now cloudflix-update.path || die "Unable to stop the web update watcher."
fi
log "Uninstalling Cloudflix and stopping its service..."
if [[ "$KEEP_DATA" == 0 ]];then
  log "WARNING: Permanently deleting $DATA_DIR, including downloaded movies, database and PIN."
else
  log "Keeping $DATA_DIR and the service account."
fi
if [[ -f "$UNIT" ]] || systemctl is-active --quiet cloudflix.service;then
  log "Stopping Cloudflix..."
  systemctl stop cloudflix.service || die "Unable to stop Cloudflix. No files removed."
  if systemctl is-active --quiet cloudflix.service;then
    die "Cloudflix is still active. No files removed."
  fi
  systemctl disable cloudflix.service || die "Unable to disable Cloudflix. No files removed."
fi
if [[ -f /etc/systemd/system/cloudflix-prowlarr.service ]];then
 systemctl disable --now cloudflix-prowlarr.service || die "Unable to stop managed Prowlarr."
fi

# Remove only installer-owned, hard-coded paths. Never remove the parent
# /etc/caddy, /etc/systemd, /usr/local/bin or /var/lib directories.
if [[ -f "$UNIT" ]];then rm -f -- "$UNIT";fi
rm -f -- /etc/systemd/system/cloudflix-prowlarr{.path,-worker.service,.service}
if [[ -d "$PROWLARR_BIN" ]];then rm -rf --one-file-system -- "$PROWLARR_BIN";fi
if [[ -d "$DATA_DIR" && ! -L "$DATA_DIR" ]];then rm -f -- "$DATA_DIR/prowlarr.request";fi
if [[ "$KEEP_DATA" == 0 ]];then
 for dir in "$PROWLARR_DATA" "$PROWLARR_STATE";do
  if [[ -d "$dir" ]];then rm -rf --one-file-system -- "$dir";fi
 done
 if [[ "$(getent passwd cloudflix-prowlarr | cut -d: -f6-7 || true)" == "$PROWLARR_DATA:/usr/sbin/nologin" ]];then
  userdel cloudflix-prowlarr || log "Could not delete the managed Prowlarr account."
 fi
fi
systemctl daemon-reload
systemctl reset-failed cloudflix.service >/dev/null 2>&1 || true
# Remove only the root-owned, Cloudflix-specific helper units and scripts.
if [[ -f "$UPDATER_PATH" ]];then rm -f -- "$UPDATER_PATH";fi
if [[ -f "$UPDATER_UNIT" ]];then rm -f -- "$UPDATER_UNIT";fi
if [[ -d "$HELPER_DIR" ]];then rm -rf --one-file-system -- "$HELPER_DIR";fi
if [[ -d "$UPDATER_STATE" ]];then rm -rf --one-file-system -- "$UPDATER_STATE";fi
if [[ -d "$DATA_DIR" ]];then rm -f -- "$DATA_DIR/update.request";fi
systemctl daemon-reload
systemctl reset-failed cloudflix-update.service >/dev/null 2>&1 || true
if [[ -f "$BIN" ]];then rm -f -- "$BIN";fi
# An interrupted updater may leave a staged binary behind.
if [[ -f "${BIN}.new" && ! -L "${BIN}.new" ]];then rm -f -- "${BIN}.new";fi
if [[ -d "$CONFIG_DIR" ]];then rm -rf --one-file-system -- "$CONFIG_DIR";fi

if [[ "$KEEP_DATA" == "0" ]];then
  if [[ -d "$DATA_DIR" ]];then
    log "Removing Cloudflix movies and database..."
    rm -rf --one-file-system -- "$DATA_DIR"
  fi
  if command -v getent >/dev/null 2>&1 && getent passwd cloudflix >/dev/null;then
    account="$(getent passwd cloudflix)"
    IFS=: read -r username pass uid primary_gid description home shell <<< "$account"
    if [[ "$username" == "cloudflix" && "$home" == "$DATA_DIR" && ( "$shell" == "/usr/sbin/nologin" || "$shell" == "/sbin/nologin" ) ]];then
      if command -v userdel >/dev/null 2>&1 && userdel cloudflix;then
        # Only remove the group if it is the deleted account's original group,
        # has no explicit members and is not another user's primary group.
        if command -v groupdel >/dev/null 2>&1 && getent group cloudflix >/dev/null;then
          group_info="$(getent group cloudflix)"
          IFS=: read -r group_name group_pass group_gid group_members <<< "$group_info"
          if [[ "$group_name" == "cloudflix" && "$group_gid" == "$primary_gid" && -z "$group_members" ]];then
            groupdel cloudflix >/dev/null 2>&1 || log "Cloudflix group is still in use; keeping it."
          fi
        fi
      else
        log "Could not delete the cloudflix service user; review manually."
      fi
    else
      log "Keeping nonstandard cloudflix account (home/shell differ from installer settings)."
    fi
  fi
fi

if [[ -L "$CADDY_SNIPPET" ]];then
  log "Cloudflix Caddy site is a symlink; leaving it for manual review."
elif [[ -f "$CADDY_SNIPPET" ]];then
  if grep -Fq 'reverse_proxy 127.0.0.1:3000' "$CADDY_SNIPPET";then
    rm -f -- "$CADDY_SNIPPET"
    if command -v caddy >/dev/null 2>&1 && [[ -f /etc/caddy/Caddyfile ]];then
      if caddy validate --config /etc/caddy/Caddyfile >/dev/null 2>&1;then
        if systemctl is-active --quiet caddy.service;then
          systemctl reload caddy.service || log "Caddy reload failed; review its configuration."
        fi
      else
        log "Caddy configuration needs manual review (no reload performed)."
      fi
    fi
  else
    log "Keeping customized Caddy site; review $CADDY_SNIPPET manually."
  fi
fi

if [[ "$KEEP_DATA" == "0" ]];then
  log "Full uninstall finished. Cloudflix data and credentials were deleted."
else
  log "Uninstall finished; Cloudflix data was preserved."
fi
log "You can now run the installer again for a fresh deployment."
