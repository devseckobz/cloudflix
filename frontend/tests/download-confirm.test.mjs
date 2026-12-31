import {readFileSync} from 'node:fs'
import {test} from 'node:test'
import assert from 'node:assert/strict'

const app=readFileSync(new URL('../src/App.svelte',import.meta.url),'utf8')

// body of the add() handler
const start=app.indexOf(' const add=async(')
const end=app.indexOf(' const copyTorrentMagnet=async',start)
const add=app.slice(start,end)

test('both magnet forms use the same confirmation and respect a dismissed quick add',()=>{
 assert.match(app,/bind:open=\{quickAdd\}/)
 assert.equal(app.match(/onsubmit=\{[^\n]*void add\(\)/g)?.length,2)
 assert.match(app,/id="quick-magnet" bind:value=\{magnet\}/)
 assert.match(add,/await call\('settings'\)\s+if\(fromDialog&&!quickAdd\)return/)
 assert.match(app,/choose=\{add\}/)
 assert.match(add,/if\(choice\?\.signal\.aborted\)return\s+await call\('magnets','POST'/)
 assert.match(add,/if\(!choice\)magnet=''/)
})

test('queuing a download asks for confirmation first',()=>{
 assert.ok(add.length>0,'expected the add handler')
 assert.match(add,/await confirmDialog\(\{/,'add() must confirm before queueing')
 assert.match(add,/title:'Start this download\?'/)
 assert.match(add,/confirmLabel:'Start download'/)
})

test('the confirmation happens before the torrent is queued',()=>{
 const confirmAt=add.indexOf('confirmDialog')
 const postAt=add.indexOf("call('magnets','POST'")
 assert.ok(confirmAt>0 && postAt>0,'both must exist')
 assert.ok(confirmAt<postAt,'a dialog after the POST cannot cancel anything')
})

test('cancelling does not queue anything',()=>{
 assert.match(add,/if\(ok!==true\)return/,'an unconfirmed dialog must return before the POST')
})

test('the dialog does not claim space when it is unknown',()=>{
 // storage may be null; the free-space sentence must be conditional.
 assert.match(add,/storage\?\.known\?formatBytes\(storage\.available\):null/)
})
