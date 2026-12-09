import { readFileSync } from 'node:fs'
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { movieSignature } from '../src/lib/library.js'

const source=readFileSync(new URL('../src/App.svelte',import.meta.url),'utf8')

const section=(start,end)=>{
 const from=source.indexOf(start)
 const to=source.indexOf(end,from)
 assert.ok(from>=0&&to>from)
 return source.slice(from,to)
}

test('PIN login and session restoration both load deep-link TMDB settings',()=>{
 const startup=section('const initializeSession=','const checkAuth=')
 assert.match(startup,/if\(page==='settings'\|\|page==='downloader'\)await loadSettings\(\)/)
 assert.match(section('const checkAuth=','onMount(()=>'),/if\(auth==='ready'\)await initializeSession\(\)/)
 assert.match(section('const authenticate=','const signOut='),/await initializeSession\(\)/)
})

test('artwork changes invalidate a live movie snapshot',()=>{
 const movie={hash:'movie',title:'Movie',status:'completed',poster:'',backdrop:''}
 const initial=movieSignature([movie])
 assert.equal(movieSignature([{...movie}]),initial)
 for(const field of ['poster','backdrop']){
  assert.notEqual(movieSignature([{...movie,[field]:'/art.jpg'}]),initial,field)
 }
})
