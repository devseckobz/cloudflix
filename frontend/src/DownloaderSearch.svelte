<script lang="ts">
 import { onDestroy } from 'svelte'
 import { ChevronRight, Copy, Download, Film, LoaderCircle, Search, X } from '@lucide/svelte'
 import * as Dialog from '$lib/components/ui/dialog/index.js'
 import { findTitles, findSources, uniqueSources, rankSources, filterSources, onlineTitle, playbackHint } from './lib/live-search.js'
 import { qualities, searchSettings, type SearchCall, type SearchConfiguration } from './lib/search-providers'

 type Movie={title:string,originalTitle?:string,year?:string,poster?:string,rating?:number,genre?:string}
 type Source={title:string,hash:string,magnet:string,size?:number,seeders?:string,provider?:string,quality?:string,codec?:string,audio?:string,score?:number,playback?:string,published?:number}
 type Page<T>={results?:T[],unconfigured?:boolean,error?:boolean,stale?:boolean,cachedAt?:number}
 let {existing,call,request,copy,choose,settings,formatBytes,busy,configured}:{
  existing:Set<string>,busy:boolean,configured:boolean,call:SearchCall,
  request:(source:string,query:string,signal:AbortSignal,original?:string)=>Promise<Page<Movie|Source>>,
  copy:(title:string,magnet:string)=>void,
  choose:(choice:{title:string,magnet:string,signal:AbortSignal})=>Promise<boolean|undefined>,
  settings:()=>void,formatBytes:(size:number)=>string
 }=$props()

 let query=$state('')
 let field:HTMLInputElement
 let config=$state<SearchConfiguration>()
 let configError=$state(false)
 let configRetry=$state(0)
 let matches=$state<Page<Movie>>()
 let movie=$state<Movie>()
 let sources=$state<Page<Source>>()
 let quality=$state('')
 let showUnseeded=$state(false)
 let sort=$state('best')
 let list=$state<HTMLDivElement>()
 let titleRetry=$state(0)
 let sourceRetry=$state(0)
 let opener:HTMLButtonElement|undefined
 let selection:AbortController|undefined
 const title=$derived(onlineTitle(query))
 const hits=$derived(config?rankSources(uniqueSources(sources?.results),config) as Source[]:[])
 const availableQualities=$derived(qualities.filter(value=>hits.some(hit=>hit.quality===value)))
 const hideZero=$derived(!!config?.hideUnseeded&&!showUnseeded)
 const visible=$derived(filterSources(hits,quality,'best',hideZero) as Source[])
 const filtered=$derived(filterSources(visible,'',sort) as Source[])
 const recommended=$derived(visible.find(hit=>(hit.score??0)>0&&!existing.has(hit.hash)&&hit.seeders!=='0'))
 const hiddenZero=$derived(hideZero&&hits.some(hit=>hit.seeders==='0'))
 const releaseDate=new Intl.DateTimeFormat(undefined,{dateStyle:'medium'})

 $effect(()=>{
  configRetry
  const controller=new AbortController()
  configError=false
  searchSettings(call,controller.signal).then(result=>{
   if(!controller.signal.aborted)config=result
  }).catch(()=>{
   if(!controller.signal.aborted)configError=true
  })
  return ()=>controller.abort()
 })
 $effect(()=>{
  titleRetry
  matches=undefined
  if(configured&&config?.enabled)return findTitles(title,request,(page:Page<Movie>)=>matches=page)
 })
 $effect(()=>{
  sourceRetry
  sources=undefined
  if(movie)return findSources(movie,request,(page:Page<Source>)=>sources=page)
 })
 function clear(){
  query=''
  field.focus()
 }
 function open(hit:Movie,button:HTMLButtonElement){
  opener=button
  quality=''
  showUnseeded=false
  sort='best'
  selection=new AbortController()
  movie=hit
 }
 function close(){
  selection?.abort()
  selection=undefined
  movie=undefined
 }
 function retrySources(){
  quality=''
  sourceRetry++
  list?.scrollTo(0,0)
 }
 onDestroy(()=>selection?.abort())
 async function download(hit:Source){
  const signal=selection?.signal
  if(!signal||busy)return
  if(await choose({title:hit.title,magnet:hit.magnet,signal})&&!signal.aborted)close()
 }
</script>

