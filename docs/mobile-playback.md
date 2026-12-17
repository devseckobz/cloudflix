# Phone layout and playback verification

Tested on 17 December 2026 with ego-browser Chromium and the built Svelte
bundle embedded in a Linux amd64 Docker server. The server used the release
FFmpeg payload. The test library contained long titles and synthetic media.
These results describe desktop mobile emulation. A physical phone, Safari,
cellular handoffs and the production VPS remain untested.

## Playback before adaptive HLS

In v0.1.69 the original file played directly at first. Auto could switch to
on-demand HLS at 480p or 360p after a slow start or a sustained wait. The
player stayed on the lower setting until another selection or the next movie.
The adaptive HLS measurements below use the same fixture.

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

## v0.1.69 checks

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

## Adaptive playback follow-up

Auto now hands off to a multi-variant HLS playlist after a slow start or
repeated waits. It counts time spent fetching metadata toward the startup
check. A browser connection estimate, if available, can lower the first
variant. The HLS client then chooses segments at 240p, 360p, 480p or 720p.
Manual choices stay fixed. In hls.js, forward buffering is capped at about
40 seconds to limit speculative encoding on a slow or metered link.

### Throttled playback

The following samples used the 65-second fixture above with a 390×844
viewport. Run from the loaded library with the browser cache disabled.
Start the clock before clicking a card, use normal autoplay and record
video events in the capture phase because the initial handoff replaces
the video element.

```js
await p.cdp('Network.enable',{})
await p.cdp('Network.setCacheDisabled',{cacheDisabled:true})
await p.cdp('Network.emulateNetworkConditions',{offline:false,latency:100,downloadThroughput:81250,uploadThroughput:100000})
await p.evaluate(()=>{
 window.stats=[]
 window.start=performance.now()
 for(const event of ['waiting','playing','loadedmetadata','error','seeking']){
  document.addEventListener(event,e=>{
   if(e.target.tagName!=='VIDEO')return
   e.target.muted=true
   stats.push([event,performance.now()-start,e.target.currentTime])
  },true)
 }
})
await p.click('.movie-library-card >> nth=2')
await p.waitForFunction(()=>performance.now()-window.start>=40000,undefined,{timeout:45000})
console.log(await p.evaluate(()=>[stats,document.querySelector('video').currentTime]))
```

| 650 kbps, 100 ms latency | First playing | Later waiting events | Timeline at 40 s |
| --- | ---: | ---: | ---: |
| v0.1.69, 360p | 10.43 s | 5 | 22.50 s |
| Adaptive, 240p | 6.88 s | 0 | 33.20 s |

To simulate a browser without connection estimates, run the command below
on the local test page before the click. At the same 650 kbps limit,
starting the adaptive fallback at 360p yielded one more wait after startup
in 34 seconds. Starting at 240p after the original struggled yielded none
in 34 seconds. This simulates a missing API in Chromium, not Safari itself.

```js
await p.evaluate(()=>Object.defineProperty(navigator,'connection',{configurable:true,value:undefined})&&true)
```

The lower resolution sacrifices detail. A second profile at 80 ms latency
used 200,000 bytes/s, 81,250 after 15 seconds and 400,000 after 34 seconds.
Playback moved from 360p to 240p without a new waiting event over 57 seconds.
In a separate run going from 81,250 to 500,000 bytes/s at 15 seconds, the
player requested 360p and 480p playlists after starting at 240p. The visible
video reached 360p by 44 seconds. These short runs cannot predict long-term
cellular performance or the encoding capacity of a particular server.

At 568×320, selecting 240p, 360p, 480p, Auto, 720p and Original preserved
the paused position at 14 seconds. A backward seek in adaptive playback
resumed past the target at 320×568.

### Playlist delivery

To measure transfer size, generate a two-hour timeline with a gap between
two copies of the fixture. Use it only for manifest measurements. Register
`long.mp4` in the test library and use its authenticated URL below.

```sh
printf "file 'film.mp4'\nduration 7135\nfile 'film.mp4'\n" > playlist
ffmpeg -loglevel error -f concat -safe 0 -i playlist -c copy -movflags +faststart long.mp4
url="$base/api/playback/$hash/hls.m3u8?path=long.mp4&quality=480"
curl -fsS -b "$cookie" "$url" -o /tmp/raw
curl -fsS -b "$cookie" -H "Accept-Encoding: gzip" "$url" -o /tmp/packed
wc -c /tmp/raw /tmp/packed
gzip -dc /tmp/packed | cmp - /tmp/raw
```

The 1,800-segment playlist measured 306,782 bytes before compression
and 6,378 bytes with gzip. The decompressed bytes matched.

## Mobile follow-up with multiple tracks

The library fixture used 84 movies. At 320×568 one tap on Next previously
changed page 1 to page 3 and left the first card 1,198 pixels above the
viewport. After removing the extra click handler, Next went to page 2 and
Previous returned to page 1. The first card started 81 pixels from the top
after each change. The following browser check measured the pagination
strip at 320, 360, 370, 371, 390, 568 and 844 pixels wide. In each case all
visible buttons were 44 pixels wide and the strip had no horizontal overflow.

```js
await p.evaluate(()=>{
 const nav=document.querySelector('.library-bottom-pagination')
 const buttons=[...nav.querySelectorAll('button')].filter(b=>b.offsetHeight)
 return [nav.scrollWidth-nav.clientWidth,buttons.map(b=>b.offsetWidth)]
})
```

For the full toolbar, add an external English SRT and a second audio track
to the fixture. The subtitle and audio options were 44 pixels tall. At
568×320 the toolbar previously needed 112 pixels of vertical scrolling.
After placing the Download and Fullscreen icons side by side, no toolbar
scrolling was required at 320×568, 390×844, 568×320, 640×360, 844×390 or
932×430. Use the open player to check the remaining scroll distance.

```js
await p.evaluate(()=>{
 const bar=document.querySelector('.cinema-player-toolbar')
 return bar.scrollHeight-bar.clientHeight
})
```

Auto can now switch before direct playback receives metadata if the file
is at least 30 seconds long, its average bitrate is at least twice the
reported downlink, the estimate is at most 2 Mbps and metadata is still
missing after 900 ms. The optional poster request is skipped on a slow
link or when the browser requests reduced data usage.

Repeating the 40-second command above with the single-audio fixture at
650 kbps gave first playback at 5.79 seconds, zero later waits and 34.25
seconds of playback at the end. The previous adaptive build started at
6.88 seconds. These are single synthetic runs. At 1.6 Mbps and 80 ms
latency, metadata arrived at 677 ms and the usual startup check switched
to 360p. On an unthrottled connection the original 720p file remained
active after three seconds. Choosing Original during startup at 650 kbps
prevented any HLS requests over the four-second observation window.
