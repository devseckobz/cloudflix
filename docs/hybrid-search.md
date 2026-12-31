# Cloudflix Search

Use **Downloader → Find a movie** with a TMDB token saved in Settings. Only the selected movie's title and year go to the enabled magnet providers. The header still searches your library locally. Each remote service may log queries. Turn off a provider in **Settings → Search providers** to stop asking it for new results. Preferences are shared by everyone on this Cloudflix server.

## Choosing sources

- **Open Movies** searches a small offline catalog of MP4 releases for Big Buck Bunny, Sintel and Cosmos Laundromat from [WebTorrent's open films](https://webtorrent.io/free-torrents). Only the metadata is bundled. You still need a network connection to download a film.
- **Internet Archive** searches for movies with a torrent info hash and a listed Creative Commons or public domain license URL. Verify the item's license and release before downloading.
- **Torznab** and **Prowlarr** provide additional results from indexers you configure. Cloudflix uses public v1 info hashes and rebuilds magnets. It skips Usenet, download-only links without a hash and private tracker credentials. Sources that require authenticated downloads may be unusable. Use only authorized sources and content.

Searches for the same provider and title share one request. Cloudflix allows four active calls per provider and twelve overall. A burst may queue up to 64 additional lookups per provider subject to a global queue budget of 256. Queueing takes at most two seconds of the five-second total deadline. Three consecutive failures pause new calls to that provider for 30 seconds. Other providers and cached pages remain available. These limits apply to Cloudflix requests. Prowlarr may contact multiple indexers for each one.

## Managed Prowlarr on Linux amd64

The standard installer registers a systemd helper. Prowlarr is optional. To install it, choose **Enable Prowlarr** and confirm, or set `CLOUDFLIX_PROWLARR=1` when running the installer. The helper downloads the [pinned upstream release](https://github.com/Prowlarr/Prowlarr/releases/tag/v3.2.1.5871), verifies its SHA-256, installs missing runtime dependencies, and starts a dedicated service. The Cloudflix app runs unprivileged. The service listens on loopback port 19696. Keep this port private and avoid using it for another service.

**Upgrading an existing installation** through the old web updater may leave the helper unavailable. Once the new installer files are published, run the matching checkout's `sudo bash installer/setup-web-updater.sh` once on the Cloudflix host. It fetches the helper scripts from the project's main branch. This assumes the standard systemd installation and `/var/lib/cloudflix` data directory.

After enabling, run the following on your own computer, replacing `user@server` with your SSH login.

```sh
ssh -N -L 19696:127.0.0.1:19696 user@server
```

Open [Prowlarr](http://127.0.0.1:19696) while the tunnel is connected. Finish authentication, then [add, test and save your chosen indexers](https://wiki.servarr.com/prowlarr/indexers). Cloudflix connects automatically and queries them together. A fresh Prowlarr installation has no configured indexers.

**Update Prowlarr** applies the version pinned in the installed helper. Refresh the helper when Cloudflix ships a new pin. **Disable** stops the service while keeping the profile. Check `journalctl -u cloudflix-prowlarr-worker.service` for setup failures. The helper targets a 300 MiB memory high watermark and caps the service at 384 MiB. Leave headroom for Cloudflix and media processing.

## Existing Prowlarr or multiple Torznab endpoints

Configure trusted server endpoints in `/etc/cloudflix/cloudflix.env` and restart the Cloudflix service. Pick just the entries you need. Use HTTPS for remote connections. Keep keys confidential and keep the environment file private. An external Prowlarr base URL can include a path prefix. Omit the API suffix. Torznab takes the full API endpoint.

```ini
CLOUDFLIX_PROWLARR_URL=http://127.0.0.1:9696
CLOUDFLIX_PROWLARR_KEY=YOUR_KEY
CLOUDFLIX_TORZNAB_URL=https://example.org/torznab/api
CLOUDFLIX_TORZNAB_KEY=YOUR_KEY
CLOUDFLIX_SEARCH_PROVIDERS='[{"id":"movies","name":"Movie catalog","kind":"indexer","url":"https://example.org/movies/api","key":"YOUR_KEY"}]'
```

The JSON array accepts up to four extra profiles of kind `indexer` or `prowlarr`. Use distinct, stable IDs with lowercase letters, digits and hyphens. Avoid listing the same indexer directly and inside Prowlarr. Cloudflix merges duplicates by info hash, but both requests would still consume provider capacity.

## Measured Docker results

One run per mode with the commands below. The mixed phase used 48 search clients making 32 requests each alongside 64 paced direct playback clients requesting 24 seconds of media each. Playback clients stop once buffered through the end. The mixed phase lasted 13.31 seconds in native mode and 15.75 seconds in hybrid mode. These short runs establish a tested workload, not a maximum or a sustained capacity guarantee.

| Measurement | Native | Hybrid |
| --- | ---: | ---: |
| Same title, cold, 64 sessions, p95 | 100.0 ms | 1,889.7 ms |
| Same title, cached, 256 sessions, p95 | 54.7 ms | 46.4 ms |
| 48 different titles against one Torznab provider | 48 of 48 in 1.49 s | 48 of 48 in 1.48 s |
| Mixed requests completed | 1,536 of 1,536 | 1,536 of 1,536 |
| Mixed request p95 | 83.8 ms | 83.7 ms |
| Direct playback stalls or errors | 0 | 0 |
| Peak cgroup memory including startup and file cache | 173.8 MiB | 525.8 MiB |
| Out-of-memory kills | 0 | 0 |

Before adding the queue, only 4 of 48 different titles completed in the burst. After the change the server still limited concurrent requests to four per provider. For the cold same-title batch each upstream saw one lookup. The cached batch generated none. The batch driver uses at most 96 concurrent HTTP workers across sessions.

Most mixed requests were cache hits. Both modes sent 32 fresh upstream searches directly to a Torznab fixture. Hybrid also sent four uncached requests through Prowlarr 3.2.1.5871, taking 122.3, 1,658.3, 1,680.5 and 1,657.2 ms. The fast mixed p95 does not represent an uncached Prowlarr search. The source picker shows other results as they arrive.

## Reproduce the Docker tests

From the repo root in PowerShell with Linux containers, use a new disposable volume. Store the upstream archive outside the repository. The benchmark verifies its digest before starting Prowlarr.

```powershell
$volume = 'cloudflix-hybrid-' + [guid]::NewGuid().ToString('N')
$archive = Join-Path $env:TEMP "$volume.tar.gz"
Invoke-WebRequest -Uri 'https://github.com/Prowlarr/Prowlarr/releases/download/v3.2.1.5871/Prowlarr.master.3.2.1.5871.linux-core-x64.tar.gz' -OutFile $archive
docker build -f scripts/test.Dockerfile --target prowlarr-test -t cloudflix-prowlarr-test .
docker volume create $volume
docker run --rm --network none --user root -v "${volume}:/bench" cloudflix-prowlarr-test bash -c 'bash scripts/stress/media.sh && chown tester:tester /bench'
docker run --rm --network none -v "${volume}:/bench" cloudflix-prowlarr-test bash -c 'npm run build --prefix frontend && go build -o /bench/hybrid ./cmd/cloudflix'
./scripts/stress/search.ps1 -Mode native -Volume $volume
./scripts/stress/search.ps1 -Mode hybrid -Volume $volume -Archive $archive
docker run --rm --network none --cpus=2 --memory=1g --memory-swap=1g --user root -e CLOUDFLIX_PROWLARR_FIXTURE=1 --mount "type=bind,src=$archive,dst=/tmp/prowlarr.tar.gz,readonly" cloudflix-prowlarr-test bash scripts/test-prowlarr.sh
docker volume rm $volume
Remove-Item -LiteralPath $archive
```

The lifecycle fixture substitutes local package delivery and systemd supervision. The stress test runs real Cloudflix and, in hybrid mode, real Prowlarr in the **same** 2 CPU, 1 GiB cgroup with swap disabled. It uses the Prowlarr API directly without systemd. A second container shares only its isolated network namespace for load generation and local 80 ms Torznab fixtures. No public indexer, TMDB or Internet Archive receives load. The run checks authentication with disposable sessions, shared requests, cache hits, queue behavior, provider failure and fallback, then mixed traffic alongside synthetic 720p MP4 direct playback. It reports HTTP request times, not the time for a whole results dialog to finish. Playback uses paced byte ranges and modeled buffer deadlines. This measures neither transcoding nor real-world network or peer availability.
