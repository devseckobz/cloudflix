import { test } from 'node:test'
import assert from 'node:assert/strict'
import { attachHLS,lowerQuality,playableAhead,slowStart,supportsHLS } from '../src/lib/hls-player.js'

test('native-only phones start HLS without waiting for a module download',()=>{
 const video=Object.assign(new EventTarget(),{canPlayType:()=> 'maybe',src:''})
 assert.equal(supportsHLS(video),true)
 const detach=attachHLS(video,{url:'film.m3u8',start:0,preferNative:false,onFailure:()=>assert.fail('native HLS failed')})
 assert.equal(video.src,'film.m3u8')
 detach()
 video.dispatchEvent(new Event('error'))
})

test('startup counts only playable time at the current position',()=>{
 const ranges={length:2,start:i=>[0,10][i],end:i=>[2,15][i]}
 assert.equal(playableAhead(ranges,1),1)
 assert.equal(playableAhead(ranges,2),0)
 assert.equal(playableAhead(ranges,5),0)
 assert.equal(playableAhead(ranges,11),4)
 assert.equal(playableAhead(ranges,16),0)
})

test('slow starts require enough time and remaining footage',()=>{
 assert.equal(slowStart(0,1,60),false)
 assert.equal(slowStart(0.5,1.6,60),true)
 assert.equal(slowStart(1.5,1.6,60),false)
 assert.equal(slowStart(0.5,1.6,4),false)
})

test('auto playback steps down for sustained or repeated waits',()=>{
 assert.equal(lowerQuality(0,0,2500),480)
 assert.equal(lowerQuality(720,0,10000),480)
 assert.equal(lowerQuality(480,0,50000),360)
 assert.equal(lowerQuality(720,1000,11000),360)
 assert.equal(lowerQuality(720,1000,18000),480)
 assert.equal(lowerQuality(360,0,12000),360)
})
