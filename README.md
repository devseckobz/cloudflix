# 🎬 Cloudflix

Self-hosted movie downloader for a Linux VPS: paste a magnet, track downloads, browse a TMDB-backed library, and stream in the browser.

## Quick start

Ubuntu/Debian with systemd on amd64. Data `/var/lib/cloudflix`, config `/etc/cloudflix/cloudflix.env`, port `80/tcp`.

```bash
wget -qO- https://raw.githubusercontent.com/devseckobz/cloudflix/main/installer/install.sh | sudo bash
```

The installer aborts if TCP port 80 is occupied, asks you to set a 6-digit PIN, then prints the `http://<VPS IPv4>` address to open. No domain is needed; allow inbound TCP 80, ideally only from your own IP.

## Features

- **Cloudflix Engine** starts with the original movie in Auto. When a device needs a different container or audio track, the server can keep the original H.264 video and convert just the sound. On slower connections or incompatible devices it can switch to adaptive streaming. Choose Original, 720p, 480p, 360p or 240p Data saver to keep a fixed quality until you close the player or select Auto. Open **Playback details** for the current mode and playback measurements. [Engine design, optional acceleration and tests](docs/cloudflix-engine.md).

- **Downloads:** metadata is fetched before any movie content; only `.mp4`, `.mkv` and `.srt` files are selected, and magnets without an MP4/MKV are rejected.
- **Capacity:** the Downloader shows free disk space; capacity is checked before download and again on resume, reserving unfinished and paused jobs plus a 64 MB safety margin. If the movie will not fit or disk space cannot be read, the queue shows an error and starts nothing.
- **Orbit library** shows the latest additions first, twelve movies per page. Browse featured movies with the arrows, search by title or year, select a poster to play, or select its title for details and files. Use Add magnet from any page to queue a download. Closing the player retains a local resume point for the signed-in session. Finishing the movie clears it. Sign out from Settings.
- **Queue and storage** keep the Files list in memory and request metadata again after a restart. Cloudflix saves path fingerprints so cleanup can protect files even when peers are offline. Older entries without a complete ownership record can block cleanup while metadata loads. In that case, **Remove from queue** leaves files on disk. Once removed, unclaimed files may appear in the next cleanup preview.
- **Theater** prefers the full movie over a sample or trailer. For multi-video downloads, use the file selector to choose what plays and what **Download** saves. Auto can recover when the browser reports missing audio. It preserves your position and selected track. Audio and subtitle preferences are stored per movie in the current browser. The player supports remote navigation, media keys and larger controls on recognized TV browsers.
- **Media tools:** release binaries embed private, static `ffmpeg`/`ffprobe`, extracted to `/var/lib/cloudflix/runtime-tools` on first MKV playback; no system FFmpeg is needed. Built from pinned FFmpeg and x264 sources by `scripts/build-media-tools.sh`; releases ship their sources, recipe, checksums and GPL notices. Cloudflix is MIT; the tools keep their own licenses.
- **TMDB:** open **Settings → TMDB Movie Metadata** to add a 32-character v3 API key or an API Read Access Token. It is verified against TMDB and stored server-side; the browser never receives it. [Get a token](https://www.themoviedb.org/settings/api).

## Live search

The header search only filters downloaded movies. For new movies, use **Downloader → Find a movie**. After three characters and a 220 ms typing pause, Cloudflix searches TMDB. Editing the query cancels pending requests.

Select a TMDB movie to open **Magnet sources**. Cloudflix Search checks Open Movies locally and sends the title and year to enabled remote providers in parallel. Results appear as each source responds. Duplicate info hashes collapse into one release. Filter by quality or sort by match, seeders or size. Quality and audio labels are inferred from release titles. Choose **Download** and confirm to queue a release, or use **Paste magnet**. Closing the dialog cancels outstanding lookups. The server caches up to 128 result pages for two minutes.

Choose **Settings → Cloudflix Search → Enable public sources** and confirm. On servers with the Cloudflix management helper, Cloudflix installs Prowlarr, tests compatible public movie indexers and adds working sources automatically. No SSH tunnel, separate Prowlarr login or manual indexer setup is needed. View source health and control automatic discovery and recovery in the same panel. See [Hybrid search setup and Docker tests](docs/hybrid-search.md) for upgrades, additional providers and measured performance.

Internet Archive results require a torrent hash and a listed Creative Commons or public-domain license URL. Open the source link to review the item. Matches depend on the catalog and availability of peers.

To add a movie indexer, set these variables in `/etc/cloudflix/cloudflix.env` and restart the Cloudflix service. Use the full Torznab API endpoint from a trusted Jackett or Prowlarr indexer accessible to the server. Keep the API key in the server environment.

```ini
CLOUDFLIX_TORZNAB_URL=http://127.0.0.1:9117/api/v2.0/indexers/INDEXER/results/torznab/api
CLOUDFLIX_TORZNAB_KEY=YOUR_INDEXER_KEY
```

The optional indexer must return a public v1 info hash or magnet link. Cloudflix reconstructs public magnets from those hashes. Private tracker credentials and arbitrary torrent download URLs are excluded.

## Update

```bash
wget -qO- https://raw.githubusercontent.com/devseckobz/cloudflix/main/installer/update.sh | sudo bash
```

The updater verifies SHA-256 checksums and migrates standard legacy port-3000 installs to port 80. Before changing the PIN schema or replacing the executable, it stops Cloudflix and backs up the SQLite database, including pending WAL data. If the update fails, it restores the previous executable, service files, and login/settings database. For a previously running service, it checks health on the original address before discarding the backup. If rollback itself cannot finish, the updater reports the root-only recovery directory under `/var/backups`. This directory can contain credentials; keep it private. Installations with systemd drop-ins or a nonstandard data directory must be updated manually.

The one-line install/update also installs a restricted systemd helper for **Settings → Software Updates → Check for updates → Update now**. No root password or arbitrary shell access is exposed; Cloudflix restarts briefly during an update.

## Uninstall / reset PIN

```bash
# Permanent: stops the service and deletes app files, movies, PIN and settings (no confirmation)
wget -qO- https://raw.githubusercontent.com/devseckobz/cloudflix/main/installer/uninstall.sh | sudo bash
# Remove the app but keep data
wget -qO- https://raw.githubusercontent.com/devseckobz/cloudflix/main/installer/uninstall.sh | sudo env CLOUDFLIX_KEEP_DATA=1 bash
# Replace a rejected PIN; also clears the lockout and revokes sessions
wget -qO- https://raw.githubusercontent.com/devseckobz/cloudflix/main/installer/pin.sh | sudo bash
```

## Local development (Windows + WSL Debian)

Use Node.js 22 on Windows and Go 1.27.5 in WSL Debian. The Linux backend uses `/proc/self/fd` for MKV preparation and needs `ffmpeg`/`ffprobe` (Debian package `ffmpeg`).

Run the test suite from the repository root with Docker Desktop in Linux container mode.
The image includes Node, Go, SQLite, system FFmpeg and the pinned release media tools.
The first build compiles FFmpeg and x264. Rebuild after editing the source.

```powershell
docker build -f scripts/test.Dockerfile -t cloudflix-test .
if ($LASTEXITCODE -eq 0) { docker run --rm cloudflix-test }
```

```powershell
npm.cmd ci --prefix frontend
npm.cmd run check --prefix frontend
npm.cmd test --prefix frontend
npm.cmd run build --prefix frontend
wsl -d Debian -- bash -lc 'cd /mnt/d/cloudflix && go mod download && go test ./... && go vet ./... && mkdir -p tmp && go build -o tmp/cloudflix ./cmd/cloudflix'
Read-Host 'Local PIN (six digits)' -MaskInput | wsl -d Debian -- bash -lc 'cd /mnt/d/cloudflix && CLOUDFLIX_DATA_DIR=./tmp/local-data ./tmp/cloudflix pin set'
wsl -d Debian -- bash -lc 'cd /mnt/d/cloudflix && CLOUDFLIX_DATA_DIR=./tmp/local-data CLOUDFLIX_LISTEN=127.0.0.1:3000 ./tmp/cloudflix'
```

Open `http://localhost:3000`; `npm.cmd run dev --prefix frontend` proxies `/api` to port 3000. Local data stays in ignored `tmp/`; in-app systemd updates need a VPS install.

## Local releases

The normal release path runs on Windows with PowerShell 7.4+, Docker Desktop in Linux container mode and GitHub CLI. Sign in once using `gh auth login --hostname github.com --web`. The GitHub account must be able to push to this repository and create releases.

1. Start on an up-to-date `main`. Bump the patch version once in both the `TAG` assignment and example in `.github/workflows/release.yml`. Stage the intended files.
2. Run `./scripts/release.ps1` to check access without publishing. For an optional local rehearsal use `./scripts/build-release.ps1`. It packages exactly the staged files. The first run compiles the media tools. Keep Docker's build cache and the `cloudflix-release-go-v1` volume for subsequent builds.
3. To commit and publish, run `./scripts/release.ps1 -CommitMessage 'Describe this release'`. It runs the gates and verifies the extracted Linux binary before committing and pushing. A previously verified snapshot can be reused if the staged tree and all five file hashes still match.
4. The publisher creates a draft at the pushed commit. It checks the uploaded SHA-256 digests before making the release public. If interrupted after committing, keep `tmp/releases/` and run `./scripts/release.ps1 -Resume` from that commit. It refuses unexpected files, changed checksums and existing tags.

Pushes still run CI. The manual GitHub release workflow is a fallback for a pushed commit with no existing release or draft. Run it only from `main` with the matching version. Avoid concurrent publication.

## Service

| Task | Command |
| --- | --- |
| Status | `sudo systemctl status cloudflix` |
| Logs | `sudo journalctl -u cloudflix -n 100 --no-pager` |

> **Security:** plain HTTP does not encrypt the PIN, session cookies or TMDB token. Avoid untrusted networks; a 6-digit PIN has limited entropy even with login rate limiting.

[MIT License](LICENSE) · Use only torrents you are authorized to download or share. Movie metadata from [TMDB](https://www.themoviedb.org/).
