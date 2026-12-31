<script lang="ts">
 import { ArrowRight, Copy, Download, Film, LoaderCircle, X } from '@lucide/svelte'
 import { onlineTitle, scheduleSearch } from './lib/live-search.js'

 type Source='tmdb'|'archive'|'indexer'
 type Hit={title:string,year?:string,poster?:string,rating?:number,genre?:string,magnet?:string,hash?:string,archiveId?:string,size?:number,seeders?:string}
 type Page={results?:Hit[],unconfigured?:boolean,error?:boolean}
 let {query,localCount,existing,request,copy,choose,settings,formatBytes,busy}:{
  query:string,localCount:number,existing:Set<string>,busy:boolean,
  request:(source:Source,query:string,signal:AbortSignal)=>Promise<Page>,
  copy:(title:string,magnet:string)=>void,choose:(title:string,magnet:string)=>void,
  settings:()=>void,formatBytes:(size:number)=>string
 }=$props()
 const title=$derived(onlineTitle(query))
 let tmdb=$state<Page>()
 let catalogs=$state<Partial<Record<Source,Page>>>({})
 let selection=$state('')
 let retry=$state(0)
 let expanded=$state(false)
 let panel=$state<HTMLElement>()
 const terms=$derived(selection||title)
 const sources:Source[]=['indexer','archive']
 const names={indexer:'Torznab',archive:'Internet Archive',tmdb:'TMDB'}
 const hits=$derived.by(()=>{
  const seen=new Set<string>()
  return sources.flatMap(source=>(catalogs[source]?.results??[]).flatMap(hit=>{
   if(!hit.hash||!hit.magnet||seen.has(hit.hash))return []
   seen.add(hit.hash)
   return [{...hit,hash:hit.hash,magnet:hit.magnet,source}]
  }))
 })
 const loading=$derived(sources.some(source=>!catalogs[source]))
 const failed=$derived(sources.filter(source=>catalogs[source]?.error))
 $effect(()=>{
  retry
  tmdb=undefined
  if(!title)return
  return scheduleSearch(title,['tmdb'],request,(_:Source,page:Page)=>tmdb=page)
 })
 $effect(()=>{
  retry
  catalogs={}
  if(!terms)return
  return scheduleSearch(terms,sources,request,(source:Source,page:Page)=>catalogs[source]=page,selection?0:220)
 })
 function refine(hit:Hit){
  selection=[hit.title,hit.year].filter(Boolean).join(' ')
  panel?.focus({preventScroll:true})
  panel?.scrollIntoView({block:'nearest'})
 }
</script>

