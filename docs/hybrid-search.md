# Cloudflix Search

Use **Downloader → Find a movie** with a TMDB token saved in Settings. Only the selected movie's title and year go to the enabled magnet providers. The header still searches your library locally. Each remote service may log queries. Turn off a provider in **Settings → Cloudflix Search** to stop asking it for new results. Preferences are shared by everyone on this Cloudflix server.

## Choosing sources

- **Open Movies** searches a small offline catalog of MP4 releases for Big Buck Bunny, Sintel and Cosmos Laundromat from [WebTorrent's open films](https://webtorrent.io/free-torrents). Only the metadata is bundled. You still need a network connection to download a film.
- **Internet Archive** searches for movies with a torrent info hash and a listed Creative Commons or public domain license URL. Verify the item's license and release before downloading.
- **Torznab** and **Prowlarr** provide additional results from managed or manually configured indexers. Cloudflix uses public v1 info hashes and rebuilds magnets. It skips Usenet, download-only links without a hash and private tracker credentials. Sources that require authenticated downloads may be unusable. Use only authorized sources and content.

Searches for the same provider and title share one request. Cloudflix allows four active calls per provider and twelve overall. A burst may queue up to 64 additional lookups per provider subject to a global queue budget of 256. Queueing takes at most two seconds of the five-second total deadline. Three consecutive failures pause new calls to that provider for 30 seconds. Other providers and cached pages remain available. These limits apply to Cloudflix requests. Prowlarr may contact multiple indexers for each one.

## Managed Prowlarr on Linux amd64

The standard installer registers a systemd helper. Prowlarr is optional. To install it, choose **Enable public sources** in Cloudflix Search and confirm, or set `CLOUDFLIX_PROWLARR=1` when running the installer. The helper downloads the [pinned upstream release](https://github.com/Prowlarr/Prowlarr/releases/tag/v3.2.1.5871), verifies its SHA-256, installs missing runtime dependencies, and starts a dedicated service. The Cloudflix app runs unprivileged. The service listens on loopback port 19696. Keep this port private and avoid using it for another service.

Cloudflix uses the local service API. You don't need an SSH tunnel, a Prowlarr login or an indexer account. The first check continues if the browser is closed. View progress and counts in Settings. **Advanced settings** lists individual results and test latency. Passing a check means that Prowlarr could reach and validate the source at that moment. Movie availability, usable magnets and regional access can vary.

### How automatic management works

1. Cloudflix reads the local definitions and checks an allowlist of public torrent sources against their exact HTTPS origins, movie categories and credential-free fields. New definitions outside the approved list require review. Configured external servers are read-only.
2. Two probes at a time test eligible sources. Cloudflix adds up to five working indexers in order of test latency and tracks up to five further candidates. It leaves a slot empty when no candidate passes. The native providers remain independent.
3. Health checks run every 30 minutes. Unavailable sources back off for 30 minutes to eight hours. After three failed checks, recovery can pause an automatic source, promote a tested standby and recheck the paused source later. Discovery considers new definitions daily. **Refresh sources** requests an immediate check.
4. Turn off **Automatic discovery** to prevent additions. Turn off **Automatic recovery** to prevent automatic pausing and replacement. Cloudflix records its own IDs, respects manual disables, deletions and renames, and never modifies an independently configured indexer.
5. Searches use separate requests for active automatic sources. After a ranked result arrives, the server gives slower sources up to one additional second within the five-second deadline. It merges duplicate hashes and cancels outstanding requests.

Existing managed installations with the v0.1.76 helper start discovery on upgrade if Prowlarr is enabled. Disabled services stay off. Older systems missing the helper need a trusted installer refresh once. The administrator can run `sudo bash installer/setup-web-updater.sh` from a matching released checkout through the server console. It fetches helper scripts from the project's main branch. This assumes the standard systemd installation and `/var/lib/cloudflix` data directory.

**Update Prowlarr** applies the version pinned in the installed helper. Refresh the helper when Cloudflix ships a new pin. **Disable public sources** stops the service while keeping the profile. Check `journalctl -u cloudflix-prowlarr-worker.service` for setup failures. The helper targets a 300 MiB memory high watermark and caps the service at 384 MiB. Leave headroom for Cloudflix and media processing.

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

## Automatic source tests

The automatic benchmark below runs the real Cloudflix and Prowlarr binaries in one Docker container with two CPU cores, 1 GiB of memory and no swap. It starts with zero indexers and sends the same authenticated enable request as Settings. The test simulates the root helper and substitutes local Torznab fixtures for public definitions at the API boundary. Prowlarr actually tests, saves and searches the five local indexers. A refresh must preserve all five without adding duplicates.

| One isolated run with five distinct loopback hosts | Result |
| --- | ---: |
| Initial enrollment after the Prowlarr API was ready | 5 sources in 5.04 s |
| Same-title cold burst | 256 requests, 1,942.2 ms p95 |
| Cached burst | 1,024 requests, 24.0 ms p95 |
| Distinct-title burst against a Torznab fixture | 48 of 48 in 1.46 s |
| Mixed search traffic | 1,536 of 1,536 in 15.86 s, 82.5 ms p95 |
| Direct playback alongside search | 64 clients, 0 stalls or errors |
| Peak server cgroup memory including startup and file cache | 537.3 MiB |
| Out-of-memory kills | 0 |

The mixed phase used 48 search clients and was mostly cache hits. Four fresh Prowlarr searches generated 20 upstream calls and took 224.5, 1,668.3, 1,669.1 and 1,675.4 ms. Each direct client requested 24 seconds of synthetic 720p MP4 data. This short test does not establish a maximum capacity.

For an overload test, append `-SharedOrigin` to the automatic command. All five fixtures then share a single host's request budget. In this configuration 4 of 1,536 mixed requests failed and the driver failed its zero-error assertion. Avoid configuring the same upstream multiple times. The manager selects distinct approved origins. Real public indexers can also throttle or block requests.

A separate online smoke check used the actual public definitions, without sending benchmark traffic. One fresh server added five sources, held two in standby and reported two unavailable. Counts and rankings depend on the server's network and current site availability. A disposable v0.1.76 upgrade test preserved a manually configured source and a disabled provider preference, added four eligible fixture sources, and retained all five without duplicates on restart.

## Earlier native and hybrid benchmarks (v0.1.76)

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
./scripts/stress/search.ps1 -Mode automatic -Volume $volume -Archive $archive
docker run --rm --network none --cpus=2 --memory=1g --memory-swap=1g --user root -e CLOUDFLIX_PROWLARR_FIXTURE=1 --mount "type=bind,src=$archive,dst=/tmp/prowlarr.tar.gz,readonly" cloudflix-prowlarr-test bash scripts/test-prowlarr.sh
docker volume rm $volume
Remove-Item -LiteralPath $archive
```

The lifecycle fixture substitutes local package delivery and systemd supervision. The stress test runs real Cloudflix and, in hybrid mode, real Prowlarr in the **same** 2 CPU, 1 GiB cgroup with swap disabled. It uses the Prowlarr API directly without systemd. A second container shares only its isolated network namespace for load generation and local 80 ms Torznab fixtures. No public indexer, TMDB or Internet Archive receives load. The run checks authentication with disposable sessions, shared requests, cache hits, queue behavior, provider failure and fallback, then mixed traffic alongside synthetic 720p MP4 direct playback. It reports HTTP request times, not the time for a whole results dialog to finish. Playback uses paced byte ranges and modeled buffer deadlines. This measures neither transcoding nor real-world network or peer availability.
