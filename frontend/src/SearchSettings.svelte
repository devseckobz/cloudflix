<script lang="ts">
 import { onMount } from 'svelte'
 import { LoaderCircle, RefreshCw, Search } from '@lucide/svelte'
 import * as Card from '$lib/components/ui/card/index.js'
 import { Button } from '$lib/components/ui/button/index.js'
 import { confirmDialog } from '$lib/components/ui/alert-dialog/index.js'
 import { pollSourceStatus, settingsEndpoint, sourceStatus, type SearchConfiguration, type SearchChange } from './lib/search-providers'

 let {call}:{call:(path:string,method:string,data:object|undefined,signal:AbortSignal)=>Promise<SearchConfiguration>}=$props()
 let config=$state<SearchConfiguration>()
 let busy=$state(false)
 let error=$state('')
 let timer:ReturnType<typeof setTimeout>|undefined
 const controller=new AbortController()
 const health={unknown:'Not checked yet',healthy:'Healthy',degraded:'Recent error',cooldown:'Temporarily paused'}
 const kinds={archive:'Public catalog',open:'Local catalog',indexer:'Torznab',prowlarr:'Prowlarr'}
 const sourceStates={active:'Active',standby:'Standby',unavailable:'Unavailable',disabled:'Disabled'}
 const managed=$derived(config?.managed)
 const auto=$derived(config?.automatic)
 const pending=$derived(busy||auto?.running)
 const locked=$derived(pending||managed?.state!=='enabled')
 const publicStatus=$derived(auto?sourceStatus(auto):'')
 const providers=$derived(config?.providers.filter(source=>!source.managed)??[])
 const service=$derived(config?.providers.find(source=>source.managed))
 const checked=$derived(auto?.lastCheck?new Date(auto.lastCheck*1000):null)

 async function load(data?:SearchChange){
  if(busy||controller.signal.aborted)return
  clearTimeout(timer)
  error=''
  busy=true
  try{
   const result=await call(settingsEndpoint(data),data?'POST':'GET',data,controller.signal)
   if(controller.signal.aborted)return
   if(!Array.isArray(result?.providers)||!result.managed)throw new Error('The server could not load search settings.')
   config=result
   if(pollSourceStatus(result))timer=setTimeout(()=>void load(),2500)
  }catch(e){
   if(!controller.signal.aborted)error=(e as Error).message
  }finally{busy=false}
 }
 async function manage(action:'enable'|'disable'|'update'){
  const label={enable:'Enable public sources',disable:'Disable public sources',update:'Update Prowlarr'}[action]
  const ok=await confirmDialog({
   title:label+'?',
   description:{
    enable:'Cloudflix will install and start Prowlarr on this server. '+(auto?.discovery===false?'Discovery will stay off until you turn it on.':'It will test and add approved public sources automatically.')+' Selected movie titles and years are shared with enabled sources.',
    disable:'Cloudflix will stop Prowlarr and keep your settings. Other providers will stay available.',
    update:'Public sources may be temporarily unavailable during the update.'
   }[action],
   confirmLabel:label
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

<Card.Root class="settings-panel search-settings" aria-label="Cloudflix Search">
 <div class="settings-panel-header">
  <div class="settings-panel-icon"><Search size={21}/></div>
  <div class="settings-panel-intro">
   <h2>Cloudflix Search</h2>
   <p>Choose where Downloader looks for releases when you select a movie.</p>
  </div>
  <button class="refresh" disabled={busy} aria-label="Reload search settings" title="Reload search settings" onclick={()=>load()}>
   {#if busy}<LoaderCircle class="spin" size={17}/>{:else}<RefreshCw size={17}/>{/if}
  </button>
 </div>
 {#if error}
  <div class="notice" role="alert">{error} <button onclick={()=>load()}>Retry</button></div>
 {/if}
 {#if config&&managed}
  <div class="provider-grid">
   <section aria-label="Public sources">
    <h3>Public sources
     {#if managed.enabled&&service&&service.health!=='unknown'}
      <span data-health={service.health}>{health[service.health]}</span>
     {/if}
    </h3>
    {#if !managed.available}
     <p>{managed.message||'Update the Cloudflix server to enable public source management.'}</p>
    {:else if managed.state==='running'}
     <p class="pending" role="status"><LoaderCircle class="spin" size={16}/>{managed.message||'Applying changes…'}</p>
    {:else}
     {#if managed.state==='error'}
      <p class="notice" role="alert">{managed.message||'Could not apply the change. Check your server and try again.'}</p>
     {/if}
     {#if !managed.enabled}
      <p>{auto?.discovery===false?'Start Prowlarr with your saved sources. You can turn discovery back on after enabling it.':'Cloudflix tests and adds approved public indexers automatically. No extra accounts or manual setup needed.'}</p>
      <div class="buttons">
       <Button disabled={busy} onclick={()=>manage('enable')}>Enable public sources</Button>
      </div>
     {:else}
      {#if auto}
       <dl class="totals">
        <div><dt>Active</dt><dd>{auto.active}</dd></div>
        <div><dt>Standby</dt><dd>{auto.standby}</dd></div>
        <div><dt>Unavailable</dt><dd>{auto.unavailable}</dd></div>
       </dl>
       {#if publicStatus}
        <p class="pending" role="status">{#if auto.running}<LoaderCircle class="spin" size={16}/>{/if}{publicStatus}</p>
       {/if}
       <div class="provider">
        <div>
         <strong>Automatic discovery</strong>
         <p>Test and add approved public indexers.</p>
        </div>
        <button class="switch" role="switch" aria-label="Automatic discovery" aria-checked={auto.discovery} disabled={locked} onclick={()=>load({discovery:!auto?.discovery})}>
         <span></span>
        </button>
       </div>
       <div class="provider">
        <div>
         <strong>Automatic recovery</strong>
         <p>Retry unavailable sources and use backups. Sources you disable stay off.</p>
        </div>
        <button class="switch" role="switch" aria-label="Automatic recovery" aria-checked={auto.recovery} disabled={locked} onclick={()=>load({recovery:!auto?.recovery})}>
         <span></span>
        </button>
       </div>
       <div class="buttons">
        <Button variant="outline" disabled={locked} onclick={()=>load({refresh:true})}>
         <RefreshCw size={15}/>{auto.discovery?'Refresh sources':'Check existing sources'}
        </Button>
        {#if checked}
         <p>Last check <time datetime={checked.toISOString()}>{checked.toLocaleString(undefined,{dateStyle:'medium',timeStyle:'short'})}</time></p>
        {/if}
       </div>
      {:else}
       <p>Update Cloudflix to manage automatic discovery.</p>
      {/if}
      <details>
       <summary>Advanced settings</summary>
       {#each auto?.sources??[] as source}
        <div class="source-row">
         <strong>{source.name}</strong>
         <span data-state={source.state}>
          {sourceStates[source.state]}{source.latencyMs>0&&(source.state==='active'||source.state==='standby')?' · '+source.latencyMs+' ms':''}
         </span>
        </div>
       {/each}
       <p class="setup">Managed Prowlarr {managed.version}</p>
       <div class="buttons">
        <Button variant="outline" disabled={pending} onclick={()=>manage('update')}>Update Prowlarr</Button>
        <Button variant="outline" disabled={busy} onclick={()=>manage('disable')}>Disable public sources</Button>
       </div>
      </details>
     {/if}
    {/if}
   </section>
   <section aria-label="Configured providers">
    <h3>Other providers <span>{providers.filter(source=>source.enabled).length} enabled</span></h3>
    {#each providers as source (source.id)}
     <div class="provider">
      <div>
       <strong>{source.name}</strong>
       <p>{kinds[source.kind]} · <span data-health={source.enabled?source.health:'off'}>{source.enabled?health[source.health]:'Off'}</span></p>
      </div>
      <button class="switch" role="switch" aria-label={'Search '+source.name} aria-checked={source.enabled} disabled={busy} onclick={()=>load({id:source.id,enabled:!source.enabled})}>
       <span></span>
      </button>
     </div>
    {/each}
    <p class="setup">These sources work independently of automatic discovery.</p>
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
 h3,.provider,.buttons,.pending,.source-row { display: flex; align-items: center; gap: 10px; }
 h3 { font-size: 16px; font-weight: 700; margin: 0 0 10px; flex-wrap: wrap; }
 h3 span { font-size: 12px; font-weight: 500; color: var(--muted-foreground); }
 .provider,.source-row { border-top: 1px solid var(--border); justify-content: space-between; padding: 9px 0; }
 .source-row { flex-wrap: wrap; font-size: 13px; gap: 4px 12px; color: var(--muted-foreground); }
 .source-row strong { color: var(--foreground); }
 .totals { display: grid; grid-template-columns: 1fr 1fr auto; gap: 8px; margin: 0; padding: 12px 0; border-top: 1px solid var(--border); }
 .totals div { display: flex; flex-direction: column-reverse; }
 dt { color: var(--muted-foreground); font-size: 13px; }
 dd { font-size: 24px; line-height: 1.35; font-weight: 650; font-variant-numeric: tabular-nums; }
 .pending { margin-bottom: 12px; }
 .pending :global(svg) { flex: none; }
 strong { font-weight: 650; }
 p,.notice { font-size: 13px; line-height: 1.55; margin: 0; color: var(--muted-foreground); }
 .provider p { font-size: 12px; margin-top: 2px; }
 .setup,.buttons,.notice { margin-top: 12px; }
 [data-health="healthy"],[data-state="active"] { color: var(--success); }
 [data-health="degraded"],[data-health="cooldown"],[data-state="unavailable"],.notice { color: var(--warning); }
 .switch span { display: flex; align-items: center; width: 38px; height: 22px; border-radius: 999px; background: var(--input); padding: 3px; }
 .switch span::before { content: ''; width: 16px; height: 16px; border-radius: 50%; background: var(--foreground); }
 .switch[aria-checked=true] span { background: var(--primary); justify-content: flex-end; }
 .switch[aria-checked=true] span::before { background: var(--primary-foreground); }
 button:disabled { opacity: .6; }
 .buttons { flex-wrap: wrap; }
 .buttons :global(button) { min-height: 40px; }
 details { margin-top: 16px; border-top: 1px solid var(--border); }
 summary,.notice button { color: var(--primary); font-size: 13px; font-weight: 650; cursor: pointer; }
 summary { padding: 13px 0; }
 .notice button { text-decoration: underline; text-underline-offset: 3px; }
 .buttons p { font-size: 12px; }
 @media(max-width: 900px){
  .provider-grid { grid-template-columns: minmax(0,1fr); gap: 20px; }
  .provider-grid section+section { border-top: 1px solid var(--border); padding-top: 16px; }
  .buttons :global(button) { min-height: 44px; }
 }
 @media(max-width: 435px){
  .buttons :global(button) { width: 100%; }
 }
</style>
