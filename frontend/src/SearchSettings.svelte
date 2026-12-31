<script lang="ts">
 import { onMount } from 'svelte'
 import { LoaderCircle, RefreshCw, Search } from '@lucide/svelte'
 import * as Card from '$lib/components/ui/card/index.js'
 import { Button } from '$lib/components/ui/button/index.js'
 import { confirmDialog } from '$lib/components/ui/alert-dialog/index.js'
 import type { SearchConfiguration } from './lib/search-providers'

 let {call}:{call:(path:string,method:string,data:object|undefined,signal:AbortSignal)=>Promise<SearchConfiguration>}=$props()
 let config=$state<SearchConfiguration>()
 let busy=$state(false)
 let error=$state('')
 let timer:ReturnType<typeof setTimeout>|undefined
 const controller=new AbortController()
 const health={unknown:'Not checked yet',healthy:'Healthy',degraded:'Recent error',cooldown:'Temporarily paused'}
 const kinds={archive:'Public catalog',open:'Local catalog',indexer:'Torznab',prowlarr:'Prowlarr'}
 const managed=$derived(config?.managed)
 const pending=$derived(managed?.state==='running')
 const providerTotal=$derived(config?.providers.filter(source=>source.enabled).length??0)

 async function load(data?:{id:string,enabled:boolean}|{action:string}){
  if(busy||controller.signal.aborted)return
  clearTimeout(timer)
  error=''
  busy=true
  try{
   const path=data&&'action' in data?'search-providers/managed':'search-providers'
   const result=await call(path,data?'POST':'GET',data,controller.signal)
   if(controller.signal.aborted)return
   if(!Array.isArray(result?.providers)||!result.managed)throw new Error('The server could not load search settings.')
   config=result
   if(result.managed.state==='running')timer=setTimeout(()=>void load(),2500)
  }catch(e){
   if(!controller.signal.aborted)error=(e as Error).message
  }finally{busy=false}
 }
 async function manage(action:'enable'|'disable'|'update'){
  const label={enable:'Enable',disable:'Disable',update:'Update'}[action]
  const ok=await confirmDialog({
   title:label+' managed Prowlarr?',
   description:{
    enable:'Cloudflix will install and start a local Prowlarr service. You can then configure its indexers.',
    disable:'The local Prowlarr service will stop. Other search providers will stay available.',
    update:'The local Prowlarr service may be temporarily unavailable during the update.'
   }[action],
   confirmLabel:label+' Prowlarr'
  })
  if(ok===true)await load({action})
 }
 onMount(()=>{
  void load()
  return ()=>{
   clearTimeout(timer)
   controller.abort()
  }
 })
</script>

