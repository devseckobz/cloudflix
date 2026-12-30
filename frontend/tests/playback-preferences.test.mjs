import {test} from 'node:test'
import assert from 'node:assert/strict'
import {findSavedAudio,findSavedCaption,loadPlaybackPreferences,missingNativeAudio,needsExplicitAudioSelection,savePlaybackPreferences} from '../src/lib/playback-preferences.js'

test('compatibility follows the desired track even when native track selection is available',()=>{
 const aac={index:1,default:true,needsCompatibility:false}
 const dts={index:3,default:false,needsCompatibility:true}
 assert.equal(needsExplicitAudioSelection([aac,dts],dts,2),true)
 assert.equal(needsExplicitAudioSelection([aac,dts],undefined,2),false)
 assert.equal(needsExplicitAudioSelection([{...dts,default:true},{...aac,default:false}],aac,2,true),false)
 assert.equal(needsExplicitAudioSelection([{index:1,default:true}],undefined,1,true),true)
 assert.equal(needsExplicitAudioSelection([],undefined,0,false),false)
})

test('direct playback needs positive evidence of missing audio before switching',()=>{
 assert.equal(missingNativeAudio({}),false)
 assert.equal(missingNativeAudio({audioTracks:[]}),true)
 assert.equal(missingNativeAudio({audioTracks:[{}]}),false)
 assert.equal(missingNativeAudio({mozHasAudio:false}),true)
 assert.equal(missingNativeAudio({webkitAudioDecodedByteCount:0}),true)
 assert.equal(missingNativeAudio({webkitAudioDecodedByteCount:512}),false)
})

test('audio and explicit captions-off preferences survive reload per movie',()=>{
 const values=new Map()
 const storage={getItem:key=>values.get(key),setItem:(key,value)=>values.set(key,value)}
 const selected={audio:{index:2,language:'en',title:'Original'},caption:null}
 savePlaybackPreferences('first',selected,storage)
 assert.deepEqual(loadPlaybackPreferences('first',storage),selected)
 assert.deepEqual(loadPlaybackPreferences('second',storage),{})
 savePlaybackPreferences('second',{caption:{path:'Movie.fr.srt',language:'fr',label:'French'}},storage)
 assert.equal(loadPlaybackPreferences('second',storage).caption.path,'Movie.fr.srt')
 assert.deepEqual(loadPlaybackPreferences('first',storage),selected)
})

test('restoring choices prefers a matching track and handles a replaced file',()=>{
 const savedAudio={index:2,language:'en',title:'Dub'}
 const english={index:1,language:'en',title:'Dub'}
 const french={index:2,language:'fr',title:'Dub'}
 assert.equal(findSavedAudio([french,english],savedAudio),english)
 assert.equal(findSavedAudio([french],savedAudio),undefined)
 const captions=[{path:'a.en.srt',label:'English',language:'en'},{path:'b.fr.vtt',label:'French',language:'fr'}]
 assert.equal(findSavedCaption(captions,{path:'b.fr.vtt'}),1)
 assert.equal(findSavedCaption(captions,{path:'embedded:2',label:'French',language:'fr'}),1)
 assert.equal(findSavedCaption(captions,null),-1)
})

test('reload pins a saved track even when it is first and another track is default',()=>{
 const english={index:1,default:false,language:'en'}
 const japanese={index:2,default:true,language:'ja'}
 assert.equal(needsExplicitAudioSelection([english,japanese],english,undefined),true)
 assert.equal(needsExplicitAudioSelection([english,japanese],english,2),false)
 assert.equal(needsExplicitAudioSelection([english,japanese],undefined,undefined),true)
 assert.equal(needsExplicitAudioSelection([japanese,english],undefined,undefined),false)
 assert.equal(needsExplicitAudioSelection([english],english,undefined),false)
})
