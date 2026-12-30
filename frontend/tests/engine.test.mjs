import { test } from 'node:test'
import assert from 'node:assert/strict'
import {assessDecoder,bufferPolicy,copyMode,monitorPlayback} from '../src/lib/engine.js'

const source={present:true,copyVideo:true,videoCodec:'avc1.640028',width:1920,height:1080,frameRate:24,bitrate:4000000}
const options={source,track:{copyAudio:true},auto:true}

test('compatible tracks remux without encoding and audio conversion preserves the video',()=>{
 assert.equal(copyMode(options),'remux')
 assert.equal(copyMode({...options,track:{copyAudio:false}}),'audio')
 assert.equal(copyMode({...options,source:{copyVideo:true,present:false},track:undefined}),'remux')
})

test('fixed quality, rejected copies, incompatible video and weak devices use the encoder',()=>{
 for(const change of [{auto:false},{recovering:true},{rejected:true},{decoder:false},{source:null},{source:{copyVideo:false}}]){
  assert.equal(copyMode({...options,...change}),undefined)
 }
})

test('copy requires headroom on slow links and avoids data saver',()=>{
 for(const link of [{saveData:true},{effectiveType:'slow-2g'},{downlink:4.99}]){
  assert.equal(copyMode({...options,link}),undefined)
 }
 assert.equal(copyMode({...options,link:{downlink:5}}),'remux')
 assert.equal(copyMode({...options,link:{downlink:0}}),'remux')
})

test('Media Capabilities uses the exact inspected profile and rejects choppy playback',async()=>{
 const result=await assessDecoder(source,{mediaCapabilities:{async decodingInfo({type,video}){
  assert.equal(type,'media-source')
  assert.equal(video.contentType,'video/mp4; codecs="avc1.640028"')
  assert.equal(video.framerate,24)
  return {supported:true,smooth:false,powerEfficient:false}
 }}},{})
 assert.deepEqual(result,{usable:false,efficient:false})
})

test('WebCodecs falls back gracefully when platform capabilities are absent',async()=>{
 const browser={VideoDecoder:{async isConfigSupported({codec,codedWidth,codedHeight}){
  return {supported:codec===source.videoCodec&&codedWidth===1920&&codedHeight===1080}
 }}}
 assert.deepEqual(await assessDecoder(source,{mediaCapabilities:{decodingInfo(){throw Error()}}},browser),{usable:true})
 assert.equal(await assessDecoder({...source,videoCodec:'h264'},{},browser),undefined)
 assert.equal(await assessDecoder(source,{},{}),undefined)
})

test('a stuck decoder probe cannot indefinitely delay compatibility',async()=>{
 const stalled={mediaCapabilities:{decodingInfo:()=>new Promise(()=>{})}}
 assert.equal(await assessDecoder(source,stalled,{}),undefined)
})

test('buffer budgets respond to stalls while respecting memory, TV and data saver limits',()=>{
 const normal=bufferPolicy({})
 assert.ok(bufferPolicy({waits:2}).maxMaxBufferLength>normal.maxMaxBufferLength)
 assert.ok(bufferPolicy({link:{effectiveType:'3g'}}).maxBufferLength>normal.maxBufferLength)
 for(const options of [{tv:true},{memory:2},{link:{saveData:true}},{link:{effectiveType:'2g'}}]){
  const profile=bufferPolicy({...options,waits:3})
  assert.ok(profile.maxBufferSize<normal.maxBufferSize)
  assert.ok(profile.maxMaxBufferLength<normal.maxMaxBufferLength)
  assert.ok(profile.backBufferLength<normal.backBufferLength)
 }
})

test('frame timing observes presentation and separates seeking from actual playback stalls',()=>{
 let now=100,frame,stopped
 const video=Object.assign(new EventTarget(),{
  dataset:{},requestVideoFrameCallback(fn){frame=fn;return 0},cancelVideoFrameCallback(id){stopped=id}
 })
 const emit=name=>video.dispatchEvent(new Event(name))
 const detach=monitorPlayback(video,'audio',40,()=>now)
 emit('waiting')
 emit('playing')
 now=130
 frame()
 assert.equal(video.dataset.firstFrameMs,'90')
 assert.equal(video.dataset.playingMs,'60')
 video.seeking=true
 emit('seeking')
 emit('waiting')
 video.seeking=false
 now=300
 emit('seeked')
 assert.equal(video.dataset.lastSeekMs,'170')
 emit('waiting')
 emit('waiting')
 now=380
 emit('playing')
 assert.equal(video.dataset.stallMs,'80')
 detach()
 emit('waiting')
 assert.equal(video.dataset.stalls,'1')
 assert.equal(stopped,0)
})
