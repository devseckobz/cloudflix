export type SearchProvider={
 id:string
 name:string
 kind:'archive'|'open'|'indexer'|'prowlarr'
 enabled:boolean
 health:'unknown'|'healthy'|'degraded'|'cooldown'
 managed:boolean
}

export type SearchConfiguration={
 providers:SearchProvider[]
 automatic?:{
  discovery:boolean
  recovery:boolean
  running:boolean
  lastCheck:number
  message:string
  active:number
  standby:number
  unavailable:number
  sources:{name:string,state:'active'|'standby'|'unavailable'|'disabled',latencyMs:number}[]
 }
 managed:{
  available:boolean
  state:'unavailable'|'disabled'|'running'|'enabled'|'error'
  enabled:boolean
  version:string
  message:string
 }
}

export type SearchChange=
 | {id:string,enabled:boolean}
 | {action:'enable'|'disable'|'update'}
 | {discovery:boolean}
 | {recovery:boolean}
 | {refresh:true}

export function settingsEndpoint(change?:SearchChange){
 if(!change||'id' in change)return 'search-providers'
 return 'action' in change?'search-providers/managed':'search-providers/automatic'
}

export function pollSourceStatus({managed,automatic}:SearchConfiguration){
 if(managed.state==='running')return true
 if(!managed.available||!managed.enabled||managed.state!=='enabled'||!automatic)return false
 // Installation may finish just before the scheduler begins its first check.
 return automatic.running||(automatic.discovery&&!automatic.lastCheck&&!automatic.message)
}

export function sourceStatus(auto:NonNullable<SearchConfiguration['automatic']>){
 if(auto.running)return auto.discovery?'Checking public sources…':'Checking existing sources…'
 if(auto.message)return auto.message
 if(auto.active)return ''
 if(!auto.discovery)return 'Turn on discovery to add public sources automatically.'
 if(!auto.lastCheck)return 'Waiting for the first source check.'
 return 'No public sources responded. Try refreshing later.'
}
