import { test } from 'node:test'
import assert from 'node:assert/strict'
import { movieSignature } from '../src/lib/library.js'

test('live updates notice file changes even when movie totals stay identical',()=>{
 const signature=files=>movieSignature([{hash:'movie',status:'completed',size:10,completed:10,files}])
 const first=signature([{path:'original.mp4',size:10}])
 assert.equal(first,signature([{path:'original.mp4',size:10}]))
 assert.notEqual(first,signature([{path:'replacement.mp4',size:10}]))
 assert.notEqual(first,signature([{path:'original.mp4',size:9},{path:'captions.srt',size:1}]))
})
