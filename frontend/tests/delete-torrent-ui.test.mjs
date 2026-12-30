import {readFileSync} from 'node:fs'
import {test} from 'node:test'
import assert from 'node:assert/strict'

const component=readFileSync(new URL('../src/App.svelte',import.meta.url),'utf8').replace(/\r\n/g,'\n')

test('only unresolved ownership uses a queue-only confirmation',()=>{
 assert.match(component,/confirmLabel:'Delete'/)
 assert.doesNotMatch(component,/alternateLabel:'Delete files too'/)
 assert.match(component,/const keep=verb==='remove'&&m.ownershipPending/)
 assert.match(component,/if\(keep\)\{[\s\S]*?confirmLabel:'Remove from queue'/)
})

test('the confirmation says the files go too, and cannot be undone',()=>{
 assert.match(component,/Its queue entry and downloaded files will be deleted from the server\. This cannot be undone\./)
})

test('file removal and retention are explicit in the request and success message',()=>{
 assert.match(component,/const body=verb==='remove'\?\(keep\?\{keepFiles:true\}:\{deleteFiles:true\}\):\{\}/)
 assert.match(component,/await call\('torrents\/'\+encodeURIComponent\(m\.hash\)\+'\/'\+verb,'POST',body\)/)
 assert.match(component,/notify\(keep\?'Removed from queue. Files kept.'.*'Torrent and downloaded files deleted'\)/)
})

test('a rejected torrent states there is nothing to delete',()=>{
 assert.match(component,/Its queue entry and temporary file list will be removed\./)
})

test('cancelling deletes nothing',()=>{
 assert.match(component,/if\(ok!==true\)return/)
})
