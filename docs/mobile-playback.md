# Phone layout and playback verification

Tested on 17 December 2026 with ego-browser Chromium and the built Svelte
bundle embedded in a Linux amd64 Docker server. The server used the release
FFmpeg payload. The test library contained long titles and synthetic media.
These results describe desktop mobile emulation. A physical phone, Safari,
cellular handoffs and the production VPS remain untested.

## Playback

The original file played directly at first. The player now monitors startup
buffer growth and sustained waiting events. Auto can switch to on-demand HLS
at 480p or 360p. It leaves manual quality choices alone. Playback stays on the
lower setting until another selection or the next movie. Lower resolutions
trade server encoding work and picture detail for lower network demand.

Generate the test source with system FFmpeg in the test container.

```sh
ffmpeg -loglevel error -f lavfi -i testsrc2=size=1280x720:rate=24 \
 -f lavfi -i sine=frequency=220 -t 65 -threads 3 -c:v libx264 \
 -preset ultrafast -b:v 4500k -maxrate 4500k -bufsize 4500k \
 -pix_fmt yuv420p -c:a aac -movflags +faststart film.mp4
```

The test served the MP4 through a local authenticated library entry. These
ego-browser commands set the viewport and network for each sample.

```js
await p.cdp('Emulation.setDeviceMetricsOverride',{width:390,height:844,deviceScaleFactor:1,mobile:true})
await p.cdp('Network.enable',{})
await p.cdp('Network.setCacheDisabled',{cacheDisabled:true})
await p.cdp('Network.emulateNetworkConditions',{offline:false,latency:80,downloadThroughput:200000,uploadThroughput:100000})
```

The comparison started the clock before the movie click, muted playback,
called `video.play()` after metadata loaded and read
`await p.evaluate(()=>document.querySelector('video').currentTime)` at
24 seconds. The original reached 5.16 seconds. Auto reached 15.88 seconds
after switching to 360p. The initial stalls were still visible.

A separate 40-second run used the player's normal autoplay behavior.
The first `playing` event arrived at 6.95 seconds and the timeline reached
33.08 seconds with no later `waiting` event. This was a short sample on a
fixed link. It cannot establish whole-movie reliability.

With playback paused at 14 seconds, selecting 480p, 720p, 360p and Original
produced 854×480, 1280×720, 640×360 and 1280×720 frames. Each retained the
paused position. The UI test used a single audio track.

## Layout

The library, downloader and settings pages had matching viewport and document
widths at 320, 360, 390, 430, 568, 720, 844, 960 and 1440 CSS pixels.
The login form fit 320, 390, 568 and 1440 pixels.

The player had no internal overflow at 320×568, 390×844, 430×932, 568×320,
844×390, 960×480 and 1440×900. The smallest visible player action or select
was 44 pixels high on the phone layouts. At 844×390, the video element
changed from 802×195 to 650×390, with actions beside it. The 320×568
portrait video grew from 300×169 to 320×180.

## Follow-up checks

Auto now checks how much playable video has arrived 1.6 seconds after
metadata loads. On the same throttled link with normal autoplay, the
rebuilt player switched to 360p. The first `playing` event arrived at
5.57 seconds. At 40 seconds the timeline had reached 34.46 seconds with
no subsequent `waiting` event. This is one run per build. On an unthrottled
connection the player was still using the original 720p file after three
seconds. Switching between 480p, 720p, 360p and Original in landscape
preserved the paused position at 14 seconds.

The same seven player viewports still had no scroll overflow or off-screen
actions. At 320 pixels wide, Back closed the player, unlocked library
scrolling and focused the original card. Forward reopened the same movie.
Closing with the player button also restored the card and history state.

### Retried segments

The server can reuse up to 12 encoded segments, limited to 8 MiB of backing
buffers across all viewers. Entries are eligible for reuse for one minute.
The request still has to pass authentication, ownership and source revision
checks. The range test also runs with the converter slot occupied in
`TestCachedSegmentStillVerifiesMovie`.

With the fixture above, request the first 480p segment followed by five
retries from inside the server container. Set `base` to the local server,
`cookie` to a logged-in cookie jar and `hash` to the fixture's movie hash.

```sh
set -e
url="$base/api/playback/$hash/hls.m3u8?path=film.mp4&quality=480"
seg=$(curl -fsS -b "$cookie" "$url" | grep -m1 '^/api/')
test -n "$seg"
curl -fsS -b "$cookie" "$base$seg" -o /tmp/sample.ts
for i in 1 2 3 4 5; do
 curl -fsS -b "$cookie" -r 0-187 "$base$seg" -o /tmp/range.ts \
  -w 'range %{http_code} %{size_download} %{time_total}\n'
 cmp -n 188 /tmp/sample.ts /tmp/range.ts
done
```

All five responses in each run were HTTP 206 with matching bytes.
Median retry time on loopback was 155.894 ms before caching and 1.423 ms
afterwards. This measures a repeated range on a warm segment. A new
segment still needs an encode.
