import {test} from 'node:test'
import assert from 'node:assert/strict'
import {findPlayback} from '../src/lib/media.js'

// A YTS release ships one subtitle file per language in a Subs/ folder, with
// 3-letter names. These are the real names from a live torrent.
function ytsFiles(){
 const subPaths=['Subs/English.srt','Subs/ice.srt','Subs/Brazilian.por.srt','Subs/ukr.srt','Subs/tur.srt','Subs/cze.srt','Subs/gre.srt','Subs/nno.srt','Subs/European.por.srt']
 return [
  {path:'Street.Fighter.2026.720p.WEBRip.x264.AAC.mp4',size:1200000000},
  ...subPaths.map(path=>({path,size:90000}))
 ]
}

test('3-letter subtitle codes get readable language names',()=>{
 const {subtitles}=findPlayback(ytsFiles())
 const labels=Object.fromEntries(subtitles.map(s=>[s.path,s.label]))
 assert.equal(labels['Subs/cze.srt'],'Czech')
 assert.equal(labels['Subs/gre.srt'],'Greek')
 assert.equal(labels['Subs/ice.srt'],'Icelandic')
 assert.equal(labels['Subs/ukr.srt'],'Ukrainian')
 assert.equal(labels['Subs/tur.srt'],'Turkish')
 assert.equal(labels['Subs/nno.srt'],'Norwegian')
})

test('one track per language survives, and duplicates collapse',()=>{
 const files=[
  {path:'Movie.2026.mp4',size:1e9},
  {path:'Subs/European.por.srt',size:1},
  {path:'Subs/Brazilian.por.srt',size:1},
  {path:'Subs/por.srt',size:1},
 ]
 const {subtitles}=findPlayback(files)
 const languages=subtitles.map(s=>s.language)
 assert.equal(new Set(languages).size,languages.length,'languages must be unique')
 assert.equal(languages.filter(l=>l==='pt').length,1,'Portuguese must appear once, not three times')
})

test('a large release no longer floods the caption picker',()=>{
 const codes=['eng','fre','ger','ita','spa','por','dan','swe','jpn','kor']
 const many=Array.from({length:35},(_,i)=>({path:'Subs/lang'+i+'.'+codes[i%codes.length]+'.srt',size:90000}))
 const files=[{path:'Movie.2026.mp4',size:1e9},...many]
 const {subtitles}=findPlayback(files)
 assert.ok(subtitles.length<=10,'expected at most one track per language, got '+subtitles.length)
 const langs=subtitles.map(s=>s.language)
 assert.equal(new Set(langs).size,langs.length)
})

test('same language at the same rank collapses to one track',()=>{
 const files=[
  {path:'Movie.2026.mp4',size:1e9},
  {path:'Subs/eng.srt',size:1},
  {path:'Subs/English.srt',size:1},
 ]
 const {subtitles}=findPlayback(files)
 assert.equal(subtitles.length,1,'two English files in the same folder are one choice')
 // Which of the two survives is a tie broken by path, so assert the contract
 // (one English chip) rather than which spelling won.
 assert.equal(subtitles[0].language,'en')
 assert.equal(subtitles[0].label,'English')
})

test('the same language in different places stays available',()=>{
 // A movie's own companion and a stray subtitle elsewhere are different files.
 // Collapsing them on language alone hid real English subtitles behind French.
 const files=[
  {path:'Feature/Feature.2026.mp4',size:1e9},
  {path:'Feature/Feature.2026.en.srt',size:1},
  {path:'Extras/Feature.2026.fr.srt',size:1},
 ]
 const {subtitles}=findPlayback(files)
 const en=subtitles.filter(s=>s.path==='Feature/Feature.2026.en.srt')
 assert.equal(en.length,1,'the movie companion English track must survive')
})
