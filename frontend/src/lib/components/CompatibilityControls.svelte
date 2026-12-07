<script lang="ts">
 import { Maximize2, Minimize2, Pause, Play, Volume2, VolumeX } from '@lucide/svelte'

 let {video, start, duration, formatTime, onseek, onfullscreen}: {
  video: HTMLVideoElement|null
  start: number
  duration: number
  formatTime: (position:number)=>string
  onseek: (position:number)=>void
  onfullscreen: ()=>void
 } = $props()

 let elapsed = $state(0)
 let paused = $state(true)
 let volume = $state(1)
 let muted = $state(false)
 let preview = $state<number|null>(null)
 let pendingTimelineClick=false
 const position = $derived(duration>0?Math.min(duration,preview??start+elapsed):start+elapsed)

 $effect(()=>{
  const element=video
  if(!element){elapsed=0;paused=true;return}
  const sync=()=>{
   elapsed=element.currentTime
   paused=element.paused||element.ended
   volume=element.volume
   muted=element.muted
  }
  const events=['timeupdate','loadedmetadata','play','pause','ended','volumechange']
  for(const event of events)element.addEventListener(event,sync)
  sync()
  return ()=>{for(const event of events)element.removeEventListener(event,sync)}
 })

 const togglePlayback=()=>{
  if(!video)return
  if(video.ended){onseek(0);return}
  if(video.paused)void video.play().catch(()=>{})
  else video.pause()
 }

 const commitSeek=(target:HTMLInputElement)=>{
  preview=null
  pendingTimelineClick=false
  onseek(target.valueAsNumber)
 }

 const resumeOnTimelineClick=()=>{
  // Clicking the current position may not fire change. Resume the existing
  // stream in that case instead of restarting it.
  if(!pendingTimelineClick)return
  pendingTimelineClick=false
  if(video?.ended){onseek(0);return}
  if(video?.paused)void video.play().catch(()=>{})
 }

 const cancelTimelinePreview=()=>{
  preview=null
  pendingTimelineClick=false
 }

 const setVolume=(target:HTMLInputElement)=>{
  if(!video)return
  video.volume=target.valueAsNumber
  video.muted=false
 }
</script>

<div class="cinema-stream-controls">
 <button type="button" onclick={togglePlayback} disabled={!video} aria-label={paused?'Play':'Pause'}>
  {#if paused}<Play size={17}/>{:else}<Pause size={17}/>{/if}
 </button>
 <input class="cinema-stream-seek" type="range" min="0" max={duration} step="0.1" value={position}
  disabled={duration<=0} aria-label="Seek" aria-valuetext={formatTime(position)+' of '+(duration?formatTime(duration):'unknown duration')}
  onpointerdown={()=>pendingTimelineClick=true} onclick={resumeOnTimelineClick}
  oninput={(event)=>preview=event.currentTarget.valueAsNumber} onchange={(event)=>commitSeek(event.currentTarget)}
  onblur={cancelTimelinePreview} onpointercancel={cancelTimelinePreview}/>
 <span class="cinema-stream-time">{formatTime(position)} / {duration?formatTime(duration):'--:--'}</span>
 <button type="button" onclick={()=>{if(video)video.muted=!muted}} disabled={!video} aria-label={muted?'Unmute':'Mute'}>
  {#if muted}<VolumeX size={17}/>{:else}<Volume2 size={17}/>{/if}
 </button>
 <input class="cinema-stream-volume" type="range" min="0" max="1" step="0.05" value={muted?0:volume}
  disabled={!video} aria-label="Volume" oninput={(event)=>setVolume(event.currentTarget)}/>
 <button type="button" onclick={onfullscreen} disabled={!video} aria-label="Toggle fullscreen">
  <span class="enter-fullscreen"><Maximize2 size={17}/></span>
  <span class="exit-fullscreen"><Minimize2 size={17}/></span>
 </button>
</div>

<style>
 .cinema-stream-controls {
  display: flex;
  align-items: center;
  flex: 0 0 auto;
  gap: 8px;
  padding: 6px 10px;
  color: white;
  background: #111;
  line-height: 1.3;
 }
 button {
  display: grid;
  place-items: center;
  flex: 0 0 32px;
  height: 32px;
  border-radius: 5px;
  color: inherit;
  cursor: pointer;
 }
 button:hover { background: #333; }
 button:disabled { opacity: .55; cursor: default; }
 :is(button, input):focus-visible { outline: 2px solid white; outline-offset: 2px; }
 input[type='range'] { accent-color: var(--primary); cursor: pointer; }
 .cinema-stream-seek { flex: 1; min-width: 0; }
 .cinema-stream-time { font-size: 12px; white-space: nowrap; font-variant-numeric: tabular-nums; }
 .cinema-stream-volume { width: clamp(30px, 9vw, 68px); }
 :global(.cinema-player-tv) .cinema-stream-controls { padding: 8px 14px; gap: 12px; }
 :global(.cinema-player-tv) button { height: 44px; flex-basis: 44px; }
 :global(.cinema-player-tv) .cinema-stream-time { font-size: 16px; }
 .exit-fullscreen { display: none; }
 :global(.cinema-video-frame:fullscreen) .enter-fullscreen { display: none; }
 :global(.cinema-video-frame:fullscreen) .exit-fullscreen { display: block; }
 @media (max-width: 420px) {
  .cinema-stream-controls { padding-inline: 6px; gap: 5px; }
 }
</style>
