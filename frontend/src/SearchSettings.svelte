<script lang="ts">
 import { onMount } from 'svelte'
 import { LoaderCircle, Search, Trash2 } from '@lucide/svelte'
 import * as Card from '$lib/components/ui/card/index.js'
 import { Badge } from '$lib/components/ui/badge/index.js'
 import { Button } from '$lib/components/ui/button/index.js'
 import { confirmDialog } from '$lib/components/ui/alert-dialog/index.js'
 import { qualities, preferences, searchSettings, searchStatus, type SearchConfiguration, type SearchChange, type SearchCall, type Preferences } from './lib/search-providers'

 let {call}:{call:SearchCall}=$props()
 let config=$state<SearchConfiguration>()
 let busy=$state(false)
 let error=$state('')
 let notice=$state('')
 const controller=new AbortController()

 async function load(change?:SearchChange){
  if(busy||controller.signal.aborted)return
  busy=true
  error=''
  notice=''
  try{
   const next=await searchSettings(call,controller.signal,change)
   if(!controller.signal.aborted){
    config=next
    if(change)notice='clearCache' in change?'Search cache cleared.':'Search preferences saved.'
   }
  }catch(e){
   if(!controller.signal.aborted)error=(e as Error).message
  }finally{busy=false}
 }
 function save(change:Partial<Preferences>){
  if(config)void load(preferences(config,change))
 }
 async function clearCache(){
  if(await confirmDialog({
   title:'Clear search cache?',
   description:'Cloudflix will remove saved results for everyone on this server. Downloads and preferences will stay intact.',
   confirmLabel:'Clear cache'
  }))await load({clearCache:true})
 }
 onMount(()=>{
  void load()
  return ()=>controller.abort()
 })
</script>

{#snippet toggle(key:'enabled'|'preferDirect'|'hideUnseeded',label:string,detail:string)}
 {#if config}
  <div class="preference">
   <div>
    <strong>{label}</strong>
    <p id={'explain-'+key}>{detail}</p>
   </div>
   <button class="switch" role="switch" aria-label={label} aria-describedby={'explain-'+key} aria-checked={config[key]}
    disabled={busy} onclick={()=>config&&save({[key]:!config[key]})}><span></span></button>
  </div>
 {/if}
{/snippet}

<Card.Root class="settings-panel search-settings" aria-label="Cloudflix Search">
 <div class="settings-panel-header">
  <div class="settings-panel-icon"><Search size={21}/></div>
  <div class="settings-panel-intro">
   <h2>Cloudflix Search</h2>
   <p>Downloader searches TMDB as you type. Selecting a movie sends its title and year to Knaben for magnet links.</p>
  </div>
  {#if config}
   <Badge variant="outline" class={'integration-status'+(config.enabled&&config.health==='healthy'?' configured':'')}>
    {config.enabled?'●':'○'} {searchStatus(config)}
   </Badge>
  {/if}
 </div>
 {#if config}
  <div class="preferences">
   {@render toggle('enabled','Online search','You can always paste a magnet link.')}
   <div class="preference quality">
    <label for="preferred-search-quality">Preferred quality</label>
    <select id="preferred-search-quality" value={config.preferredQuality} disabled={busy}
     onchange={event=>{
      const value=event.currentTarget.value as Preferences['preferredQuality']
      event.currentTarget.value=config?.preferredQuality??'auto'
      save({preferredQuality:value})
     }}>
     <option value="auto">Automatic</option>
     {#each qualities as quality}<option value={quality}>{quality}</option>{/each}
    </select>
   </div>
   {@render toggle('preferDirect','Prefer direct play','Favor releases likely to play without conversion.')}
   {@render toggle('hideUnseeded','Hide releases without seeders','Skip releases reporting zero seeders.')}
  </div>
  <div class="cache">
   <div>
    <strong>Search cache</strong>
    <p>{config.cacheEntries===1?'1 saved search':config.cacheEntries+' saved searches'} · Saved results can be used when live search is unavailable.</p>
   </div>
   <Button variant="outline" disabled={busy||!config.cacheEntries} onclick={clearCache}><Trash2 size={16}/> Clear search cache</Button>
  </div>
 {:else if busy}
  <p class="message" role="status"><LoaderCircle class="spin" size={16}/>Loading search settings…</p>
 {/if}
 {#if error}
  <p class="message error" role="alert">{error} <button onclick={()=>load()}>Reload settings</button></p>
 {:else if notice}
  <p class="sr-only" role="status">{notice}</p>
 {/if}
</Card.Root>

<style>
 :global(.search-settings) { grid-column: 1 / -1; }
 .preferences { display: grid; grid-template-columns: repeat(2,minmax(0,1fr)); column-gap: 32px; margin-top: 16px; }
 .preference,.cache { display: flex; align-items: center; justify-content: space-between; gap: 12px; min-width: 0; border-top: 1px solid var(--border); padding: 13px 0; }
 .quality,.cache,.message { flex-wrap: wrap; }
 strong,label { font-size: 14px; line-height: 1.4; font-weight: 650; }
 .preference p,.cache p,.message { margin: 3px 0 0; color: var(--muted-foreground); font-size: 13px; line-height: 1.5; }
 .switch { display: grid; place-items: center; width: 44px; height: 44px; flex: none; border-radius: 22px; }
 .switch span { display: flex; align-items: center; width: 38px; height: 22px; border-radius: 999px; background: var(--input); padding: 3px; }
 .switch span::before { content: ''; width: 16px; height: 16px; border-radius: 50%; background: var(--foreground); }
 .switch[aria-checked=true] span { background: var(--primary); justify-content: flex-end; }
 .switch[aria-checked=true] span::before { background: var(--primary-foreground); }
 select { min-height: 40px; border-radius: 20px; border: 1px solid var(--border); padding-inline: 12px; background: var(--card); color: var(--foreground); font-weight: 600; font-size: 14px; }
 button:disabled,select:disabled { opacity: .6; }
 .cache { padding-bottom: 0; }
 .cache div { flex: 1 1 275px; }
 .cache :global(button) { min-height: 40px; }
 .message { display: flex; align-items: center; gap: 8px; margin-top: 12px; }
 .error { color: var(--warning); }
 .error button { color: var(--primary); text-decoration: underline; text-underline-offset: 3px; font-weight: 650; }
 @media(max-width: 800px){
  .preferences { grid-template-columns: minmax(0,1fr); }
  select,.cache :global(button) { min-height: 44px; }
 }
 @media(max-width: 435px){
  select,.cache :global(button) { width: 100%; }
  select { font-size: 16px; }
 }
</style>
