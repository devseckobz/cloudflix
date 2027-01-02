export const qualities=['4K','1080p','720p','480p'] as const
export type Preferences={
 enabled:boolean
 preferredQuality:'auto'|typeof qualities[number]
 preferDirect:boolean
 hideUnseeded:boolean
}
export type SearchConfiguration=Preferences&{
 health:'unknown'|'healthy'|'degraded'|'cooldown'
 cacheEntries:number
}
export type SearchChange=Preferences|{clearCache:true}
export type SearchCall=(path:string,method:string,data:object|undefined,signal:AbortSignal)=>Promise<SearchConfiguration>

export async function searchSettings(call:SearchCall,signal:AbortSignal,change?:SearchChange){
 const config=await call('search-providers',change?'POST':'GET',change,signal)
 if(typeof config?.enabled!=='boolean'||typeof config.preferDirect!=='boolean'||typeof config.hideUnseeded!=='boolean'
  ||(config.preferredQuality!=='auto'&&!qualities.includes(config.preferredQuality))){
  throw new Error('Cloudflix could not load search settings.')
 }
 return config
}

export function preferences({enabled,preferredQuality,preferDirect,hideUnseeded}:SearchConfiguration,change:Partial<Preferences>):Preferences{
 return {enabled,preferredQuality,preferDirect,hideUnseeded,...change}
}

export function searchStatus(config:SearchConfiguration){
 if(!config.enabled)return 'Off'
 if(config.health==='healthy')return 'Online'
 if(config.health==='cooldown')return 'Paused'
 if(config.health==='degraded')return 'Recent error'
 return 'Ready'
}