{#if title}
 <section class="online-search" id="online-results" aria-label="Online results">
  {#if !localCount}
   <p class="missing">No matches in your library</p>
  {/if}
  <div class="sources">
   <section>
    <h2>TMDB <span>Movies</span></h2>
    {#if !tmdb}
     <p role="status"><LoaderCircle class="spin" size={16}/>Searching TMDB…</p>
    {:else if tmdb.unconfigured}
     <p>Connect TMDB to see movie matches and enable downloads.</p>
     <button class="link" onclick={settings}>Open Settings <ArrowRight size={16}/></button>
    {:else if tmdb.error}
     <p role="status">TMDB is unavailable. <button class="link" onclick={()=>retry++}>Retry</button></p>
    {:else if !tmdb.results?.length}
     <p role="status">No matching titles on TMDB.</p>
    {:else}
     {#each tmdb.results as hit,i}
      <button class="title-hit" class:extra={i>=3&&!expanded} aria-label={'Find magnets for '+hit.title+' '+(hit.year??'')} onclick={()=>refine(hit)}>
       <span class="art">
        <Film size={20}/>
        {#if hit.poster}<img loading="lazy" alt="" src={'https://image.tmdb.org/t/p/w92'+hit.poster} onerror={event=>event.currentTarget.setAttribute('hidden','')}/>{/if}
       </span>
       <span class="name"><strong>{hit.title}</strong>
        <small>{[hit.year,hit.genre,hit.rating?'★ '+hit.rating.toFixed(1):''].filter(Boolean).join(' · ')}</small>
       </span>
       <span class="link">Find magnets <ArrowRight size={15}/></span>
      </button>
     {/each}
     {#if tmdb.results.length>3}<button class="link more" aria-expanded={expanded} onclick={()=>expanded=!expanded}>{expanded?'Show fewer movies':'Show all movies'}</button>{/if}
    {/if}
   </section>
   <section bind:this={panel} tabindex="-1" aria-label="Magnet links">
    <h2>Magnet links {#if hits.length}<span>{hits.length}</span>{/if}</h2>
    {#if selection}
     <button class="refine" onclick={()=>selection=''} aria-label="Clear movie filter">{selection}<X size={15}/></button>
    {/if}
    {#if loading}<p role="status"><LoaderCircle class="spin" size={16}/>Finding magnets…</p>{/if}
    {#each hits as hit (hit.hash)}
     <div class="magnet-hit">
      <div class="name">
       <strong>{hit.title}</strong>
       <small>
        {#if hit.archiveId}<a href={'https://archive.org/details/'+hit.archiveId} target="_blank" rel="noopener noreferrer">Internet Archive</a>{:else}{names[hit.source]}{/if}
        {#if hit.year} · {hit.year}{/if}
        {#if hit.size} · {formatBytes(hit.size)}{/if}
        {#if hit.seeders} · {hit.seeders} seeds{/if}
       </small>
      </div>
      <div class="actions">
       <button class="copy" class:wide={tmdb?.unconfigured} aria-label={'Copy magnet for '+hit.title} title="Copy magnet" onclick={()=>copy(hit.title,hit.magnet)}><Copy size={16}/>{#if tmdb?.unconfigured}Copy magnet{/if}</button>
       {#if existing.has(hit.hash)}
        <small>Already added</small>
       {:else if !tmdb?.unconfigured}
        <button class="queue" disabled={busy} aria-label={'Download '+hit.title} onclick={()=>choose(hit.title,hit.magnet)}><Download size={16}/>Download</button>
       {/if}
      </div>
     </div>
    {/each}
    {#if !loading&&!hits.length&&!failed.length}
     <p role="status">No magnets found. Try a shorter title or add a magnet manually.</p>
    {/if}
    {#if failed.length}
     <p role="status">{failed.map(source=>names[source]).join(' and ')} unavailable. <button class="link" onclick={()=>retry++}>Retry</button></p>
    {/if}
    <small class="note">Only download movies you’re authorized to use. Check the title and source before adding.</small>
   </section>
  </div>
 </section>
{:else if !localCount}
 <p class="missing">No matches in your library. Enter at least three characters of a movie title to search online.</p>
{/if}

<style>
 .online-search { margin: 12px 0 28px; }
 .sources { display: grid; grid-template-columns: minmax(0, 4fr) minmax(0, 5fr); gap: clamp(24px,4vw,72px); }
 .sources section { min-width: 0; outline: none; scroll-margin: 16px; }
 h2 { font-size: clamp(20px,2vw,26px); font-weight: 750; letter-spacing: -.04em; margin-bottom: 8px; }
 h2 span { color: var(--muted-foreground); font-size: 13px; letter-spacing: 0; font-weight: 500; margin-left: 5px; }
 p,.missing { color: var(--muted-foreground); font-size: 14px; display: flex; gap: 8px; align-items: center; padding: 12px 0; }
 .missing { margin-bottom: 14px; }
 .title-hit,.magnet-hit { display: flex; width: 100%; align-items: center; text-align: left; gap: 14px; min-height: 86px; padding-block: 12px; border-top: 1px solid var(--border); }
 .title-hit:hover strong,a:hover { color: var(--primary); }
 .art { width: 42px; height: 62px; flex: none; display: grid; place-items: center; position: relative; background: var(--card); border-radius: 6px; color: var(--muted-foreground); overflow: hidden; }
 img { position: absolute; inset: 0; width: 100%; height: 100%; object-fit: cover; }
 .name { min-width: 0; flex: 1; }
 strong { display: block; overflow-wrap: anywhere; font-size: 15px; line-height: 1.35; }
 small { color: var(--muted-foreground); font-size: 12.5px; }
 a { text-decoration: underline; text-underline-offset: 3px; }
 .actions,.actions button,.link,.refine { display: inline-flex; align-items: center; justify-content: center; gap: 7px; font-size: 13px; font-weight: 650; min-height: 44px; }
 .link,.copy,.refine { color: var(--primary); }
 .actions button,.refine { border-radius: 24px; }
 .queue,.refine { padding-inline: 15px; background: var(--secondary); }
 .queue { color: var(--primary-foreground); background: var(--primary); }
 .copy { width: 44px; border: 1px solid var(--border); }
 .copy.wide { width: auto; padding-inline: 13px; }
 .more { display: none; }
 .copy:hover,.refine:hover { background: var(--accent); }
 .note { display: block; margin-top: 14px; }
 .refine { margin-bottom: 12px; max-width: 100%; overflow-wrap: anywhere; }
 .refine :global(svg) { flex: none; }
 @media(max-width: 980px){
  .extra { display: none; }
  .more { display: inline-flex; }
  .sources { grid-template-columns: minmax(0,1fr); }
  .title-hit,.magnet-hit { gap: 10px; }
 }
 @media(max-width: 520px){
  .magnet-hit { align-items: flex-start; flex-direction: column; }
  .actions { flex-direction: row-reverse; }
  .title-hit .link { font-size: 0; gap: 0; }
 }
</style>
