import {readFileSync} from 'node:fs'
import {test} from 'node:test'
import assert from 'node:assert/strict'

const component=readFileSync(new URL('../src/App.svelte',import.meta.url),'utf8')
const footer=component.slice(component.indexOf(' {#if selected}'))

test('movie click opens integrated MP4 theater with fullscreen and captions',()=>{
 assert.match(component,/onclick=\{\(\)=>openMovie\(movie\)\}/)
 assert.match(footer,/<video[\s\S]*?controls[\s\S]*?autoplay[\s\S]*?playsinline/)
 assert.match(footer,/src=\{activeCompatibleStream\?undefined:playbackVideoURL\}/)
 assert.match(footer,/use:mountVideo=\{activeCompatibleStream\?/)
 assert.doesNotMatch(footer,/controls=\{!activeCompatibleStream\}/)
 assert.match(footer,/<track kind="subtitles"/)
 assert.match(footer,/src=\{sub\.src\}/)
 assert.match(component,/mediaURL\(selected\.hash,s\.path\)/)
 assert.match(footer,/onclick=\{enterFullscreen\}/)
 assert.match(component,/video\?\.pause\(\)/)
})

test('download manager displays rejected non-video torrents',()=>{
 assert.match(component,/m\.status==='rejected'/)
 assert.match(component,/torrent contains no \.mp4|Only MP4\/MKV movies and SRT subtitles/)
 assert.match(component,/m\.error/)
})

test('queued notification is a self-dismissing Sonner toast',()=>{
 // The hand-rolled notice/noticeTimer toast was replaced by Sonner, which owns
 // auto-dismissal, stacking and the aria-live region.
 assert.match(component,/import \{ Toaster, toast \} from '\$lib\/components\/ui\/sonner\/index\.js'/)
 assert.match(component,/<Toaster /)
 assert.match(component,/const notify=\(message:string\)=>toast\.success\(message\)/)
 assert.match(component,/notify\('Magnet queued/)
 assert.doesNotMatch(component,/noticeTimer/)
})

test('theater has just a compact title, video, subtitle info and fullscreen action',()=>{
 assert.match(footer,/class="cinema-player-heading"/)
 assert.match(footer,/class="cinema-video-frame"/)
 assert.match(footer,/class="cinema-player-toolbar"/)
 assert.match(footer,/class="cinema-fullscreen-button"/)
 assert.doesNotMatch(footer,/FILES ON YOUR SERVER/)
 assert.doesNotMatch(footer,/class="cinema-player-files"/)
 assert.doesNotMatch(footer,/NOW SHOWING/)
 assert.doesNotMatch(footer,/READY TO WATCH/)
})

test('theater ignores backdrop clicks and only its close button dismisses it',()=>{
 const backdrop=footer.match(/<div class="modal-backdrop cinema-player-backdrop"[^>]*>/)?.[0]
 assert.ok(backdrop,'theater backdrop must be present')
 assert.doesNotMatch(backdrop,/onclick=/)
 assert.match(footer,/<Button[^>]*class="cinema-player-close"[^>]*onclick=\{closeMovie\}[^>]*aria-label="Close player"/)
 assert.equal((footer.match(/onclick=\{closeMovie\}/g)||[]).length,1)
})

test('Escape dismisses the theater without touching the Files dialog',()=>{
 assert.match(component,/const handlePlayerKeys=\(event:KeyboardEvent\)=>\{/)
 assert.match(component,/if\(!selected\|\|!dialog\|\|fileViewer\)/)
 assert.match(component,/const back=key==='Escape'/)
 assert.match(component,/else closeMovie\(\)/)
 assert.match(component,/window\.addEventListener\('keydown',handlePlayerKeys\)/)
 assert.match(component,/window\.removeEventListener\('keydown',handlePlayerKeys\)/)
})

test('subtitle dropdown defaults to None and offers every track',()=>{
 // A 31-language release is unreadable as chips, so the picker is one dropdown
 // whose first option is None, which is also the default: no captions until the
 // viewer picks a language.
 assert.match(component,/const selectedSubtitle = \$derived\(findSavedCaption\(playbackTracks,playbackPreferences.caption\)\)/)
 assert.match(component,/const selectCaptionTrack=/)
 assert.match(component,/value==='none'\?-1:Number\(value\)/)
 assert.match(footer,/<Select\.Root/)
 assert.match(footer,/<Select\.Trigger class="cinema-caption-select"/)
 assert.match(footer,/<Select\.Item value="none">None<\/Select\.Item>/)
 assert.match(footer,/\{#each playbackTracks as sub,i \(sub\.path\)\}[\s\S]*<Select\.Item value=\{String\(i\)\}>/)
 assert.match(footer,/aria-label="Subtitles"/)
 assert.doesNotMatch(footer,/class="cinema-cc-button"/)
 assert.doesNotMatch(footer,/class="cinema-caption-languages"/)
 assert.match(footer,/onloadedmetadata=\{handleMetadata\}/)
 assert.match(footer,/onload=\{syncSubtitleTracks\}/)
})

test('MKV playback offers direct playback and streaming without a conversion action',()=>{
 assert.doesNotMatch(component,/prepareMKV|mkvPlaybackPoll|\/prepare['"]|cinema-player-preparing|Convert to MP4/i)
 assert.match(component,/selectedIsMKV/)
 assert.match(component,/playbackVideoURL/)
 assert.match(component,/mediaURL\(selected\.hash,selectedPlayback\.video\.path\)/)
 assert.match(component,/\/hls\.m3u8\?path=/)
 assert.match(footer,/onclick=\{downloadOriginal\}/)
 assert.match(footer,/onclick=\{\(\)=>startCompatibleStream\(\)\}/)
 assert.match(footer,/\{#each playbackTracks as sub,i \(sub\.path\)\}/)
})

test('theater handles audio automatically and only offers stream retry after an error',()=>{
 assert.doesNotMatch(footer,/Fix audio/i)
 assert.match(footer,/\{#if supportsCompatibleStream&&playbackError\}\s*<Button[^>]*cinema-stream-button/)
})

test('the player leaves buffering indicators to native controls and retains stall recovery',()=>{
 assert.match(footer,/onseeking=\{handlePlaybackLoading\}/)
 assert.match(footer,/onwaiting=\{handlePlaybackLoading\}/)
 assert.match(footer,/onseeked=\{handlePlaybackReady\}/)
 assert.match(footer,/onplaying=\{handlePlaybackReady\}/)
 assert.match(component,/event\.type==='waiting'.*scheduleRecovery\(video\)/)
 assert.doesNotMatch(footer,/cinema-playback-status|Loading seek position|Buffering video/)
})
