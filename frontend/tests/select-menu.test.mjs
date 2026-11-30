import {readFileSync} from 'node:fs'
import {test} from 'node:test'
import assert from 'node:assert/strict'

const content=readFileSync(new URL('../src/lib/components/ui/select/select-content.svelte',import.meta.url),'utf8')

// bits-ui's ScrollUp/DownButton fire onAutoScroll from onpointermove, so a long
// language list scrolled itself while the mouse merely rested over it.
test('select menu does not autoscroll on hover',()=>{
 assert.doesNotMatch(content,/<SelectScrollUpButton\s*\/>/,'ScrollUpButton autoscrolls on pointermove')
 assert.doesNotMatch(content,/<SelectScrollDownButton\s*\/>/,'ScrollDownButton autoscrolls on pointermove')
 assert.match(content,/<SelectPrimitive\.Viewport/,'the viewport must still render')
})

test('select menu keeps its scrollable viewport',()=>{
 // Removing the buttons must not remove the scrolling itself.
 assert.match(content,/scroll-my-1/)
 assert.match(content,/overflow-y-auto/)
})

test('no unused scroll-button imports remain',()=>{
 assert.doesNotMatch(content,/import SelectScrollUpButton/)
 assert.doesNotMatch(content,/import SelectScrollDownButton/)
})
