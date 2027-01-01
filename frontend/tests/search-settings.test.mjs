import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { pollSourceStatus, settingsEndpoint, sourceStatus } from '../src/lib/search-providers.ts'

const component=readFileSync(new URL('../src/SearchSettings.svelte',import.meta.url),'utf8')
const managed={available:true,enabled:true,state:'enabled'}
const automatic={discovery:true,recovery:true,running:false,lastCheck:0,active:0,message:''}

test('automation changes never go to the service or provider switches',()=>{
 assert.equal(settingsEndpoint(),'search-providers')
 assert.equal(settingsEndpoint({id:'open',enabled:false}),'search-providers')
 for(const action of ['enable','disable','update']){
  assert.equal(settingsEndpoint({action}),'search-providers/managed')
 }
 for(const change of [{discovery:true},{discovery:false},{recovery:true},{recovery:false},{refresh:true}]){
  assert.equal(settingsEndpoint(change),'search-providers/automatic')
 }
})

test('poll through installation and discovery, stop after completion or disable',()=>{
 const checking={...automatic,running:true}
 assert.equal(pollSourceStatus({managed:{...managed,enabled:false,state:'running'}}),true)
 assert.equal(pollSourceStatus({managed,automatic}),true)
 assert.equal(pollSourceStatus({managed,automatic:checking}),true)
 assert.equal(pollSourceStatus({managed,automatic:{...automatic,lastCheck:3}}),false)
 assert.equal(pollSourceStatus({managed,automatic:{...automatic,message:'Unavailable'}}),false)
 assert.equal(pollSourceStatus({managed,automatic:{...automatic,discovery:false}}),false)
 assert.equal(pollSourceStatus({managed}),false)
 assert.equal(pollSourceStatus({managed:{...managed,enabled:false},automatic:checking}),false)
 assert.equal(pollSourceStatus({managed:{...managed,available:false},automatic:checking}),false)
 assert.equal(pollSourceStatus({managed:{...managed,state:'error'},automatic}),false)
})

test('public source status distinguishes first run, opt-out, no matches and failures',()=>{
 assert.match(sourceStatus(automatic),/first source check/)
 assert.match(sourceStatus({...automatic,lastCheck:20}),/refreshing later/)
 assert.match(sourceStatus({...automatic,discovery:false}),/Turn on discovery/)
 assert.equal(sourceStatus({...automatic,active:1}),'')
 assert.equal(sourceStatus({...automatic,message:'No network'}),'No network')
 assert.match(sourceStatus({...automatic,running:true,message:'Old error'}),/Checking public/)
 assert.match(sourceStatus({...automatic,running:true,discovery:false}),/Checking existing/)
})

test('enablement stays in Cloudflix and preserves manual provider controls',()=>{
 assert.doesNotMatch(component,/ssh -L|127\.0\.0\.1:19696|How to open Prowlarr/)
 assert.match(component,/confirmDialog\(/)
 assert.match(component,/if\(ok===true\)await load\(\{action\}\)/)
 assert.match(component,/\.filter\(source=>!source.managed\)/)
 assert.match(component,/load\(\{id:source.id,enabled:!source.enabled\}\)/)
 assert.match(component,/role="switch" aria-label="Automatic discovery"/)
 assert.match(component,/role="switch" aria-label="Automatic recovery"/)
 assert.match(component,/load\(\{refresh:true\}\)/)
})
