import {test} from 'node:test'
import assert from 'node:assert/strict'
import {directionalControl,isTVBrowser,playerKey} from '../src/lib/player-navigation.js'

const control=(left,top)=>({getBoundingClientRect:()=>({left,top,width:40,height:40})})

test('directional navigation prefers controls in the same row or column',()=>{
 const play=control(0,0), seek=control(120,0), captions=control(0,70), audio=control(120,70)
 const controls=[play,seek,captions,audio]
 assert.equal(directionalControl(controls,play,'ArrowRight'),seek)
 assert.equal(directionalControl(controls,seek,'ArrowDown'),audio)
 assert.equal(directionalControl(controls,audio,'ArrowLeft'),captions)
 assert.equal(directionalControl(controls,play,'ArrowUp'),undefined)
})

test('smart TV user agents and legacy remote media keys are recognized',()=>{
 assert.equal(isTVBrowser('Mozilla/5.0 (SMART-TV; Linux; Tizen 7.0) Chrome/108.0'),true)
 assert.equal(isTVBrowser('Mozilla/5.0 (Web0S; Linux/SmartTV) AppleWebKit/537.41'),true)
 assert.equal(isTVBrowser('Mozilla/5.0 (Windows NT 10.0; Win64; x64) Chrome/157.0'),false)
 assert.equal(playerKey({key:'Unidentified',keyCode:10009}),'BrowserBack')
 assert.equal(playerKey({key:'Unidentified',keyCode:461}),'BrowserBack')
 assert.equal(playerKey({key:'Unidentified',keyCode:10252}),'MediaPlayPause')
 assert.equal(playerKey({key:'Enter',keyCode:13}),'Enter')
})
