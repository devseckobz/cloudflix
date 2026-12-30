# Cloudflix v0.1.72 streaming retest

## How many viewers?

Plan around **eight simultaneous viewers** for this mix. The local build passed both the 60- and 80-second trials at eight viewers. The last viewer started after 2.83 and 3.17 seconds respectively. The local build delivered one clean 12-viewer run over 60 seconds of media, but six of 12 viewers stalled in the 64-second repeat. The worst cumulative pause in that repeat was 0.666 seconds. At 16 viewers, six stalled and four stopped early. A busy server, slower disks or a different mix can lower these numbers.

Across all 32 trials the server peaked at 251.7 MiB with no out-of-memory kills or playlist retries. CPU saturation was common near the limit. The 13 final local trials focused on conversions, while the release trials also included the larger direct and shared workloads.

| Playback mode | Clean on v0.1.72 | Local build | Evidence near the limit |
| --- | ---: | ---: | --- |
| Mixed | 8 | 8 | Three of 12 stalled on v0.1.72. The local 12-viewer results varied. |
| Independent 720p | 3 | 4 | Four passed 32 seconds on the release but one viewer stalled over 64 seconds. All four passed 64 seconds locally. Five passed 32 seconds locally but all five stopped early in the 64-second trial. |
| Independent 480p | 4 | 5 | At five, all five stalled on the release. At six, all six stalled on the local build. |
| Independent AC-3 to AAC | 12 | 14 | All 16 stalled on both builds. We did not test 13–15 on the release or 15 on the local build. |

The released binary also served **256 direct MP4 viewers**, **128 synchronized viewers sharing one 720p encode**, and **32 independent MP4 remuxes** in separate 32-second trials with no stalls. These are tested points. Direct playback hit the client harness limit. Remuxing hit the active playlist limit. Direct delivery used 2,937.5 MB for 32 seconds of media, or roughly 734 Mbps before protocol overhead. Shared 720p used 1,994.09 MB, roughly 499 Mbps. All viewers used loopback and two cached files.

### Matched workloads

Server CPU seconds include fixture setup. Each row compares a single pair of complete runs. Changes in host load can affect timings.

| Case | Release CPU seconds | Local CPU seconds | Viewers with stalls, release → local |
| --- | ---: | ---: | ---: |
| 8 mixed × 60 s | 80.36 | 75.01 | 0 → 0 |
| 12 audio × 40 s | 63.26 | 55.04 | 0 → 0 |
| 4 separate 720p × 64 s | 126.89 | 101.41 | 1 → 0 |

## Test setup

The [trial records](streaming-capacity-72.csv) cover the released Linux amd64 binary from commit `718ae77` and a local build with the Matroska changes. Both used the same embedded media tools, release build flags and generated files. Each trial ran on a fresh Linux server with a two-CPU quota, 1 GiB of memory and zero swap. The script verifies those limits from cgroup v2. The load generator ran separately. See [fixture details](streaming-capacity.md#scope) for client pacing and test boundaries.

The mixed case repeats two direct MP4 streams, one AC-3 to AAC conversion and one 480p video conversion. Everyone starts together. A clean trial means every viewer received the requested media with zero stalls and zero errors. The CSV reports startup separately. The clients start playback after the first four seconds of media arrive and finish once they have received the buffered tail. These tests measure HTTP media delivery. They exclude browser decoding, public internet latency, TLS, disk contention from different source files and active torrent downloads.

## What changed

The server used to decode or remux the preceding group of frames on some Matroska seeks. The local build looks for H.264 cues exactly on four-second segment boundaries and checks for nearby keyframes. It seeks slightly inside eligible groups, then trims to the requested timestamp. Missing and ambiguous indexes retain the ordinary seek. The copy path checks the opening packets and retries the original seek if needed. Both attempts share one timeout and scheduler slot. Video resolution, frame rate, AAC settings and the client buffer are unchanged.

The test video has regular four-second keyframes, which favors this optimization. Films with different cue spacing may see smaller gains. The boundary test in [engine_cue_linux_test.go](../cmd/cloudflix/engine_cue_linux_test.go) marks the first and last frames of a segment and checks the decoded frames and audio timing for aligned and closely spaced keyframes. It exercises both video conversion and video copy, including out-of-order requests and a short final segment.

An earlier experiment (`tuned` in the CSV) combined a different AAC search mode with bounded filter threads. Eleven of 12 audio viewers stalled. We discarded those changes. Rows marked `cues` use the final local build.

## Reproduction

Use the [Docker fixture setup](streaming-capacity.md#reproduction) through the media generation step. Place the extracted v0.1.72 binary and the locally packaged binary in the builder volume as `/bench/v0.1.72` and `/bench/cues`. Use `scripts/package-release.sh` in the test image after the frontend build. Run one case at a time to avoid competition between test servers.

```powershell
./scripts/stress/run.ps1 -Binary v0.1.72 -Cases 'mixed:8:60:independent','mixed:12:40:independent','audio:12:40:independent','audio:16:40:independent','720:3:40:independent','720:4:32:independent','480:5:40:independent'
./scripts/stress/run.ps1 -Binary v0.1.72 -Cases '720:4:64:independent','480:4:40:independent','direct:256:32:independent','720:128:32:shared','remux:32:32:independent'
./scripts/stress/run.ps1 -Binary cues -Cases 'mixed:12:60:independent','audio:12:40:independent','720:4:64:independent','480:5:40:independent','mixed:8:60:independent','audio:16:40:independent'
./scripts/stress/run.ps1 -Binary cues -Cases 'mixed:16:40:independent','mixed:12:64:independent','720:5:32:independent'
./scripts/stress/run.ps1 -Binary cues -Cases 'audio:14:40:independent','480:6:40:independent','720:5:64:independent','mixed:8:80:independent'
docker stop cf-stress-build
```
