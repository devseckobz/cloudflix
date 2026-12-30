import {test} from 'node:test'
import assert from 'node:assert/strict'
import {audioTrackOptions,findPlayback,mediaURL} from '../src/lib/media.js'

test('audio options distinguish duplicate and untagged tracks',()=>{
 const options=audioTrackOptions([
  {index:1,language:'eng',channels:6,channelLayout:'5.1(side)',default:true},
  {index:3,language:'en',channels:6,channelLayout:'5.1',default:false},
  {index:4,language:'und',channels:2,default:false},
  {index:5,language:'ja',title:'Commentary',channels:1,default:false},
 ])
 assert.deepEqual(options.map(t=>[t.index,t.label]),[
  [1,'English · 5.1 · Track 1'],[3,'English · 5.1 · Track 2'],[4,'Track 3 · Stereo'],[5,'Japanese · Commentary · Mono'],
 ])
 assert.equal(options.find(t=>t.default)?.index,1)
})

test('player chooses largest MP4 and detects matching and language subtitles',()=>{
 const result=findPlayback([
  {path:'Feature/sample.mp4',size:100},
  {path:'Feature/Feature.2026.mp4',size:20_000},
  {path:'Feature/Feature.2026.en.srt',size:220},
  {path:'Feature/Feature.2026.srt',size:120},
  {path:'Feature/other.srt',size:110},
  {path:'Extras/Feature.2026.fr.srt',size:200},
  {path:'Feature/Feature.2026.mkv',size:300_000},
 ])
 assert.equal(result.video?.path,'Feature/Feature.2026.mp4')
 assert.deepEqual(result.subtitles.slice(0,2).map(s=>s.path),['Feature/Feature.2026.srt','Feature/Feature.2026.en.srt'])
 assert.equal(result.subtitles.find(s=>s.path.includes('.en.srt'))?.language,'en')
})

test('MKV is chosen when no MP4 exists, with external SRT subtitles',()=>{
 const playback=findPlayback([{path:'movie.mkv',size:1500},{path:'movie.srt',size:400}])
 assert.equal(playback.video?.path,'movie.mkv')
 assert.equal(playback.subtitles[0]?.path,'movie.srt')
})
test('unsupported file types cannot be used as movie video',()=>{
 const playback=findPlayback([{path:'movie.avi',size:1500},{path:'movie.srt',size:400}])
 assert.equal(playback.video,null)
 assert.equal(playback.subtitles.length,0)
})

test('a sample never takes priority over the full movie solely because it is an MP4',()=>{
 for(const preview of ['sample.mp4','Samples/clip.mp4','Movie.Sample.720p.mp4','TRAILER.mp4']){
  const files=[{path:preview,size:100},{path:'Feature.mkv',size:2000}]
  assert.equal(findPlayback(files).video?.path,'Feature.mkv')
  assert.equal(findPlayback(files.slice(0,1)).video?.path,preview)
 }
})

test('explicit video choice uses its own captions and falls back if that file disappears',()=>{
 const files=[
  {path:'First.mp4',size:200},{path:'Second.mkv',size:500},
  {path:'First.srt',size:4},{path:'Second.srt',size:5},{path:'Broken.mp4',size:0},
 ]
 const result=findPlayback(files,'Second.mkv')
 assert.deepEqual(result.videos.map(video=>video.path),['First.mp4','Second.mkv'])
 assert.equal(result.video?.path,'Second.mkv')
 assert.equal(result.subtitles[0].path,'Second.srt')
 assert.equal(findPlayback(files,'Missing.mp4').video?.path,'First.mp4')
 assert.equal(findPlayback(files,'First.srt').video?.path,'First.mp4')
})

test('URLs encode hash and untrusted file names as query data',()=>{
 const url=mediaURL('a'.repeat(40),'Film (2026)/Film & Escape.mp4')
 assert.ok(url.startsWith('/api/media/'+ 'a'.repeat(40)+'?path='))
 assert.equal(new URL(url,'http://localhost').searchParams.get('path'),'Film (2026)/Film & Escape.mp4')
})

test('language shortcuts recognize nested subtitle names and ISO-639 aliases',()=>{
 const filenames=['Movie.mp4','Movie.srt','Subs/English.srt','Subs/dan.srt','Subs/fin.srt','Subs/nor.srt','Subs/swe.srt']
 const playback=findPlayback(filenames.map((path,i)=>({path,size:i===0?1000000:100})))
 const labels=new Map(playback.subtitles.map(sub=>[sub.path,[sub.language,sub.label]]))
 assert.deepEqual(labels.get('Subs/English.srt'),['en','English'])
 assert.deepEqual(labels.get('Subs/dan.srt'),['da','Danish'])
 assert.deepEqual(labels.get('Subs/fin.srt'),['fi','Finnish'])
 assert.deepEqual(labels.get('Subs/nor.srt'),['no','Norwegian'])
 assert.deepEqual(labels.get('Subs/swe.srt'),['sv','Swedish'])
 assert.deepEqual(labels.get('Movie.srt'),['en','Default'])
})
