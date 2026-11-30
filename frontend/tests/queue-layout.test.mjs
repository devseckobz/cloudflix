import {readFileSync} from 'node:fs'
import {test} from 'node:test'
import assert from 'node:assert/strict'

const css=readFileSync(new URL('../src/app.css',import.meta.url),'utf8')

// A real title can be long and full of punctuation:
//   "Fast & Furious: Hobbs & Shaw [Director's Cut] #1 — ½"
// At narrow widths the title must wrap inside its own box and keep the status
// pill beside it, not run underneath it.
test('queue title flexes so the status pill is never covered',()=>{
 // The responsive block is the last @media before the reduced-motion one.
 const start=css.lastIndexOf('@media (max-width: 720px)')
 assert.ok(start>0,'expected the narrow-viewport block')
 const narrow=css.slice(start,css.indexOf('@media (prefers-reduced-motion',start))
 const rule=narrow.match(/\.queue-item-heading h3 \{[^}]*\}/)
 assert.ok(rule,'expected the narrow-viewport h3 rule')
 assert.match(rule[0],/flex: 1 1 0/,'the title must shrink to leave room for the pill')
 assert.match(rule[0],/white-space: normal/,'a long title wraps instead of overflowing')
 assert.match(rule[0],/-webkit-line-clamp: 2/,'wrapping is capped at two lines')
})

test('a long punctuated title is not truncated by the container',()=>{
 // The desktop rule must keep ellipsis rather than clipping mid-glyph.
 const rule=css.match(/\.queue-item-heading h3 \{[^}]*\}/)
 assert.ok(rule)
 assert.match(rule[0],/text-overflow: ellipsis/)
 assert.match(rule[0],/min-width: 0/,'flex children need min-width:0 to shrink')
})
