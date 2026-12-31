import {readFileSync} from 'node:fs'
import {test} from 'node:test'
import assert from 'node:assert/strict'

const css=readFileSync(new URL('../src/app.css',import.meta.url),'utf8')
const app=readFileSync(new URL('../src/App.svelte',import.meta.url),'utf8')

// Strip comments first: rules are asserted on real declarations, so prose that
// names a property (e.g. a comment explaining why it is absent) cannot match.
const stripped=css.replace(new RegExp('/\\*[\\s\\S]*?\\*/','g'),'')

function rule(selector){
 const esc=selector.replace(new RegExp('[.*+?^${}()|[\\]\\\\]','g'),'\\$&')
 return (stripped.match(new RegExp(esc+'\\s*\\{[^}]*\\}'))||[])[0]||''
}

// The subtitle Select portals its menu into <body> while the theater backdrop
// sits at z-index 55. Paint containment on that backdrop cloistered the menu:
// it measured 144x260 at a valid position and never painted.
test('theater backdrop does not clip the portaled subtitle menu',()=>{
 const backdrop=rule('.cinema-player-backdrop')
 assert.ok(backdrop,'expected the backdrop rule')
 assert.doesNotMatch(backdrop,/contain:\s*paint/,'paint containment clipped the menu')
 assert.match(backdrop,/z-index: 55/)
})

test('the subtitle menu stacks above the theater backdrop',()=>{
 const menu=rule('.cinema-caption-menu')
 assert.ok(menu,'expected the caption menu rule')
 const z=Number((menu.match(/z-index: (\d+)/)||[])[1])
 const backdrop=Number((rule('.cinema-player-backdrop').match(/z-index: (\d+)/)||[])[1])
 assert.ok(z>backdrop,'menu z-index '+z+' must exceed backdrop '+backdrop)
})

// Track selectors and toolbar buttons share one control size.
test('toolbar controls share one size token',()=>{
 // Match the rule that declares both tokens, independent of responsive overrides.
 const actions=(stripped.match(/\.cinema-player-actions \{[^}]*--toolbar-control-height:[^}]*\}/)||[])[0]||''
 assert.match(actions,/--toolbar-control-height:/)
 assert.match(actions,/--toolbar-control-font:/)
 const select=rule(':is(.cinema-caption-select,.cinema-audio-select)')
 assert.match(select,/height: var\(--toolbar-control-height\)/)
 assert.match(select,/font-size: var\(--toolbar-control-font\)/)
 assert.match(stripped,/\.cinema-player-actions \.cinema-download-button,[\s\S]*?height: var\(--toolbar-control-height\)/)
 assert.match(stripped,/\.cinema-player-actions \.cinema-download-button,[\s\S]*?font-size: var\(--toolbar-control-font\)/)
})

test('subtitle dropdown offers None first and defaults to it',()=>{
 assert.match(app,/const selectedSubtitle = \$derived\(findSavedCaption\(playbackTracks,playbackPreferences.caption\)\)/)
 assert.match(app,/<Select\.Item value="none">None<\/Select\.Item>/)
})

test('player exposes playback details on demand and names each track picker',()=>{
 const player=app.slice(app.indexOf('<header class="cinema-player-heading">'))
 assert.match(player,/aria-controls="engine-stats" aria-expanded=\{detailsOpen\}/)
 assert.match(player,/id="engine-stats" hidden=\{!detailsOpen\}/)
 assert.match(player,/\{#each details as stat\}/)
 for(const name of ['Video file','Video quality','Subtitles','Audio track']){
  assert.ok(player.includes('aria-label="'+name+'"'),'missing label for '+name)
 }
})