<div class="movie-lookup" role="search" aria-label="Find a movie to download">
 <Search size={18} aria-hidden="true"/>
 <input type="text" aria-label="Search TMDB movies" placeholder="Search TMDB by movie title" maxlength="100" autocomplete="off"
  enterkeyhint="search" disabled={!configured||!config?.enabled} bind:this={field} bind:value={query}
  onkeydown={event=>{if(event.key==='Escape')clear()}}/>
 {#if query}<button aria-label="Clear movie search" onclick={clear}><X size={18}/></button>{/if}
</div>

{#if configured}
 {#if configError}
  <p class="hint" role="alert">Couldn’t load search settings. <button class="link" onclick={()=>configRetry++}>Retry</button></p>
 {:else if !config}
  <p class="hint" role="status">Loading search settings…</p>
 {:else if !config.enabled}
  <p class="hint">Online search is off. <button class="link" onclick={settings}>Open Settings</button></p>
 {:else if !query.trim()}
  <p class="hint">Select a movie to see available magnet sources.</p>
 {:else if !title}
  <p class="hint">Enter at least three characters of a movie title.</p>
 {:else if !matches}
  <p class="hint" role="status"><LoaderCircle class="spin" size={16}/>Searching TMDB…</p>
 {:else if matches.unconfigured}
  <p class="hint">Connect TMDB to search. <button class="link" onclick={settings}>Open Settings</button></p>
 {:else if matches.error}
  <p class="hint" role="status">TMDB is unavailable. <button class="link" onclick={()=>titleRetry++}>Retry</button></p>
 {:else if !matches.results?.length&&!matches.stale}
  <p class="hint" role="status">No movies found on TMDB. Try a different title or year.</p>
 {:else}
  {#if matches.stale}
   <p class="hint saved" role="status">TMDB is unavailable. {matches.results?.length?'Showing saved movies.':'No saved matches.'} <button class="link" onclick={()=>titleRetry++}>Retry</button></p>
  {/if}
  <section class="title-grid" aria-label="TMDB results">
   {#each matches.results??[] as hit}
    <button class="title-hit" aria-haspopup="dialog" aria-label={['Show sources for',hit.title,hit.year].filter(Boolean).join(' ')} onclick={event=>open(hit,event.currentTarget)}>
     <span class="art">
      <Film size={20}/>
      {#if hit.poster}<img loading="lazy" alt="" src={'https://image.tmdb.org/t/p/w92'+hit.poster} onerror={event=>event.currentTarget.setAttribute('hidden','')}/>{/if}
     </span>
     <span class="name"><strong>{hit.title}</strong>
      <small>{[hit.year,hit.genre,hit.rating?'★ '+hit.rating.toFixed(1):''].filter(Boolean).join(' · ')}</small>
     </span>
     <ChevronRight size={18} aria-hidden="true"/>
    </button>
   {/each}
  </section>
 {/if}
{/if}

<Dialog.Root open={!!movie} onOpenChange={value=>{if(!value)close()}}>
 {#if movie}
  <Dialog.Content class="source-dialog" showCloseButton={false} onCloseAutoFocus={event=>{event.preventDefault();opener?.focus({preventScroll:true})}}>
   <header>
    <div class="name">
     <Dialog.Title title={movie.title}>{movie.title}{movie.year?' ('+movie.year+')':''}</Dialog.Title>
     <Dialog.Description>Magnet sources{hits.length?' · '+filtered.length+' of '+hits.length:''}</Dialog.Description>
    </div>
    <button class="icon" aria-label="Close sources" onclick={close}><X size={19}/></button>
   </header>
   <div class="source-controls" hidden={!hits.length}>
    {#if hits.length}
     <div class="filters" role="group" aria-label="Filter by video quality">
      {#each ['',...availableQualities] as value}
       <button aria-pressed={quality===value} onclick={()=>{quality=value;list?.scrollTo(0,0)}}>{value||'All'}</button>
      {/each}
     </div>
     <select aria-label="Sort magnet sources" bind:value={sort} onchange={()=>list?.scrollTo(0,0)}>
      <option value="best">Best match</option>
      <option value="seeds">Most seeders</option>
      <option value="quality">Highest quality</option>
      <option value="playback">Best playback</option>
      <option value="newest">Newest release</option>
      <option value="small">Smallest first</option>
      <option value="large">Largest first</option>
     </select>
    {/if}
   </div>
   <div class="source-list" bind:this={list}>
    {#if !sources}
     <p class="hint" role="status"><LoaderCircle class="spin" size={16}/>Finding sources…</p>
    {:else if sources.unconfigured}
     <p class="hint" role="status">Online search is off. <button class="link" onclick={()=>{close();settings()}}>Open Settings</button></p>
    {:else if sources.error}
     <p class="hint" role="alert">Live search is unavailable. <button class="link" onclick={retrySources}>Retry</button></p>
    {:else if sources.stale}
     <p class="hint saved" role="status">Live search is unavailable. {hits.length?'Showing saved results':'No saved matches'}{sources.cachedAt?' from '+new Date(sources.cachedAt*1000).toLocaleString():''}. <button class="link" onclick={retrySources}>Retry</button></p>
    {:else if !hits.length}
     <p class="hint" role="status">No magnet sources found. Try another movie or paste a magnet link.</p>
    {/if}
    {#each filtered as hit (hit.hash)}
     {@const sourceLabel=hit.title+' · '+hit.hash.slice(0,8)}
     {@const playback=playbackHint(hit.playback)}
     <article>
      <div class="name">
       {#if hit===recommended||hit.quality||hit.codec||hit.audio||playback}
        <div class="tags">
         {#if hit===recommended}<span class="best">Recommended</span>{/if}
         {#if hit.quality}<span>{hit.quality}</span>{/if}
         {#if hit.codec}<span>{hit.codec}</span>{/if}
         {#if hit.audio}<span>{hit.audio}</span>{/if}
         {#if playback}<span class:direct={hit.playback==='direct'}>{playback}</span>{/if}
        </div>
       {/if}
       <strong>{hit.title}</strong>
       <small>
        {hit.provider||'Knaben'}
        {#if hit.size} · {formatBytes(hit.size)}{/if}
        {#if hit.seeders} · {hit.seeders} {hit.seeders==='1'?'seeder':'seeders'}{/if}
        {#if hit.published} · {releaseDate.format(hit.published*1000)}{/if}
       </small>
      </div>
      <div class="actions">
       <button class="icon" aria-label={'Copy magnet for '+sourceLabel} title="Copy magnet" onclick={()=>copy(hit.title,hit.magnet)}><Copy size={16}/></button>
       {#if existing.has(hit.hash)}
        <small>Already added</small>
       {:else}
        <button class="queue" disabled={busy} aria-label={'Download '+sourceLabel} onclick={()=>download(hit)}><Download size={16}/>Download</button>
       {/if}
      </div>
     </article>
    {/each}
    {#if hiddenZero}
     <p class="hint" role="status">{!filtered.length?'No matches with these filters. ':''}Releases without seeders are hidden. <button class="link" onclick={()=>{showUnseeded=true;list?.scrollTo(0,0)}}>Show hidden releases</button></p>
    {:else if hits.length&&!filtered.length}
     <p class="hint" role="status">No matches at this quality. <button class="link" onclick={()=>quality=''}>Show all</button></p>
    {/if}
   </div>
   <small class="note">Playback labels are estimates. Check the release title and only download movies you’re authorized to use.</small>
  </Dialog.Content>
 {/if}
</Dialog.Root>

<style>
 .movie-lookup,.title-hit,header,article,.actions,.hint,.icon,.queue { display: flex; align-items: center; gap: 12px; }
 .movie-lookup { background: var(--background); color: var(--muted-foreground); border: 1px solid var(--input); border-radius: 24px; padding: 0 3px 0 15px; gap: 9px; }
 .movie-lookup:focus-within { border-color: var(--primary); }
 input { flex: 1; min-width: 0; font-size: 16px; height: 46px; color: var(--foreground); outline: none; }
 .movie-lookup button,.icon { width: 44px; height: 44px; flex: none; display: grid; place-items: center; border-radius: 50%; }
 .title-grid { display: grid; grid-template-columns: repeat(3,minmax(0,1fr)); column-gap: 22px; margin-top: 16px; }
 .title-hit,article { text-align: left; padding: 12px 0; border-top: 1px solid var(--border); min-width: 0; }
 .title-hit :global(svg) { flex: none; color: var(--muted-foreground); }
 .title-hit:hover strong,.title-hit:hover :global(svg),.link { color: var(--primary); }
 .art { width: 44px; height: 66px; flex: none; display: grid; place-items: center; position: relative; background: var(--background); border-radius: 7px; overflow: hidden; }
 img { position: absolute; inset: 0; width: 100%; height: 100%; object-fit: cover; }
 .name { min-width: 0; flex: 1; overflow-wrap: anywhere; }
 strong { display: block; font-size: 15px; line-height: 1.35; margin-bottom: 4px; }
 small,.hint { color: var(--muted-foreground); font-size: 13px; }
 .hint { margin: 10px 0 0; gap: 7px; flex-wrap: wrap; }
 .saved { color: var(--warning); }
 .tags .direct { color: var(--success); }
 .link { min-height: 40px; }
 .source-list .hint { padding-bottom: 12px; }
 :global([data-slot="dialog-content"].source-dialog) {
  max-width: min(720px,100vw - 24px);
  max-height: 90dvh;
  overflow: auto;
  padding: 0;
  gap: 0;
  grid-template-columns: minmax(0,1fr);
  grid-template-rows: auto auto minmax(0,1fr) auto;
 }
 header,.note { padding: 18px 22px; }
 header { background: var(--card); border-bottom: 1px solid var(--border); }
 header :global([data-slot="dialog-title"]) {
  font-size: 21px;
  line-height: 1.2;
  display: -webkit-box;
  -webkit-box-orient: vertical;
  -webkit-line-clamp: 3;
  line-clamp: 3;
  overflow: hidden;
 }
 header :global([data-slot="dialog-description"]) { margin-top: 4px; color: var(--primary); }
 .source-controls:not([hidden]),.filters,.tags { display: flex; align-items: center; flex-wrap: wrap; gap: 5px; }
 .source-controls:not([hidden]) { justify-content: space-between; padding: 10px 22px; border-bottom: 1px solid var(--border); }
 .filters button,.source-controls select { font-size: 13px; border-radius: 22px; padding: 0 12px; color: var(--muted-foreground); min-height: 36px; font-weight: 600; }
 .filters button[aria-pressed="true"] { background: var(--primary); color: var(--primary-foreground); }
 .filters button[aria-pressed="false"]:hover { background: var(--accent); }
 .source-controls select { background: var(--card); border: 1px solid var(--border); color: var(--foreground); }
 .tags { margin-bottom: 5px; }
 .tags span { font-size: 11px; font-weight: 650; color: var(--muted-foreground); background: var(--secondary); padding: 2px 6px; border-radius: 5px; }
 .tags .best { color: var(--primary); background: color-mix(in oklch,var(--primary) 12%,transparent); }
 .source-list { grid-row: 3; padding: 0 22px; overflow-y: auto; overscroll-behavior: contain; }
 .source-list .hint { overflow-wrap: anywhere; }
 article:first-child { border: none; }
 .icon { color: var(--primary); border: 1px solid var(--border); }
 .icon:hover { background: var(--accent); }
 .actions,.queue { gap: 7px; }
 .queue { justify-content: center; min-height: 44px; border-radius: 24px; font-size: 13px; font-weight: 700; padding-inline: 15px; color: var(--primary-foreground); background: var(--primary); }
 .queue:hover { filter: brightness(1.08); }
 .queue:disabled { opacity: .55; }
 .note { grid-row: 4; border-top: 1px solid var(--border); font-size: 12px; }
 @media(max-width: 1000px){ .title-grid { grid-template-columns: repeat(2,minmax(0,1fr)); } }
 @media(max-width: 650px){
  .source-controls:not([hidden]) { padding: 8px 14px; }
  .filters { gap: 2px; }
  .filters button { font-size: 12px; padding: 0 8px; min-height: 44px; }
  .source-controls select { min-height: 44px; }
  .title-grid { grid-template-columns: minmax(0,1fr); }
  header,.note { padding: 14px; }
  .source-list { padding: 0 14px; }
  article { align-items: stretch; flex-direction: column; gap: 9px; }
  .actions { flex-direction: row-reverse; }
  .queue { flex: 1; }
 }
 @media(max-width: 460px){
  .filters { width: 100%; }
  .filters button { padding: 0 4px; flex: 1; }
  .source-controls select { width: 100%; }
 }
 @media(max-height: 500px){
  :global([data-slot="dialog-content"].source-dialog) { display: block; }
  .source-list { overflow: visible; }
  header { padding-block: 10px; }
 }
</style>
