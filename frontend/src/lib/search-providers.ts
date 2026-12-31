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
 managed:{
  available:boolean
  state:'unavailable'|'disabled'|'running'|'enabled'|'error'
  enabled:boolean
  version:string
  message:string
 }
}