<Card.Root class="settings-panel search-settings" aria-label="Search providers">
 <div class="settings-panel-header">
  <div class="settings-panel-icon"><Search size={21}/></div>
  <div class="settings-panel-intro">
   <h2>Search providers</h2>
   <p>Downloader checks enabled sources when you select a movie.</p>
  </div>
  <button class="refresh" disabled={busy} aria-label="Refresh search providers" title="Refresh search providers" onclick={()=>load()}>
   {#if busy}<LoaderCircle class="spin" size={17}/>{:else}<RefreshCw size={17}/>{/if}
  </button>
 </div>
 {#if error}
  <div class="notice" role="alert">{error} <button onclick={()=>load()}>Retry</button></div>
 {/if}
 {#if config&&managed}
  <div class="provider-grid">
   <section aria-label="Configured providers">
    <h3>Sources <span>{providerTotal} enabled</span></h3>
    {#each config.providers as source (source.id)}
     <div class="provider">
      <div>
       <strong>{source.name}</strong>
       <p>{source.managed?'Local service':kinds[source.kind]} · <span data-health={source.enabled?source.health:'off'}>{source.enabled?health[source.health]:'Off'}</span></p>
      </div>
      {#if !source.managed}
       <button class="switch" role="switch" aria-label={'Search '+source.name} aria-checked={source.enabled} disabled={busy||pending} onclick={()=>load({id:source.id,enabled:!source.enabled})}>
        <span></span>
       </button>
      {/if}
     </div>
    {/each}
    <p class="setup">To add more sources, configure Torznab or external Prowlarr profiles on the server. Their API keys stay on the server.</p>
   </section>
   <section aria-label="Managed Prowlarr">
    <h3>Managed Prowlarr {#if managed.version}<span>{managed.version}</span>{/if}</h3>
    {#if !managed.available}
     <p>{managed.message||'Run the latest Cloudflix installer to enable managed Prowlarr on this server.'}</p>
    {:else}
     {#if pending}
      <p class="pending" role="status"><LoaderCircle class="spin" size={16}/>{managed.message||'Applying changes…'}</p>
     {:else if managed.state==='error'}
      <p class="notice" role="alert">{managed.message||'Could not apply the change. Check your server and try again.'}</p>
     {:else if managed.enabled}
      <p>Enabled on this server. Configure your indexers in Prowlarr to include their releases in searches.</p>
     {:else}
      <p>Install and run Prowlarr on this server to search your own indexers alongside the built-in catalogs.</p>
     {/if}
     {#if !pending}
      <div class="buttons">
       {#if managed.enabled}
        <Button variant="outline" disabled={busy} onclick={()=>manage('update')}>Update Prowlarr</Button>
        <Button variant="outline" disabled={busy} onclick={()=>manage('disable')}>Disable</Button>
       {:else}
        <Button disabled={busy} onclick={()=>manage('enable')}>Enable Prowlarr</Button>
       {/if}
      </div>
     {/if}
     {#if managed.enabled}
      <details>
       <summary>How to open Prowlarr</summary>
       <p>On your computer, replace <code>user@server</code> with your SSH login and run this command.</p>
       <code class="command">ssh -L 19696:127.0.0.1:19696 user@server</code>
       <p>Keep the connection open and visit <a href="http://127.0.0.1:19696" target="_blank" rel="noopener noreferrer">http://127.0.0.1:19696</a> in your browser.</p>
      </details>
     {/if}
    {/if}
   </section>
  </div>
 {:else if busy}
  <p role="status" class="setup">Loading providers…</p>
 {/if}
</Card.Root>

<style>
 :global(.search-settings) { grid-column: 1 / -1; }
 .refresh,.switch { display: grid; place-items: center; width: 44px; min-height: 44px; color: var(--primary); flex: none; }
 .refresh { grid-column: 3; grid-row: 1; justify-self: end; }
 .provider-grid { display: grid; grid-template-columns: repeat(2,minmax(0,1fr)); gap: 26px; margin-top: 18px; }
 h3,.provider,.buttons,.pending { display: flex; align-items: center; gap: 10px; }
 h3 { font-size: 16px; font-weight: 700; margin: 0 0 10px; flex-wrap: wrap; }
 h3 span { font-size: 12px; font-weight: 500; color: var(--muted-foreground); }
 .provider { border-top: 1px solid var(--border); justify-content: space-between; padding: 9px 0; }
 strong { font-weight: 650; }
 p,.notice { font-size: 13px; line-height: 1.55; margin: 0; color: var(--muted-foreground); }
 .provider p { font-size: 12px; margin-top: 2px; }
 .setup,.buttons,.notice { margin-top: 12px; }
 [data-health="healthy"] { color: var(--success); }
 [data-health="degraded"],[data-health="cooldown"],.notice { color: var(--warning); }
 .switch span { display: flex; align-items: center; width: 38px; height: 22px; border-radius: 999px; background: var(--input); padding: 3px; }
 .switch span::before { content: ''; width: 16px; height: 16px; border-radius: 50%; background: var(--foreground); }
 .switch[aria-checked=true] span { background: var(--primary); justify-content: flex-end; }
 .switch[aria-checked=true] span::before { background: var(--primary-foreground); }
 button:disabled { opacity: .6; }
 .buttons { flex-wrap: wrap; }
 .buttons :global(button) { min-height: 40px; }
 details { margin-top: 16px; border-top: 1px solid var(--border); }
 summary,a,.notice button { color: var(--primary); font-size: 13px; font-weight: 650; cursor: pointer; }
 summary { padding: 13px 0; }
 a,.notice button { text-decoration: underline; text-underline-offset: 3px; }
 .command { display: block; font-size: 12px; margin: 9px 0; padding: 10px; background: var(--background); border-radius: var(--radius); user-select: all; }
 @media(max-width: 900px){
  .provider-grid { grid-template-columns: minmax(0,1fr); gap: 20px; }
  .provider-grid section+section { border-top: 1px solid var(--border); padding-top: 16px; }
  .buttons :global(button) { min-height: 44px; }
 }
</style>
