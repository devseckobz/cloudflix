import { test } from 'node:test'
import assert from 'node:assert/strict'
import { attachHLS,constrainedSource,directRecovery,initialQuality,playableAhead,slowStart,supportsHLS } from '../src/lib/hls-player.js'

test('early fallback needs a long, high bitrate source and a slow network estimate',()=>{
 assert.equal(constrainedSource(38000000,65,0.7),true)
 assert.equal(constrainedSource(38000000,65,2),true)
 assert.equal(constrainedSource(38000000,65,4),false)
 assert.equal(constrainedSource(38000000,65,undefined),false)
 assert.equal(constrainedSource(38000000,65,0),false)
 assert.equal(constrainedSource(38000000,0,0.7),false)
 assert.equal(constrainedSource(38000000,20,0.7),false)
 assert.equal(constrainedSource(1000000,65,0.7),false)
})

test('a slow link can lower the first adaptive segment without raising the requested quality',()=>{
 assert.equal(initialQuality(720,0.7),240)
 assert.equal(initialQuality(720,1.6),360)
 assert.equal(initialQuality(720,3),480)
 assert.equal(initialQuality(720,6),720)
 assert.equal(initialQuality(360,9),360)
 assert.equal(initialQuality(480,undefined),480)
 assert.equal(initialQuality(480,0),480)
 assert.equal(initialQuality(360,undefined,true),240)
 assert.equal(initialQuality(480,0,true),240)
 assert.equal(initialQuality(360,1.6,true),360)
})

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

test('auto playback reacts sooner to repeated direct-play waits',()=>{
 assert.deepEqual(directRecovery(false,0,0,2500),{delay:1800,quality:480})
 assert.deepEqual(directRecovery(false,0,1000,11000),{delay:500,quality:360})
 assert.deepEqual(directRecovery(false,0,1000,16000),{delay:1800,quality:480})
})

test('slow metadata counts toward startup while allowing time for actual video data',()=>{
 assert.deepEqual(directRecovery(true,1000,0,1000),{delay:1600,quality:360})
 assert.deepEqual(directRecovery(true,1000,0,1700),{delay:900,quality:360})
 assert.deepEqual(directRecovery(true,1000,0,3500),{delay:600,quality:360})
})
