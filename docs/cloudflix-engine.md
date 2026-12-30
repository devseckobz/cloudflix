# Cloudflix Engine

See [Docker streaming capacity](streaming-capacity.md) for simultaneous playback measurements and the reproducible load test.

The browser handles video presentation, audio output and the playback clock. Cloudflix chooses the source, schedules server work and recovers when a stream cannot play. The default requires only the bundled tools.

## Playback decisions

| Mode | When to use it | Server work |
| --- | --- | --- |
| Original | Browser handles the file directly | Read requested byte ranges |
| Remux | The container or track selection needs help, and H.264 video and optional stereo AAC-LC can be preserved | Package compatible streams at keyframes |
| Audio conversion | The selected track needs conversion and H.264 can be preserved | Copy video and encode the selected audio to stereo AAC |
| Adaptive | Bandwidth, unsupported video, unavailable index, or failed copy playback | Generate the requested H.264 and AAC rendition on demand |
| Fixed quality | Viewer chooses a specific height | Generate that rendition without automatic quality changes |

Auto can begin while file inspection runs. The browser uses media capability estimates where available and falls back to a WebCodecs capability query on supported browsers. These estimates guide stream selection. Actual playback errors and stalls can override the initial choice. Data saver and very slow networks skip the original-bitrate copy route when compatibility streaming is needed.

Open **Playback details** in the player for local timing and playback information. Measurements belong to the current media element. The first presented frame uses a browser frame callback where supported. A playing event is a fallback signal. Browser-native HLS manages its own buffering. The JavaScript HLS client adjusts buffering to the device and connection and can suspend loading while paused.

## Server behavior

The copy playlist reads Matroska cues or MP4 sync sample timing without scanning the whole film. It uses variable segment lengths. The playlist can fall back to ordinary HLS when timing data is incomplete, keyframes are too far apart, or a generated segment cannot start cleanly. Both routes validate the source on every segment request. Segment caches and active work use the playback revision, track, quality and segment identity. Downloading the same segment shares one generation job. The job is cancelled when its last viewer leaves.

The scheduler reserves memory before starting work and accounts separately for copy and full conversion jobs. A small server admits one full video encoder. A host with at least eight effective cores and sufficient memory can admit two. The compressed segment cache is capped at 8 MiB and 12 entries and shrinks on insertion under pressure. Direct playback does not occupy conversion capacity. Free memory, CPU limits, input complexity and other applications still affect throughput.

## Optional hardware encoding

Software encoding is the default. A Linux administrator with compatible hardware, drivers and a system FFmpeg that supports the requested encoder can set one of the following in `/etc/cloudflix/cloudflix.env` and restart Cloudflix.

- `CLOUDFLIX_ACCEL=nvenc` requests NVIDIA H.264 encoding.
- `CLOUDFLIX_ACCEL=vaapi` requests VAAPI on `/dev/dri/renderD128`. The service account needs access to that device.

The default system executable is `/usr/bin/ffmpeg`. An absolute `CLOUDFLIX_ACCEL_FFMPEG` path can override it. This option affects HLS video encoding only. Decode, scaling and AAC remain on the CPU. On failed hardware encoding the server retries with bundled FFmpeg and waits a minute before attempting hardware again. Unset the option to disable it.

## Reproduce the checks

Run from the repository root in PowerShell. The benchmark uses a generated H.264 clip with AC-3 audio. It measures production segment generation, a warmed cache and packaging overhead separately. The packaging comparison uses video only. The standalone fragmented MP4 sample includes initialization boxes. It is an experiment. Production HLS retains MPEG-TS for compatibility.

```powershell
docker build -f scripts/test.Dockerfile -t cloudflix-test .
docker run --rm cloudflix-test
docker run --rm --cpus=2 -e GOMAXPROCS=2 cloudflix-test go test ./cmd/cloudflix -run '^$' -bench '^BenchmarkCloudflixEngine$' -benchtime=5x -benchmem -count=1
```

Wall time for generating a segment excludes HTTP delivery and browser decoding. Go allocation counts omit external FFmpeg memory. Use the same CPU quota, source and concurrency when comparing results.

## Local test results

The benchmark above ran on Docker Desktop for Linux amd64 with a two-CPU quota and five iterations per case. The local command included `--volumes-from cloudflix-engine-cache` to reuse a temporary Go build cache. The source was synthetic 720p H.264 with B frames and AC-3 sound.

| Operation | Average wall time |
| --- | ---: |
| Generate four seconds of 720p H.264 and AAC | 813.59 ms |
| Preserve the H.264 video and convert AC-3 to AAC | 306.75 ms |
| Look up a warm segment in memory | 360.8 ns |
| Package video only as MPEG-TS | 55.40 ms |
| Package video only as fragmented MP4 | 43.34 ms |

Audio conversion alone reduced segment generation time by 62.3% in this test. The cache lookup excludes request validation, file opening, HTTP and delivery. Fragmented MP4 used 1,410,038 bytes against 1,463,768 for MPEG-TS. Switching the live path would also require testing initialization segments, continuous decode timestamps and seeking across browser implementations.

The local browser check used `ego-browser nodejs -e` against the built app with a disposable library. Read `document.querySelector('video').dataset` after playback starts and again after seeking. From the final build, individual first-frame observations were 261 ms for direct MP4, 330 ms for remux, 695 ms for audio conversion and 380 ms for adaptive HLS. These came from different clips, including resumed playback, on localhost. They are examples of the diagnostic output, not comparable benchmarks. The TV profile reported dropped frames during a resumed remux session. The test did not isolate their cause.

The browser also played fixed 360p, paused and sought to 38.4 seconds in audio conversion mode, resumed, and recovered through adaptive streaming when the copy playlist was blocked. At 320 and 1920 CSS pixels the player dialog's scroll width equalled its client width with details open. Chromium emulation cannot validate physical TV, Safari or phone performance, perceived lip sync, battery use or real hardware encoding. The Docker environment exercised driver failure and software recovery for both GPU options.
