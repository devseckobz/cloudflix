# Cloudflix Search v2

## Finding a movie

Connect TMDB in Settings. Type a title in Downloader. Cloudflix waits for a 220 ms pause after three characters and cancels obsolete requests as you type. The header continues to search the local library.

Selecting a movie sends the title and year to [Knaben v2](https://knaben.org/api/v2/). When the first search finds no usable release with peers, Cloudflix can try the title without its year, then TMDB's original title if different. The server still checks the year on returned releases. Only an explicit download confirmation adds a magnet to the queue. Use content you have permission to download and share.

The server validates v1 info hashes, discards conflicting links and rebuilds magnets without provider-supplied trackers, peer addresses or download URLs. It removes duplicates and ranks up to 24 releases by title match, year, seeders, format, size and age. A validated hash identifies a torrent. It does not verify its contents. Seed counts may change and playback labels are estimates until the player examines the file.

## Privacy and interruptions

Online search is enabled by default. TMDB receives typed movie searches. Knaben receives selected titles from the server and can see its IP address. Cloudflix keeps the TMDB credential server-side. Turn off online search in Settings to disable both Downloader lookups. Library playback and pasting magnets remain available.

Each provider gets four active lookups, a queue of 64 and a five-second total deadline per lookup. Identical queries share work. Closing the last waiting client cancels the lookup. Requests including fallbacks share a limiter of ten per second with a burst of twelve per provider. Transient network or gateway failures can retry once within the deadline. A 403 pauses the provider for at least five minutes. A 429 or three successive failures pauses it for at least 30 seconds. Longer Retry-After values are respected.

The memory cache holds up to 128 pages with an estimated 8 MiB payload budget. The dedicated SQLite file `search-v2.db` in the data directory has a 50 MiB page limit. Cache keys are hashed, but returned titles and release metadata are readable in this file. Clear saved searches in Settings to remove entries from both caches. A failed disk cache initialization leaves memory caching available.

TMDB pages stay fresh for 30 minutes, magnet results for 15 minutes and empty results for two minutes. If a refresh fails, previously successful results less than 24 hours old may appear with a saved-results notice. A provider outage can leave uncached searches unavailable. Cloudflix never silently switches to another magnet source.

## Upgrading

The new installer needs no Prowlarr service. Old provider settings and environment variables no longer select a search backend. Existing library data, downloads, credentials and managed profiles are preserved. On a successful web upgrade from the recognized managed installation, the previous helper can disable its own service. The dormant helper remains until trusted updater setup runs again. That setup removes verified legacy helper and unit files. Modified or independent installations are left alone.

## Reproducing the load test

From the repository root on Windows with Linux containers and PowerShell 7.4 or later, run `./scripts/stress/search.ps1`. It builds a disposable app with loopback-only provider endpoints, creates synthetic media and sessions, then runs the server with two CPUs, 1 GiB RAM and no swap. A separate container supplies a simulated 80 ms provider and the load clients. The test uses no external indexer or real library.

Each playback round requests 24 seconds of direct-play media per viewer while 48 search clients issue 1,536 lookups. Six clients repeatedly open the same new movie every round and the rest use a warm result. The clients use independent sessions and 64 fixture library identifiers backed by the same generated video. This measures local HTTP delivery under contention. Internet bandwidth, peer availability, device decoding, sustained viewing and transcoding can change real capacity.

### Local v0.1.78 development run

Measured with `./scripts/stress/search.ps1`. Each row had 32 simulated provider calls for 1,536 search requests.

| Direct viewers | Player startup p95 | Search p95 | Stalls | Errors |
| ---: | ---: | ---: | ---: | ---: |
| 64 | 295 ms | 83.72 ms | 0 | 0 |
| 100 | 342 ms | 84.01 ms | 0 | 0 |
| 150 | 593 ms | 84.33 ms | 0 | 0 |
| 200 | 736 ms | 93.53 ms | 0 | 0 |

The server container peaked at 319,401,984 bytes including filesystem cache, with zero out-of-memory kills. The simultaneous cold burst of 64 identical searches made one provider call. The 256 warm searches made none. A burst of 48 distinct uncached titles reached four simultaneous provider requests and a search p95 of 3.48 seconds under the rate limit. The highest tested viewer count was 200. No capacity ceiling was established.
