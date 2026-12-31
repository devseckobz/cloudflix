<script lang="ts">
 import { onMount, tick } from 'svelte'
 import DownloaderSearch from './DownloaderSearch.svelte'
 import SearchSettings from './SearchSettings.svelte'
 import { Button } from '$lib/components/ui/button/index.js'
 import * as Card from '$lib/components/ui/card/index.js'
 import { Badge } from '$lib/components/ui/badge/index.js'
 import { Input } from '$lib/components/ui/input/index.js'
 import { Textarea } from '$lib/components/ui/textarea/index.js'
 import { Progress } from '$lib/components/ui/progress/index.js'
 import { Label } from '$lib/components/ui/label/index.js'
 import { Spinner } from '$lib/components/ui/spinner/index.js'
 import * as Tooltip from '$lib/components/ui/tooltip/index.js'
 import * as Empty from '$lib/components/ui/empty/index.js'
 import * as Dialog from '$lib/components/ui/dialog/index.js'
 import * as Alert from '$lib/components/ui/alert/index.js'
 import * as InputOTP from '$lib/components/ui/input-otp/index.js'
 import * as Pagination from '$lib/components/ui/pagination/index.js'
 import * as ScrollArea from '$lib/components/ui/scroll-area/index.js'
 import * as Avatar from '$lib/components/ui/avatar/index.js'
 import { Skeleton } from '$lib/components/ui/skeleton/index.js'
 import { Toggle } from '$lib/components/ui/toggle/index.js'
 import { confirmDialog } from '$lib/components/ui/alert-dialog/index.js'
 import { Toaster, toast } from '$lib/components/ui/sonner/index.js'
 import { selectLibraryPage, countDownloading, movieSignature } from './lib/library.js'
 import {audioTrackOptions,findPlayback,mediaURL,saveMedia} from './lib/media.js'
 import {createProgressWriter,loadMarkers,progressPosition,storeMarkers,withMarker} from './lib/watch-progress.js'
 import {createPoll} from './lib/poll.js'
 import {createVersionReloadMonitor} from './lib/version-reload.js'
 import {applySubtitleSelection} from './lib/subtitles.js'
 import {findSavedAudio,findSavedCaption,loadPlaybackPreferences,missingNativeAudio,needsExplicitAudioSelection,savePlaybackPreferences} from './lib/playback-preferences.js'
 import type {PlaybackPreferences} from './lib/playback-preferences.js'
 import {directionalControl,focusableControls,isTVBrowser,playerKey} from './lib/player-navigation.js'
 import {attachHLS,supportsHLS,constrainedSource,directRecovery,initialQuality,playableAhead,slowStart} from './lib/hls-player.js'
 import {assessDecoder,copyMode,monitorPlayback} from './lib/engine.js'
 import {copyToClipboard} from './lib/clipboard.js'
 import {browserLabel,clientDetail,describeSession} from './lib/user-agent.js'
 import { Delete, LockKeyhole, Info, Film, Download, Search, Pause, Play, Trash2, HardDrive, HardDriveDownload, Database, Settings, LogOut, Plus, X, CheckCircle2, Shield, Clapperboard, AlertCircle, Star, ChevronLeft, ChevronRight, Maximize2, MonitorPlay, MonitorSmartphone, Users, RefreshCw, ArrowUpCircle, Files, Copy, DownloadCloud, Subtitles, Volume2 } from '@lucide/svelte'

 type Movie = {hash:string,title:string,year:string,genre:string,poster:string,backdrop:string,rating:number,size:number,completed:number,progress:number,status:string,hasOverview?:boolean,ownershipPending?:boolean,converted?:boolean,error?:string,files:{path:string,size:number,completed?:number}[]}
 type InspectedFile = {path:string,size:number,selected:boolean}
 type FileInspection = {available:boolean,fetching?:boolean,files:InspectedFile[],total:number,truncated?:boolean,rejected:boolean,reason:string,message?:string}
 type ResumeState = {hash:string,position:number,title?:string,updatedAt?:number}
 type SessionWatching = {hash:string,title:string,position:number}
 type SessionInfo = {id:string,current:boolean,ip:string,userAgent:string,createdAt:number,lastSeen:number,status:'watching'|'idle'|string,watching:SessionWatching|null}
 let page = $state<'home'|'downloader'|'settings'>(typeof window!=='undefined'&&window.location.pathname==='/settings'?'settings':typeof window!=='undefined'&&window.location.pathname==='/downloader'?'downloader':'home')
 let auth = $state<'loading'|'setup'|'login'|'ready'>('loading')
 let pin = $state('')
 let movies = $state<Movie[]>([])
 type Storage = {known:boolean,total:number,free:number,reserved:number,available:number,headroom:number,error?:string}
 let storage = $state<Storage|null>(null)
 let error = $state('')
 let magnet = $state('')
 let pasteMagnet=$state(false)
 let quickAdd = $state(false)
 let magnetDialog = $state<{title:string,magnet:string}|null>(null)
 let stateLoaded = $state(false)
 let submitting = $state(false)
 let search = $state('')
 let libraryPage = $state(1)
 let queueFilter = $state<'all'|'active'|'completed'>('all')
 let selected = $state<Movie|null>(null)
 let fileViewer = $state<{hash:string,title:string,status:string}|null>(null)
 let inspectedFiles = $state<FileInspection|null>(null)
 let fileViewerLoading = $state(false)
 let fileViewerError = $state('')
 let fileInspectionPolling=false
 let playerVideo = $state<HTMLVideoElement|null>(null)
 let playerDialog = $state<HTMLElement|null>(null)
 let playerOpener:HTMLElement|null=null
 let captionMenuOpen = $state(false)
 let audioMenuOpen = $state(false)
 const tvBrowser=typeof navigator!=='undefined'&&isTVBrowser(navigator.userAgent)
 let playbackVolume = $state(1)
 let playbackMuted = $state(false)
 let playbackError = $state('')
 let compatibleStream = $state<{path:string,attempt:number,start:number,duration:number,play:boolean,audioIndex?:number,quality:number,adaptive:boolean,copy?:'remux'|'audio'}|null>(null)
 let decoder:{usable?:boolean,efficient?:boolean}|undefined
 let copyRejected=false
 let openedAt=0
 let directErrorTimer:ReturnType<typeof setTimeout>|undefined
 let detailsOpen=$state(false)
 let details=$state<string[]>([])
 let qualityMode=$state('auto')
 let directAutoplay=$state(true)
 let lastWait=0
 let directStarted=0
 let recoveringDirect=false
 let stallTimer:ReturnType<typeof setTimeout>|undefined
 const cancelStall=()=>{clearTimeout(stallTimer);stallTimer=undefined}
 const supportsCompatibleStream = typeof document!=='undefined'&&supportsHLS(document.createElement('video'))
 const network=()=>(navigator as Navigator & {connection?:{downlink?:number,saveData?:boolean,effectiveType?:string}}).connection
 let autoplayTimelineSeek=false
 let audioInspectionComplete=false
 let fallbackRequested=false
 let audioInfo = $state<Parameters<typeof assessDecoder>[0]&{present:boolean,needsCompatibility:boolean,videoCompatible?:boolean,duration?:number,tracks?:Parameters<typeof audioTrackOptions>[0]}|null>(null)
 type NativeAudioTracks = ArrayLike<{enabled:boolean}>&EventTarget
 let nativeAudioIndex = $state<number|null>(null)
 let canSelectNativeAudio = $state(false)
 let playbackPreferences = $state<PlaybackPreferences>({})
 let connected = $state(false)
 let version = $state('v0.1.0-alpha')
 let live:EventSource|null = null
 let retryLive:ReturnType<typeof setTimeout>|undefined
 let liveDelay=1000
 let lastMovies=''
 const disconnect=()=>{
   clearTimeout(retryLive)
   live?.close()
   live=null
 }
 let tmdbConfigured = $state(false)
 let tmdbToken = $state('')
 let settingsBusy = $state(false)
 let settingsLoading = $state(false)
 let tmdbChecked = $state(false)
 type UpdateInfo = {currentVersion:string,latestVersion:string,updateAvailable:boolean,updaterReady:boolean,state:string,message:string,updatedAt:number,checkError?:string}
 let updateInfo = $state<UpdateInfo|null>(null)
 let updateChecking = $state(false)
 let updateBusy = $state(false)
 let updateError = $state('')
 // Per-browser resume: the server remembers where this session stopped watching.
 let resumeTarget = $state<ResumeState|null>(null)
 let resumeSeekPending = $state(false)
 let watchingTimer:ReturnType<typeof setInterval>|undefined
 let closingTheater = false
 let markerSession=''
 let markers=$state<ReturnType<typeof loadMarkers>>([])
 const playbackMarker=(hash:string)=>markers.find(entry=>entry.hash===hash)
 const recentPlayback=$derived(markers.find(entry=>movies.some(movie=>movie.hash===entry.hash&&movie.status==='completed')))
 const resetMarkers=()=>{
  storeMarkers(markerSession,[])
  markers=[]
  markerSession=''
 }
 // Settings → Active Sessions.
 let sessions = $state<SessionInfo[]>([])
 let sessionsLoading = $state(false)
 let sessionsError = $state('')
 let sessionsLoaded = $state(false)
 let revokingSession = $state('')
 // Downloader → "Clean up": downloaded files on disk that no queued torrent
 // claims. Scanning is read-only; deleting always asks first.
 let leftoverBytes = $state(0)
 let leftoverCount = $state(0)
 let cleanupBusy = $state(false)
 let leftoverScan:Promise<void>|undefined
 // Ignore the initial server version; reload only when the running binary changes.
 const versionMonitor=createVersionReloadMonitor(()=>window.location.reload())
 let searchOpen=$state(false)
 let searchInput=$state<HTMLInputElement>()
 let searchToggle=$state<HTMLButtonElement>()
 const toggleSearch=async()=>{
  if(page!=='home')navigate('home')
  searchOpen=!searchOpen
  if(!searchOpen)searchLibrary('')
  await tick()
  if(searchOpen)searchInput?.focus()
  else searchToggle?.focus()
 }
 const addMagnet=()=>{
  if(submitting)return
  quickAdd=true
  if(!tmdbChecked&&!settingsLoading)void loadSettings()
 }
 const navigate=(destination:'home'|'downloader'|'settings')=>{
   if(destination==='home'){
    searchOpen=false
    search=''
    libraryPage=1
    spotlightHash=''
   }
   page=destination
   if(destination==='settings'||destination==='downloader')void loadSettings()
   if(destination==='downloader')void scanLeftovers()
   if(destination==='settings')void loadSessions()
   window.scrollTo(0,0)
   const path=destination==='home'?'/':destination==='settings'?'/settings':'/downloader'
   if(window.location.pathname!==path)window.history.pushState({},'',path)
 }
 const formatBytes=(v:number):string=>{
   if (!v) return '0 B'
   const units=['B','KB','MB','GB','TB']
   const rank=Math.min(4,Math.floor(Math.log(v)/Math.log(1024)))
   return (v/1024**rank).toFixed(rank?1:0)+' '+units[rank]
 }
 const percent=(m:Movie)=>Number.isFinite(m.progress)?Math.min(100,Math.max(0,m.progress)):0
 const formatPosition=(seconds:number):string=>{
  if(!Number.isFinite(seconds)||seconds<=0)return '0:00'
  const total=Math.floor(seconds)
  const hours=Math.floor(total/3600)
  const minutes=Math.floor((total%3600)/60)
  const secs=total%60
  return hours?hours+':'+String(minutes).padStart(2,'0')+':'+String(secs).padStart(2,'0'):minutes+':'+String(secs).padStart(2,'0')
 }
 const formatDate=(unix:number):string=>{
  if(!unix)return 'unknown'
  try{return new Date(unix*1000).toLocaleDateString(undefined,{year:'numeric',month:'short',day:'numeric'})}catch{return 'unknown'}
 }
 const formatRelative=(unix:number):string=>{
  if(!unix)return 'unknown'
  const diff=Math.max(0,Math.floor(Date.now()/1000)-unix)
  if(diff<60)return 'just now'
  if(diff<3600)return Math.floor(diff/60)+'m ago'
  if(diff<86400)return Math.floor(diff/3600)+'h ago'
  if(diff<604800)return Math.floor(diff/86400)+'d ago'
  return formatDate(unix)
 }
 const poster=(path:string)=>path?'https://image.tmdb.org/t/p/w500'+path:''
 const backdrop=(path:string)=>path?'https://image.tmdb.org/t/p/w1280'+path:''
 const coverScene=(movie:Movie)=>Number.parseInt(movie.hash.slice(-2),16)%5
 const videoPoster=(movie:Movie)=>{
   const link=network()
   if(link?.saveData||(link?.downlink&&link.downlink<=2))return undefined
   return movie.backdrop?backdrop(movie.backdrop):poster(movie.poster)||undefined
 }
 const completed = $derived(movies.filter(m=>m.status==='completed').length)
 const active = $derived(countDownloading(movies))
 const shelfSize=12
 const libraryView = $derived(selectLibraryPage(movies,search,libraryPage,shelfSize,'recent'))
 let spotlightHash=$state('')
 const features=$derived(movies.filter(movie=>movie.status==='completed').reverse())
 const featured=$derived(features.find(movie=>movie.hash===spotlightHash)??features.find(movie=>movie.hash===recentPlayback?.hash)??features[0])
 const featureMarker=$derived(featured?playbackMarker(featured.hash):undefined)
 let infoHash=$state('')
 let infoOpener:HTMLElement|undefined
 const movieInfo=$derived(infoHash?features.find(movie=>movie.hash===infoHash):undefined)
 const showInfo=(hash:string,opener:HTMLElement)=>{
  infoOpener=opener
  infoHash=hash
 }
 const restoreInfoFocus=(event:Event)=>{
  event.preventDefault()
  if(!selected&&!fileViewer&&!magnetDialog&&infoOpener?.isConnected)infoOpener.focus({preventScroll:true})
  infoOpener=undefined
 }
 $effect(()=>{
  if(infoHash&&(!movieInfo||page!=='home'||selected||auth!=='ready'))infoHash=''
 })
 let overview=$state('')
 let infoOverview=$state('')
 const overviewHash=$derived(page==='home'&&!searchOpen&&libraryView.page===1&&featured?.hasOverview?featured.hash:'')
 const infoOverviewHash=$derived(movieInfo?.hasOverview&&movieInfo.hash!==overviewHash?movieInfo.hash:'')
 const loadOverview=(hash:string,show:(text:string)=>void)=>{
  show('')
  if(!hash)return
  const controller=new AbortController()
  void call('movies/'+encodeURIComponent(hash)+'/overview','GET',undefined,controller.signal).then(data=>{
   if(!controller.signal.aborted&&typeof data.overview==='string')show(data.overview)
  }).catch(()=>{})
  return ()=>controller.abort()
 }
 $effect(()=>loadOverview(overviewHash,text=>overview=text))
 $effect(()=>loadOverview(infoOverviewHash,text=>infoOverview=text))
 const rotateFeature=(direction:number)=>{
  const index=features.indexOf(featured)
  if(index>=0)spotlightHash=features[(index+direction+features.length)%features.length].hash
 }
 const watchFeature=()=>{
  if(!featured)return
  openMovie(featured)
 }
 const changeLibraryPage=async(next:number)=>{
   libraryPage=next
   await tick()
   if(page!=='home'||selected)return
   window.scrollTo(0,0)
   document.querySelector<HTMLElement>('.movie-library-card')?.focus({preventScroll:true})
 }
 const searchLibrary=(query:string)=>{
   search=query
   libraryPage=1
   window.scrollTo(0,0)
 }
 const queueItems = $derived(movies.filter(m=>queueFilter==='all'||(queueFilter==='active'&&m.status!=='completed'&&m.status!=='rejected')||(queueFilter==='completed'&&m.status==='completed')))
 let videoPath=$state<string>()
 const selectedPlayback = $derived(findPlayback(selected?.files??[],videoPath))
 const videoChoices=$derived(selectedPlayback.videos)
 const selectedIsMKV = $derived(Boolean(selectedPlayback.video?.path.toLowerCase().endsWith('.mkv')))
 const activeCompatibleStream = $derived(compatibleStream?.path===selectedPlayback.video?.path?compatibleStream:null)
 const audioOptions = $derived(audioTrackOptions(audioInfo?.tracks??[]))
 const preferredAudio = $derived(audioOptions.find(track=>track.default)??audioOptions[0])
 const savedAudio = $derived(findSavedAudio(audioOptions,playbackPreferences.audio))
 const selectedAudioIndex = $derived(activeCompatibleStream?.audioIndex??nativeAudioIndex??savedAudio?.index??preferredAudio?.index)
 const streamDuration = $derived(audioInfo?.duration||activeCompatibleStream?.duration||0)
 const audioInfoURL = $derived(selected?.status==='completed'&&selectedPlayback.video
   ?'playback/'+encodeURIComponent(selected.hash)+'/audio?path='+encodeURIComponent(selectedPlayback.video.path)
   :'')
 const playbackVideoURL = $derived(selected&&selectedPlayback.video
   ?(activeCompatibleStream
     ?'/api/playback/'+encodeURIComponent(selected.hash)+(activeCompatibleStream.copy?'/copy.m3u8?path=':'/hls.m3u8?path=')+encodeURIComponent(selectedPlayback.video.path)+'&start='+activeCompatibleStream.start+'&attempt='+activeCompatibleStream.attempt
       +(activeCompatibleStream.copy?'':(activeCompatibleStream.adaptive?'&quality=auto&initial=':'&quality=')+activeCompatibleStream.quality)
       +(activeCompatibleStream.audioIndex===undefined?'':'&audio='+activeCompatibleStream.audioIndex)
     :mediaURL(selected.hash,selectedPlayback.video.path))
   :'')
 const playbackTracks = $derived(selectedPlayback.subtitles.map(s=>({
   path:s.path,label:s.label,language:s.language,src:selected?mediaURL(selected.hash,s.path):''
 })))
 const selectedSubtitle = $derived(findSavedCaption(playbackTracks,playbackPreferences.caption))
 const statusLabel=(status:string)=>status==='metadata'?'Checking files':status==='completed'?'Completed':status==='downloading'?'Downloading':status==='paused'?'Paused':status==='rejected'?'Rejected':status
 const returnToPIN=()=>{
   if(auth!=='ready')return
   resetMarkers()
   auth='login'
   disconnect()
   window.location.reload()
 }
 const call = async (path:string,method='GET',data?:object,signal?:AbortSignal)=>{
   let response:Response
   try{
     response=await fetch('/api/'+path,{method,credentials:'same-origin',headers:data?{'Content-Type':'application/json'}:{},body:data?JSON.stringify(data):undefined,signal})
   }catch{
     if(signal?.aborted)throw new Error('Cloudflix took too long to respond. Try again.')
     throw new Error('Cloudflix is unreachable. Check that the server is running and reload.')
   }
   const result=await response.json().catch(()=>{
     if(signal?.aborted)throw new Error('Cloudflix took too long to respond. Try again.')
     return {error:''}
   })
   if(!response.ok){
     if(response.status===429)throw new Error(result.error||'Too many attempts. Try again in 15 minutes.')
     if(response.status===403)throw new Error('Login request was rejected by the server. Reload this page and try again.')
     if(response.status===401 && path==='auth/login')throw new Error('Incorrect PIN. Check the six digits and try again.')
     if(response.status===401)returnToPIN()
     throw Object.assign(new Error(result.error||'Server error (HTTP '+response.status+').'),{status:response.status})
   }
   return result
 }
 // Sonner owns the toast lifecycle (auto-dismiss, stacking, a11y live region).
 const notify=(message:string)=>toast.success(message)
 const fail=(message:string)=>toast.error(message)
 // Captions are chosen from one dropdown whose first option is "None", so the
 // control reads as a single value instead of a toggle plus a language grid.
 // A YTS release can carry 31 languages; as chips that was an unreadable wall.
 const syncSubtitleTracks=()=>{
   const index=selectedSubtitle
   applySubtitleSelection(playerVideo,index)
 }
 const selectCaptionTrack=(value:string)=>{
   const index=value==='none'?-1:Number(value)
   if(!Number.isInteger(index)||index<-1||index>=playbackTracks.length)return
   const track=playbackTracks[index]
   playbackPreferences={...playbackPreferences,caption:track?{path:track.path,language:track.language,label:track.label}:null}
   if(selected)savePlaybackPreferences(selected.hash,playbackPreferences)
   syncSubtitleTracks()
 }
 $effect(()=>{if(playbackTracks.length)syncSubtitleTracks()})
 // ---------------------------------------------------------------- resume state
 let reportedPause=false
 const postWatching=createProgressWriter(async(hash,position,paused)=>{
  if(auth!=='ready')return
  const controller=new AbortController()
  const timeout=setTimeout(()=>controller.abort(),10000)
  try{await call('session/watching','POST',{hash,position:Math.max(0,position),paused:paused||undefined},controller.signal)}
  finally{clearTimeout(timeout)}
 })
 const moviePosition=(video:HTMLVideoElement|null)=>video?.currentTime??0
 const saveProgressNow=(reason:Parameters<typeof progressPosition>[1]='tick')=>{
  const video=playerVideo
  const movie=selected
  if(closingTheater||auth!=='ready'||!video||!movie||movie.status!=='completed'||resumeSeekPending)return
  const position=progressPosition(video,reason)
  if(position===null)return
  const path=selectedPlayback.video?.path
  const duration=streamDuration||video.duration
  if(path&&(position===0||Number.isFinite(duration)&&duration>0)){
   markers=withMarker(markers,{hash:movie.hash,path,position,duration})
   storeMarkers(markerSession,markers)
  }
  if(reason!=='dismiss'){
   reportedPause=video.paused&&position>0
   void postWatching(movie.hash,position,reportedPause)
  }
 }
 const startWatchingTimer=()=>{
  stopWatchingTimer()
  watchingTimer=setInterval(saveProgressNow,5000)
 }
 const stopWatchingTimer=()=>{
  if(watchingTimer!==undefined){clearInterval(watchingTimer);watchingTimer=undefined}
 }
 // Only ever seek once the element has metadata, and never to 0 or past the end.
 const applyResumeSeek=async()=>{
  const video=playerVideo
  const target=resumeTarget
  if(!resumeSeekPending||!video||!target)return
  if(!selected||selected.hash!==target.hash||selected.status!=='completed'){resumeSeekPending=false;resumeTarget=null;return}
  const position=Number(target.position)
  resumeSeekPending=false
  resumeTarget=null
  if(!Number.isFinite(position)||position<=0)return
  try{
   if(video.readyState<1){
    await new Promise<void>((resolve)=>{
     const done=()=>{video.removeEventListener('loadedmetadata',done);resolve()}
     video.addEventListener('loadedmetadata',done)
     setTimeout(done,4000)
    })
   }
   if(video!==playerVideo)return
   if(!Number.isFinite(video.duration)||video.duration<=0)return
   if(position>=video.duration-1)return
   video.currentTime=position
   if(!activeCompatibleStream)notify('Resumed from '+formatPosition(position))
  }catch{}
 }
 const handleMetadata=()=>{
  syncSubtitleTracks()
  playbackError=''
  void applyResumeSeek()
  if(playerVideo?.autoplay&&!activeCompatibleStream)scheduleRecovery(playerVideo,'startup')
 }
 const handlePause=(event:Event)=>{
  if(event.currentTarget!==playerVideo||!playerVideo?.paused)return
  stopWatchingTimer()
  saveProgressNow('pause')
 }
 const scheduleRecovery=(video:HTMLVideoElement,phase:'stall'|'metadata'|'startup'='stall')=>{
  const copy=activeCompatibleStream?.copy
  if(qualityMode!=='auto'||!supportsCompatibleStream||(activeCompatibleStream&&!copy)||video.seeking||video.ended)return
  const startup=phase!=='stall'
  const now=performance.now()
  const {delay,quality}=directRecovery(startup,directStarted,lastWait,now)
  if(!startup)lastWait=now
  cancelStall()
  stallTimer=setTimeout(()=>{
   stallTimer=undefined
   if(video!==playerVideo||video.ended||video.seeking||qualityMode!=='auto'||document.hidden||playbackError)return
   if(phase==='metadata'){
    if(!video.autoplay||video.readyState!==HTMLMediaElement.HAVE_NOTHING||resumeSeekPending)return
   }else if(startup){
    if(!video.autoplay||video.currentTime>0.1||video.readyState>=HTMLMediaElement.HAVE_ENOUGH_DATA)return
    const elapsed=Math.min(1.6,(performance.now()-directStarted)/1000)
    if(!slowStart(playableAhead(video.buffered,video.currentTime),elapsed,video.duration-video.currentTime))return
   }else if(video.paused||video.readyState>=HTMLMediaElement.HAVE_FUTURE_DATA)return
   if(copy)copyRejected=true
   recoveringDirect=!copy
   startCompatibleStream(video.currentTime,true,selectedAudioIndex,quality)
  },copy?Math.max(3000,delay):phase==='metadata'?Math.max(0,900-(now-directStarted)):delay)
 }
 const handlePlaybackLoading=(event:Event)=>{
  const video=playerVideo
  if(!video||event.currentTarget!==video)return
  if(event.type==='waiting'&&!video.paused&&!video.seeking)scheduleRecovery(video)
  if(event.type==='seeking'){cancelStall();lastWait=0}
 }
 const handlePlaybackReady=(event:Event)=>{
  const video=playerVideo
  if(!video||event.currentTarget!==video||video.seeking)return
  if(event.type==='playing'||event.type==='ended')cancelStall()
  if(event.type==='ended'){
   stopWatchingTimer()
   saveProgressNow('ended')
   return
  }
  if(event.type==='playing'&&!video.paused){
   if(reportedPause)saveProgressNow()
   startWatchingTimer()
  }
  if(event.type==='seeked'&&autoplayTimelineSeek){
   autoplayTimelineSeek=false
   if(video.paused&&!video.ended)void video.play().catch(()=>{})
  }
  if(event.type==='seeked'&&video.paused)saveProgressNow('seeked')
  // A waiting event during a seek is ignored until the new position is known.
  if(event.type==='seeked'&&!video.paused&&video.readyState<HTMLMediaElement.HAVE_FUTURE_DATA)scheduleRecovery(video)
 }
 const failPlayback=(video:HTMLVideoElement)=>{
  if(video!==playerVideo)return
  if(activeCompatibleStream?.copy){
   copyRejected=true
   const {audioIndex,play,start}=activeCompatibleStream
   // Preserve an explicit return to zero. Only an unopened playlist has
   // no timeline of its own and still needs the original resume position.
   const pending=resumeSeekPending||(!video.dataset.playingMs&&video.readyState===0&&!video.seeking)
   startCompatibleStream(pending?start:video.currentTime,pending?play:!video.paused||!!video.error,audioIndex)
   return
  }
  if(recoveringDirect&&activeCompatibleStream&&qualityMode==='auto'){
   changeQuality('original',true)
   notify('Streaming is unavailable. Playing the original file.')
   return
  }
  if(supportsCompatibleStream&&!activeCompatibleStream&&selectedPlayback.video){
   fallbackRequested=true
   if(audioInspectionComplete)startCompatibleStream()
   else if(!playbackPreferences.audio){
    // A native container error can arrive before the shared probe. Give a
    // fast probe a chance to avoid transcoding an otherwise usable stream.
    clearTimeout(directErrorTimer)
    directErrorTimer=setTimeout(()=>{
     if(video===playerVideo&&fallbackRequested&&!activeCompatibleStream)startCompatibleStream()
    },400)
   }
   return
  }
  playbackError=activeCompatibleStream
    ?'The compatibility stream could not play. Try again or download the file.'
    :selectedIsMKV
      ?'This browser could not play the original MKV.'
      :'Your browser could not play this video.'
 }
 const handlePlaybackError=(event:Event)=>{
  if(event.currentTarget instanceof HTMLVideoElement)failPlayback(event.currentTarget)
 }
 const getNativeAudioTracks=(video:HTMLVideoElement|null)=>(video as (HTMLVideoElement&{audioTracks?:NativeAudioTracks})|null)?.audioTracks
 $effect(()=>{
  const list=getNativeAudioTracks(playerVideo)
  const options=audioOptions
  const restoreIndex=options.findIndex(track=>track.index===savedAudio?.index)
  canSelectNativeAudio=false
  nativeAudioIndex=null
  if(!list||activeCompatibleStream||options.length<2)return
  let restorePending=restoreIndex>=0
  const sync=()=>{
   const complete=list.length===options.length
   canSelectNativeAudio=complete
   if(complete&&restorePending){
    restorePending=false
    for(let i=0;i<list.length;i++)list[i].enabled=i===restoreIndex
   }
   nativeAudioIndex=complete?options[Array.from(list).findIndex(track=>track.enabled)]?.index??null:null
  }
  const events=['addtrack','removetrack','change']
  for(const event of events)list.addEventListener(event,sync)
  sync()
  return ()=>{for(const event of events)list.removeEventListener(event,sync)}
 })
 const selectAudioTrack=(value:string)=>{
  const index=Number(value)
  const ordinal=audioOptions.findIndex(track=>track.index===index)
  if(ordinal<0||index===selectedAudioIndex)return
  const list=getNativeAudioTracks(playerVideo)
  if(!(canSelectNativeAudio&&list?.length===audioOptions.length)&&!supportsCompatibleStream)return
  const track=audioOptions[ordinal]
  playbackPreferences={...playbackPreferences,audio:{index,language:track.language,title:track.title}}
  if(selected)savePlaybackPreferences(selected.hash,playbackPreferences)
  if(canSelectNativeAudio&&list?.length===audioOptions.length&&!(supportsCompatibleStream&&track.needsCompatibility)){
   for(let i=0;i<list.length;i++)list[i].enabled=i===ordinal
   nativeAudioIndex=index
   return
  }
  if(supportsCompatibleStream){
   recoveringDirect=false
   startCompatibleStream(undefined,!playerVideo||!playerVideo.paused,index)
  }
 }
 const startCompatibleStream=(position?:number,play=true,audioIndex=selectedAudioIndex,quality=activeCompatibleStream?.quality??720)=>{
  cancelStall()
  clearTimeout(directErrorTimer)
  const path=selectedPlayback.video?.path
  if(!path)return
  const prior=activeCompatibleStream
  if(playerVideo?.dataset.playingMs)openedAt=performance.now()
  const nativeDuration=prior?0:playerVideo?.duration??0
  const duration=streamDuration||(Number.isFinite(nativeDuration)?nativeDuration:0)
  const elapsed=moviePosition(playerVideo)
  const current=!prior&&elapsed<1?0:elapsed
  const requested=position??(resumeSeekPending&&resumeTarget?.hash===selected?.hash
    ?resumeTarget?.position??0:current)
  const bounded=Math.max(0,duration>0?Math.min(requested,duration-0.25):requested)
  const start=Number.isFinite(bounded)?Math.floor(bounded*1000)/1000:0
  resumeTarget=start>0&&selected?{hash:selected.hash,position:start}:null
  resumeSeekPending=resumeTarget!==null
  autoplayTimelineSeek=false
  fallbackRequested=false
  playbackError=''
  if(qualityMode==='original')qualityMode='auto'
  const adaptive=qualityMode==='auto'
  const link=network()
  const copy=copyMode({source:audioInfo,track:audioOptions.find(t=>t.index===audioIndex)??preferredAudio,
   auto:adaptive,recovering:recoveringDirect,rejected:copyRejected,decoder:decoder?.usable,link})
  if(adaptive){
   quality=initialQuality(link?.saveData?240:decoder?.efficient===false?Math.min(quality,480):quality,link?.downlink,recoveringDirect)
  }
  compatibleStream={path,attempt:(prior?.attempt??0)+1,start,duration,play,audioIndex,quality,adaptive,copy}
 }
 const changeQuality=(value:string,recover=false)=>{
  const video=playerVideo
  if(!selected||!video)return
  cancelStall()
  lastWait=0
  recoveringDirect=false
  qualityMode=value
  const position=resumeSeekPending?resumeTarget?.position??0:video.currentTime
  const play=recover||!video.paused||Boolean(playbackError)||(video.readyState===0&&video.autoplay)
  if(value==='auto'){
   if(activeCompatibleStream)startCompatibleStream(position,play,selectedAudioIndex,activeCompatibleStream.quality)
   else if(needsExplicitAudioSelection(audioOptions,savedAudio,getNativeAudioTracks(video)?.length,audioInfo?.needsCompatibility)){
    startCompatibleStream(position,play,savedAudio?.index??preferredAudio?.index)
   }
   else if(!video.paused&&video.readyState<HTMLMediaElement.HAVE_FUTURE_DATA)scheduleRecovery(video)
   return
  }
  if(value!=='original'){
   if(!playbackError&&!activeCompatibleStream?.adaptive&&activeCompatibleStream?.quality===Number(value))return
   startCompatibleStream(position,play,selectedAudioIndex,Number(value))
  }else if(activeCompatibleStream){
   openedAt=performance.now()
   resumeTarget=position>0?{hash:selected.hash,position}:null
   resumeSeekPending=Boolean(resumeTarget)
   playbackError=''
   directAutoplay=play
   compatibleStream=null
  }
 }
 const inspectAudio=async(endpoint:string,signal:AbortSignal)=>{
  try{return await call(endpoint,'GET',undefined,signal)}
  catch(error){
   if((error as {status?:number}).status!==503||signal.aborted)throw error
   await new Promise(resolve=>setTimeout(resolve,500))
   if(signal.aborted)throw error
   return call(endpoint,'GET',undefined,signal)
  }
 }
 $effect(()=>{
  const endpoint=audioInfoURL
  audioInfo=null
  decoder=undefined
  copyRejected=false
  audioInspectionComplete=false
  if(!endpoint)return
  let active=true
  const controller=new AbortController()
  const timeout=setTimeout(()=>controller.abort(),5000)
  void inspectAudio(endpoint,controller.signal).then(async info=>{
   if(controller.signal.aborted||audioInfoURL!==endpoint||typeof info?.present!=='boolean')return
   const profile=await assessDecoder(info)
   if(controller.signal.aborted||audioInfoURL!==endpoint)return
   decoder=profile
   audioInfo=info
   const video=playerVideo
   const desiredAudio=savedAudio??preferredAudio
   const needsAudioSwitch=needsExplicitAudioSelection(audioOptions,savedAudio,getNativeAudioTracks(video)?.length,info.needsCompatibility)
   const needsTVStream=tvBrowser&&(selectedIsMKV||info.videoCompatible===false)
   const cannotDecode=profile?.usable===false&&info.copyVideo&&video?.readyState===0
   const stream=activeCompatibleStream
   if(needsAudioSwitch)recoveringDirect=false
   if(stream){
    // A slow inspection can finish after a quality change or startup fallback.
    if(stream.audioIndex===undefined&&savedAudio&&savedAudio.index!==preferredAudio?.index){
     startCompatibleStream(undefined,!video||video.readyState<2?stream.play:!video.paused,savedAudio.index,stream.quality)
    }
   }else if((fallbackRequested||qualityMode==='auto'&&(needsAudioSwitch||needsTVStream||cannotDecode))&&supportsCompatibleStream){
    startCompatibleStream(undefined,fallbackRequested||!video||video.readyState<2||!video.paused,desiredAudio?.index)
   }else if(video?.autoplay&&video.readyState===0&&!resumeSeekPending&&
     constrainedSource(selectedPlayback.video?.size??0,info.duration,network()?.downlink)){
    scheduleRecovery(video,'metadata')
   }
  }).catch(()=>{}).finally(()=>{
   clearTimeout(timeout)
   if(!active||audioInfoURL!==endpoint)return
   audioInspectionComplete=true
   if(fallbackRequested&&!activeCompatibleStream)startCompatibleStream()
  })
  return ()=>{active=false;clearTimeout(timeout);controller.abort()}
 })
 const mountVideo=(node:HTMLVideoElement,stream:{url:string,start:number}|null)=>{
  if(!stream)directStarted=performance.now()
  const current=activeCompatibleStream
  const mode=current?.copy??(current?current.adaptive?'adaptive':'fixed':'direct')
  const unmonitor=monitorPlayback(node,mode,openedAt)
  let audioStart:number|undefined
  const resetAudioCheck=()=>{audioStart=undefined}
  const checkAudio=()=>{
   if(node!==playerVideo||node.paused||node.seeking||node.ended||node.muted||node.volume===0||
     qualityMode!=='auto'||!audioInfo?.present||(activeCompatibleStream&&!current?.copy)||playbackError){
    resetAudioCheck()
    return
   }
   audioStart??=node.currentTime
   if(node.currentTime-audioStart<2)return
   if(missingNativeAudio(node as HTMLVideoElement&Parameters<typeof missingNativeAudio>[0])){
    if(current?.copy)copyRejected=true
    recoveringDirect=false
    startCompatibleStream(node.currentTime,true)
   }
   node.removeEventListener('timeupdate',checkAudio)
  }
  if((!stream||current?.copy)&&supportsCompatibleStream){
   node.addEventListener('timeupdate',checkAudio)
   node.addEventListener('seeking',resetAudioCheck)
  }
  node.addEventListener('pause',cancelStall)
  const detach=stream?attachHLS(node,{...stream,copy:Boolean(current?.copy),preferNative:tvBrowser,onFailure:()=>failPlayback(node)}):undefined
  return {destroy(){
   clearTimeout(directErrorTimer)
   unmonitor()
   node.removeEventListener('timeupdate',checkAudio)
   node.removeEventListener('seeking',resetAudioCheck)
   node.removeEventListener('pause',cancelStall)
   detach?.()
   node.removeAttribute('src')
   node.load()
  }}
 }
 $effect(()=>{
  const video=playerVideo
  if(!detailsOpen||!video)return
  const update=()=>{
   const data=video.dataset
   const dropped=video.getVideoPlaybackQuality?.().droppedVideoFrames
   if(dropped!==undefined)data.droppedFrames=String(dropped)
   details=[
    video.videoHeight?video.videoWidth+' × '+video.videoHeight:'',
    data.firstFrameMs?'First frame '+data.firstFrameMs+' ms':data.playingMs?'Playing after '+data.playingMs+' ms':'',
    data.lastSeekMs?'Last seek '+data.lastSeekMs+' ms':'',
    playableAhead(video.buffered,video.currentTime).toFixed(1)+' s buffered',
    (data.stalls??0)+(data.stalls==='1'?' stall':' stalls'),
    dropped===undefined?'':dropped+(dropped===1?' dropped frame':' dropped frames')
   ].filter(Boolean)
  }
  update()
  const timer=setInterval(update,1000)
  return ()=>clearInterval(timer)
 })
 const loadResume=async()=>{
  try{
   const data=await call('session')
   if(auth!=='ready')return
   markerSession=typeof data?.sessionId==='string'?data.sessionId:''
   const local=loadMarkers(markerSession)
   markers=[...markers,...local.filter(entry=>!playbackMarker(entry.hash))]
   const resume=data?.resume
   if(!resume||typeof resume.hash!=='string'||!resume.hash)return
   if(selected||fileViewer)return
   if(openedTheater)return
   const movie=movies.find(m=>m.hash===resume.hash)
   if(!movie||movie.status!=='completed')return
   const position=Number(resume.position)
   if(!Number.isFinite(position)||position<=0)return
   const target:ResumeState={hash:resume.hash,position,title:resume.title,updatedAt:resume.updatedAt}
   openMovie(movie,target)
  }catch{}
 }
 const sessionRead=createPoll()
 const updateRead=createPoll()
 const settingsRead=createPoll()
 $effect(()=>{
  if(auth!=='ready'||page!=='settings'){
   sessionRead.cancel()
   updateRead.cancel()
   sessionsLoading=false
   updateChecking=false
  }
  if(auth!=='ready'||page==='home'){
   settingsRead.cancel()
   settingsLoading=false
  }
 })
 const loadSessions=async(quiet=false)=>{
  if(page!=='settings'||auth!=='ready'||revokingSession)return
  const request=sessionRead.begin(quiet)
  if(!request)return
  if(!quiet)sessionsLoading=true
  try{
   const data=await call('sessions','GET',undefined,request.signal)
   if(!request.current()||request.signal.aborted)return
   sessions=Array.isArray(data?.sessions)?(data.sessions as SessionInfo[]):[]
   sessionsLoaded=true
   sessionsError=''
  }catch(e){
   if(request.current())sessionsError=(e as Error).message
  }finally{
   if(request.current())sessionsLoading=false
   request.finish()
  }
 }
 const revokeSession=async(id:string)=>{
  if(!id||revokingSession)return
  sessionRead.cancel()
  sessionsLoading=false
  revokingSession=id
  sessionsError=''
  try{
   await call('sessions/'+encodeURIComponent(id),'DELETE')
   sessions=sessions.filter(session=>session.id!==id)
   notify('That device has been signed out.')
  }catch(e){
   sessionsError=(e as Error).message
   return
  }finally{
   revokingSession=''
  }
  await loadSessions(true)
 }
 let openedTheater=false
 const openMovie=(movie:Movie,resume?:ResumeState|null,path?:string)=>{
   openedAt=performance.now()
   detailsOpen=false
   openedTheater=true
   spotlightHash=''
   reportedPause=false
   stopWatchingTimer()
   const marker=playbackMarker(movie.hash)
   videoPath=path??marker?.path
   if(!history.state?.cloudflixMovie)history.pushState({cloudflixMovie:movie.hash},'')
   else if(history.state.cloudflixMovie!==movie.hash)history.replaceState({cloudflixMovie:movie.hash},'')
   cancelStall()
   lastWait=0
   qualityMode='auto'
   recoveringDirect=false
   directAutoplay=true
   const focused=document.activeElement
   playerOpener=focused instanceof HTMLElement&&(focused.dataset.movieHash===movie.hash||focused.dataset.feature===movie.hash)?focused:
     Array.from(document.querySelectorAll<HTMLElement>('[data-movie-hash]')).find(control=>control.dataset.movieHash===movie.hash)??null
   playbackError=''
   autoplayTimelineSeek=false
   fallbackRequested=false
   audioInspectionComplete=false
   compatibleStream=null
   playerVideo=null
   playbackPreferences=loadPlaybackPreferences(movie.hash)
   closingTheater=false
   resumeTarget=resume===undefined?marker??null:resume
   resumeSeekPending=Boolean(resumeTarget)
   selected=movie
 }
 const changeVideoFile=(path:string)=>{
   if(!selected||path===selectedPlayback.video?.path||!videoChoices.some(file=>file.path===path))return
   const hash=selected.hash
   markers=markers.filter(entry=>entry.hash!==hash)
   storeMarkers(markerSession,markers)
   void postWatching(hash,0)
   openMovie(selected,null,path)
 }
 $effect(()=>{
  playerDialog?.focus({preventScroll:true})
 })
 const closeMovie=()=>{
   const back=selected&&history.state?.cloudflixMovie===selected.hash
   dismissMovie()
   if(back)history.back()
 }
 const dismissMovie=()=>{
   cancelStall()
   const video=playerVideo
   const movie=selected
   stopWatchingTimer()
   saveProgressNow('dismiss')
   // Clear the server-side resume point for this browser. The pause event that
   // follows must not re-post the old position, so suppress it for this tick.
   closingTheater=true
   if(movie&&movie.status==='completed'){
     void postWatching(movie.hash,0)
   }
   video?.pause()
   playerVideo=null
   selected=null
   videoPath=undefined
   captionMenuOpen=false
   audioMenuOpen=false
   playbackPreferences={}
   playbackError=''
   fallbackRequested=false
   compatibleStream=null
   resumeTarget=null
   resumeSeekPending=false
   const opener=playerOpener
   playerOpener=null
   void tick().then(()=>{
    if(selected)return
    const target=opener?.isConnected?opener:document.querySelector<HTMLElement>('.feature-action button')
    target?.focus({preventScroll:true})
   })
 }
 const jumpPlayback=(seconds:number)=>{
   const video=playerVideo
   if(!video)return
   const position=Math.max(0,moviePosition(video)+seconds)
   if(Number.isFinite(video.duration)&&video.duration>0){
    autoplayTimelineSeek=Boolean(activeCompatibleStream&&video.paused)
    video.currentTime=Math.min(video.duration,position)
   }
 }
 const handlePlayerKeys=(event:KeyboardEvent)=>{
   if(event.defaultPrevented||event.altKey||event.ctrlKey||event.metaKey)return
   const key=playerKey(event)
   const direction=['ArrowLeft','ArrowRight','ArrowUp','ArrowDown'].includes(key)
   const target=document.activeElement
   const dialog=playerDialog
   if(!selected||!dialog||fileViewer){
    if(!selected&&tvBrowser&&auth==='ready'&&direction&&!fileViewer&&!magnetDialog&&
       !target?.matches('input,textarea,select,[contenteditable=true]')&&!document.querySelector('[role=alertdialog]')){
     const controls=focusableControls(document.querySelector('.movie-info,.quick-add,.source-dialog')??document.body)
     const next=target instanceof HTMLElement&&controls.includes(target)
      ?directionalControl(controls,target,key)
      :controls.find(button=>button.matches('.movie-library-card,.queue-watch-button'))??controls[0]
     if(next){event.preventDefault();next.focus()}
    }
    return
   }
   const back=key==='Escape'||key==='BrowserBack'||key==='GoBack'||key==='Back'||(tvBrowser&&key==='Backspace')
   // Native menus own up/down. A TV remote also needs a way to leave the field.
   if(target instanceof HTMLSelectElement&&!back&&!(tvBrowser&&(key==='ArrowLeft'||key==='ArrowRight')))return
   if(captionMenuOpen||audioMenuOpen){
    if(back){event.preventDefault();captionMenuOpen=false;audioMenuOpen=false}
    return
   }
   if(back){
    event.preventDefault()
    if(document.fullscreenElement)void document.exitFullscreen().catch(()=>{})
    else closeMovie()
    return
   }
   const video=playerVideo
   if(video&&(['MediaPlay','MediaPause','MediaPlayPause'].includes(key)||
      ((target===dialog||target===video)&&(key==='Enter'||key===' ')))){
    event.preventDefault()
    if(event.repeat)return
    if(key==='MediaPause'||(key!=='MediaPlay'&&!video.paused&&!video.ended))video.pause()
    else if(activeCompatibleStream&&video.ended)startCompatibleStream(0)
    else void video.play().catch(()=>{})
    return
   }
   if(key==='MediaFastForward'||key==='MediaRewind'){
    event.preventDefault()
    if(!event.repeat)jumpPlayback(key==='MediaFastForward'?10:-10)
    return
   }
   const scope=document.fullscreenElement??dialog
   if(direction&&(key==='ArrowLeft'||key==='ArrowRight')){
    if(target===video){
     event.preventDefault()
     if(!event.repeat)jumpPlayback(key==='ArrowRight'?10:-10)
     return
    }
    if(target?.matches('input[type=range]'))return
   }
   if(!direction&&key!=='Tab')return
   const controls=focusableControls(scope)
   if(!controls.length)return
   const current=target instanceof HTMLElement?controls.indexOf(target):-1
   if(key==='Tab'){
    if(current<0||(event.shiftKey?current===0:current===controls.length-1)){
     event.preventDefault()
     controls[event.shiftKey?controls.length-1:0].focus()
    }
    return
   }
   const next=current>=0?directionalControl(controls,controls[current],key)
    :controls.find(element=>element.matches('.cinema-video'))??controls[0]
   event.preventDefault()
   next?.focus()
 }
 const closeFileViewer=()=>{
   fileViewer=null
   inspectedFiles=null
   fileViewerLoading=false
   fileViewerError=''
 }
 const loadFileList=async(hash:string,retry=false,quiet=false)=>{
   if(quiet && fileInspectionPolling)return
   if(quiet)fileInspectionPolling=true
   if(!quiet)fileViewerLoading=true
   fileViewerError=''
   try{
     const result=retry
       ?await call('torrents/'+encodeURIComponent(hash)+'/files?retry=1')
       :await call('torrents/'+encodeURIComponent(hash)+'/files')
     if(fileViewer?.hash===hash)inspectedFiles=result as FileInspection
   }catch(e){
     if(fileViewer?.hash===hash)fileViewerError=(e as Error).message
   }finally{
     if(quiet)fileInspectionPolling=false
     if(fileViewer?.hash===hash)fileViewerLoading=false
   }
 }
 const showFiles=async(movie:Pick<Movie,'hash'|'title'|'status'>)=>{
   // Rejected torrents may need their metadata fetched again after a restart.
   fileViewer={hash:movie.hash,title:movie.title,status:movie.status}
   inspectedFiles=null
   fileViewerError=''
   await loadFileList(movie.hash)
 }
 const retryFileInspection=async()=>{
   if(!fileViewer)return
   inspectedFiles=null
   await loadFileList(fileViewer.hash,true)
 }
 // Download the library file even when the player is streaming a lower quality.
 const downloadOriginal=()=>{
   if(!selected||!selectedPlayback.video)return
   const file=selectedPlayback.video.path.split('/').pop()||selected.title
   saveMedia(selected.hash,selectedPlayback.video.path,file)
   notify('Saving '+file)
 }
 const enterFullscreen=async()=>{
   const video=playerVideo
   if(!video)return
   try{
     if(document.fullscreenElement===video)await document.exitFullscreen()
     else if(video.requestFullscreen)await video.requestFullscreen()
     else (video as HTMLVideoElement & {webkitEnterFullscreen?:()=>void}).webkitEnterFullscreen?.()
   }catch{fail('Fullscreen is unavailable in this browser.')}
 }
 const loadUpdateInfo=async(quiet=false)=>{
   if(page!=='settings'||auth!=='ready'||updateChecking||updateBusy)return
   const request=updateRead.begin(quiet)
   if(!request)return
   if(!quiet)updateChecking=true
   try{
     const data=await call(quiet?'updates':'updates?refresh=1','GET',undefined,request.signal)
     if(!request.current()||request.signal.aborted)return
     // Settings polling detects a newly installed version even if SSE is offline.
     if(versionMonitor.observe(data.currentVersion))return
     updateInfo=data as UpdateInfo
     updateError=''
   }catch(e){
     if(!quiet&&request.current())updateError=(e as Error).message
   }finally{
     if(request.current())updateChecking=false
     request.finish()
   }
 }
 const startUpdate=async()=>{
   if(!updateInfo?.updateAvailable||!updateInfo.updaterReady||updateBusy)return
   const ok=await confirmDialog({
     title:'Install Cloudflix '+updateInfo.latestVersion+'?',
     description:'Your server will restart briefly. Your movies, PIN and settings are preserved.',
     confirmLabel:'Install update',
   })
   if(ok!==true)return
   updateRead.cancel()
   updateChecking=false
   updateBusy=true
   updateError=''
   try{
     await call('updates','POST',{})
     notify('Update requested. Cloudflix will restart automatically.')
   }catch(e){updateError=(e as Error).message;return}
   finally{updateBusy=false}
   await loadUpdateInfo(true)
 }
 const loadSettings=async()=>{
   if(settingsBusy)return
   const request=settingsRead.begin(false)
   if(!request)return
   settingsLoading=true
   try{
     const result=await call('settings','GET',undefined,request.signal)
     if(!request.current()||request.signal.aborted)return
     tmdbConfigured=Boolean(result.tmdbConfigured)
     tmdbChecked=true
   }catch(e){if(request.current())fail((e as Error).message)}
   finally{
     if(request.current()){
      settingsLoading=false
      if(page==='settings')void loadUpdateInfo(true)
     }
     request.finish()
   }
 }
 // Ask the server which files on disk no queued torrent claims. Read-only, so
 // it is safe to run whenever the Downloader page opens.
 const scanLeftovers=async()=>{
   if(leftoverScan)return leftoverScan
   leftoverScan=(async()=>{
     try{
       const result=await call('storage/leftovers')
       leftoverCount=Number(result?.count)||0
       leftoverBytes=Number(result?.bytes)||0
     }catch{/* A queue still loading metadata refuses the scan; the next poll retries. */}
   })()
   try{await leftoverScan}finally{leftoverScan=undefined}
 }
 const cleanUp=async()=>{
   if(cleanupBusy||!leftoverCount)return
   const total=formatBytes(leftoverBytes)
   const ok=await confirmDialog({
     title:'Delete '+leftoverCount+' unused '+(leftoverCount===1?'file':'files')+'?',
     description:'These downloads and playback cache files no longer belong to any download in your queue. Deleting them frees '+total+' and cannot be undone.',
     confirmLabel:'Delete '+total,
     destructive:true,
   })
   if(ok!==true)return
   cleanupBusy=true
   try{
     await leftoverScan
     const result=await call('storage/cleanup','POST',{})
     const deleted=Number(result?.deleted)||0
     notify('Deleted '+deleted+' '+(deleted===1?'file':'files')+', freeing '+formatBytes(Number(result?.bytes)||0)+'.')
     await refresh()
     await scanLeftovers()
   }catch(e){fail((e as Error).message)}
   finally{cleanupBusy=false}
 }
 const saveTMDB=async()=>{
   if(!tmdbToken.trim()){fail('Paste a TMDB API key or Read Access Token first');return}
   settingsRead.cancel()
   settingsLoading=false
   settingsBusy=true
   try{
     const result=await call('settings','PUT',{tmdbApiKey:tmdbToken.trim()})
     tmdbConfigured=Boolean(result.tmdbConfigured)
     tmdbToken=''
     notify('TMDB API token verified and saved. Movie artwork will refresh automatically.')
   }catch(e){fail((e as Error).message)}
   finally{settingsBusy=false}
 }
 const clearTMDB=async()=>{
   const ok=await confirmDialog({
     title:'Remove the TMDB API token?',
     description:'Existing artwork will remain, but new movie metadata will not be fetched.',
     confirmLabel:'Remove token',
     destructive:true,
   })
   if(ok!==true)return
   settingsRead.cancel()
   settingsLoading=false
   settingsBusy=true
   try{
     await call('settings','PUT',{tmdbApiKey:''})
     tmdbConfigured=false
     tmdbToken=''
     notify('TMDB API token removed.')
   }catch(e){fail((e as Error).message)}
   finally{settingsBusy=false}
 }
 // The SSE snapshot arrives every 2s as freshly parsed JSON. Replacing the
 // array unconditionally would invalidate every {#each} block and repaint the
 // whole library while a movie is playing, so compare a cheap signature first.
 const setState=(state:{movies:Movie[],version?:string,storage?:Storage})=>{
   // SSE also covers terminal-based updates and all pages, not just Settings.
   if(state.version && versionMonitor.observe(state.version))return
   const nextMovies=state.movies||[]
   const signature=movieSignature(nextMovies)
   if(signature!==lastMovies){
     lastMovies=signature
     movies=nextMovies
   }
   const nextStorage=state.storage||null
   if(JSON.stringify(nextStorage)!==JSON.stringify(storage))storage=nextStorage
   if(state.version)version=state.version
   stateLoaded=true
   if(selected){
     const current=movies.find(m=>m.hash===selected?.hash)||null
     if(current?.converted && !selected.converted && moviePosition(playerVideo)>0){
       resumeTarget={hash:current.hash,position:moviePosition(playerVideo)}
       resumeSeekPending=true
     }
     if(!current){closeMovie();return}
     if(current!==selected)selected=current
   }
 }
 const connect=()=>{
   disconnect()
   const source=new EventSource('/api/events')
   live=source
   source.onopen=()=>{if(live===source){connected=true;liveDelay=1000}}
   source.onmessage=(event)=>{if(live===source)try{setState(JSON.parse(event.data))}catch{}}
   source.addEventListener('session-ended',()=>{if(live===source)returnToPIN()})
   source.onerror=()=>{
     if(live!==source)return
     connected=false
     // A transient disconnect retries automatically. A terminal error gives
     // EventSource no status code, so confirm the session before signing out.
     if(source.readyState===EventSource.CLOSED){
       const retry=()=>{
         if(live!==source||auth!=='ready')return
         clearTimeout(retryLive)
         retryLive=setTimeout(connect,liveDelay)
         liveDelay=Math.min(30000,liveDelay*2)
       }
       void call('auth/status','GET',undefined,AbortSignal.timeout(10000)).then(status=>{
         if(live!==source)return
         if(status.authenticated===false)returnToPIN()
         else retry()
       }).catch(retry)
     }
   }
 }
 // A failed first load must not leave the skeleton shimmering forever.
 const refresh=async(signal?:AbortSignal)=>{try{setState(await call('state','GET',undefined,signal))}catch(e){fail(String(e))}finally{stateLoaded=true}}
 const initializeSession=async()=>{
   await refresh()
   if(auth!=='ready')return
   connect()
   if(page==='settings'||page==='downloader')await loadSettings()
   if(page==='settings')void loadSessions()
   // Direct visits to /downloader never go through navigate().
   if(page==='downloader')void scanLeftovers()
   await loadResume()
 }
 const checkAuth=async()=>{
   try{
     const state=await call('auth/status')
     auth=state.setupRequired?'setup':state.authenticated?'ready':'login'
     if(auth==='ready')await initializeSession()
   }catch{error='Unable to connect to Cloudflix server';auth='login'}
 }
 onMount(()=>{
   const handleBack=(event:PopStateEvent)=>{
     quickAdd=false
     const hash=event.state?.cloudflixMovie
     if(selected&&selected.hash!==hash)dismissMovie()
     const next=window.location.pathname==='/settings'?'settings':window.location.pathname==='/downloader'?'downloader':'home'
     if(page!==next){
       page=next
       if(page==='settings'||page==='downloader')void loadSettings()
       if(page==='settings')void loadSessions()
       if(page==='downloader'&&!cleanupBusy)void scanLeftovers()
     }
     if(hash&&!selected){
       const movie=movies.find(m=>m.hash===hash&&m.status==='completed')
       if(movie)openMovie(movie)
     }
   }
   window.addEventListener('popstate',handleBack)
   window.addEventListener('keydown',handlePlayerKeys)
   checkAuth()
   const updaterPoll=setInterval(()=>{
     if(page==='settings'&&auth==='ready')void loadUpdateInfo(true)
   },4500)
   const fileInspectionPoll=setInterval(()=>{
     if(auth==='ready'&&fileViewer&&inspectedFiles?.fetching&&!fileViewerLoading){
       void loadFileList(fileViewer.hash,false,true)
     }
   },2000)
   const sessionsPoll=setInterval(()=>{
     if(page==='settings'&&auth==='ready')void loadSessions(true)
   },10000)
   const cleanupPoll=setInterval(()=>{
     if(page==='downloader'&&auth==='ready'&&!cleanupBusy&&!document.hidden)void scanLeftovers()
   },10000)
   return ()=>{
    sessionRead.cancel()
    updateRead.cancel()
    settingsRead.cancel()
    disconnect()
    stopWatchingTimer()
    clearInterval(updaterPoll)
    clearInterval(fileInspectionPoll)
    clearInterval(sessionsPoll)
    clearInterval(cleanupPoll)
    window.removeEventListener('popstate',handleBack)
    window.removeEventListener('keydown',handlePlayerKeys)
   }
 })
 const authenticate=async()=>{
   if(submitting||auth!=='login')return
   error=''
   if(!/^[0-9]{6}$/.test(pin)){error='Enter your 6-digit PIN';return}
   submitting=true
   try{
     await call('auth/login','POST',{pin})
     const status=await call('auth/status')
     if(!status.authenticated)throw new Error('Session cookie was not saved. Check your browser cookie settings.')
     pin=''
     auth='ready'
     await initializeSession()
   }catch(e){
     error=(e as Error).message
     pin=''
   }finally{submitting=false}
 }
 const enterDigit=(digit:number)=>{
   if(submitting||pin.length>=6)return
   error=''
   pin+=String(digit)
   if(pin.length===6)void authenticate()
 }
 const signOut=async()=>{
   try{
     await call('auth/logout','POST',{})
     auth='login'
     resetMarkers()
     disconnect()
     closeMovie()
     connected=false
     movies=[]
     pin=''
     // Replace the deep-link history entry, then load the signed-out root.
     window.location.replace('/')
   }catch(e){
     fail((e as Error).message)
   }
 }
 const add=async(choice?:{title:string,magnet:string,signal:AbortSignal})=>{
   if(submitting||(!choice&&!magnet.trim()))return
   submitting=true
   try{
     const pending=choice?.magnet??magnet.trim()
     const fromDialog=quickAdd
     const settings=await call('settings')
     if(fromDialog&&!quickAdd)return
     if(choice?.signal.aborted)return
     tmdbConfigured=Boolean(settings.tmdbConfigured)
     tmdbChecked=true
     if(!tmdbConfigured){
       fail('Set your TMDB API key in Settings before downloading a movie.')
       return
     }
     // Queuing a magnet starts a real download of several GB, so confirm it
     // first. This sits before the POST, not after: once the torrent is added
     // the bytes are already on their way and a dialog would be theatre.
     quickAdd=false
     const free=storage?.known?formatBytes(storage.available):null
     const ok=await confirmDialog({
       title:'Start this download?',
       description:(choice?choice.title+' — ':'')+'Cloudflix will fetch the movie and check its files before downloading any content.'
         +(free?' You have '+free+' free.':''),
       confirmLabel:'Start download',
     })
     if(ok!==true)return
     if(choice?.signal.aborted)return
     await call('magnets','POST',{magnet:pending})
     if(!choice)magnet=''
     notify('Magnet queued. Checking its files for an MP4 or MKV movie before downloading.')
     await refresh()
     return true
   }catch(e){
     const message=(e as Error).message
     fail(message)
     if(message.includes('TMDB API key')){tmdbConfigured=false;tmdbChecked=true}
   }finally{submitting=false}
 }
 const copySearchMagnet=async(title:string,link:string)=>{
  if(await copyToClipboard(link))notify('Magnet link copied')
  else magnetDialog={title,magnet:link}
 }
 const copyTorrentMagnet=async(movie:Movie)=>{
   try{
     const result=await call('torrents/'+encodeURIComponent(movie.hash)+'/magnet')
     if(typeof result?.magnet!=='string'||!result.magnet.startsWith('magnet:?')){
       throw new Error('Magnet link unavailable for this download.')
     }
     if(!await copyToClipboard(result.magnet)){
       // Plain-HTTP VPS pages can be denied clipboard permissions. Fall back to
       // a read-only dialog with a selectable field and a retry button.
       magnetDialog={title:movie.title,magnet:result.magnet}
       return
     }
     notify('Magnet link copied')
   }catch(e){
     fail((e as Error).message)
   }
 }
 const copyMagnetAgain=async()=>{
   if(!magnetDialog)return
   if(await copyToClipboard(magnetDialog.magnet)){
     magnetDialog=null
     notify('Magnet link copied')
   }
 }
 const action=async(m:Movie,verb:'pause'|'resume'|'remove')=>{
   const keep=verb==='remove'&&m.ownershipPending
   if(keep){
     const ok=await confirmDialog({
       title:'Remove '+m.title+' from the queue?',
       description:'File ownership is still being checked. This removes the queue entry only. Its files stay on the server.',
       confirmLabel:'Remove from queue',
       destructive:true,
     })
     if(ok!==true)return
   }else if(verb==='remove'){
     const ok=await confirmDialog({
       title:'Delete '+m.title+'?',
       description:m.status==='rejected'
         ?'Its queue entry and temporary file list will be removed.'
         :'Its queue entry and downloaded files will be deleted from the server. This cannot be undone.',
       confirmLabel:'Delete',
       destructive:true,
     })
     if(ok!==true)return
   }
   try{
     const body=verb==='remove'?(keep?{keepFiles:true}:{deleteFiles:true}):{}
     await call('torrents/'+encodeURIComponent(m.hash)+'/'+verb,'POST',body)
     if(verb==='remove' && selected?.hash===m.hash)closeMovie()
     if(verb==='remove' && fileViewer?.hash===m.hash)closeFileViewer()
     if(verb==='remove')notify(keep?'Removed from queue. Files kept.':m.status==='rejected'?'Removed from queue':'Torrent and downloaded files deleted')
     await refresh()
   }
   catch(e){fail((e as Error).message)}
   finally{if(verb==='remove'&&!cleanupBusy)void scanLeftovers()}
 }
</script>

<svelte:head>
 <title>{auth==='login'?'Sign in':auth==='setup'?'Set up your PIN':selected?.title||(page==='home'?'Library':page==='settings'?'Settings':'Downloader')} · Cloudflix</title>
</svelte:head>

{#snippet orbitMark()}
 <svg class="cloud-mark" viewBox="0 0 512 512" aria-hidden="true">
  <path fill="#3985f5" d="M66 61Q66 21 101 21Q111 21 121 27L176 59V319L66 383Z"/>
  <path fill="#65c1ff" d="M66 382L288 254L398 320L121 481Q111 487 101 487Q66 487 66 447Z"/>
  <path fill="#a9d9ff" d="M175 58L457 221Q476 232 476 254Q476 276 457 287L398 321L175 192Z"/>
 </svg>
{/snippet}

{#snippet wordmark()}
 {@render orbitMark()}
 <strong>Cloudflix</strong>
{/snippet}

<Tooltip.Provider>
<Toaster position="bottom-right" closeButton richColors/>
{#if auth==='loading'}
 <div class="auth-screen auth-loading" role="status">
  <div class="auth-wordmark">{@render wordmark()}</div>
  <Spinner class="size-5 text-muted-foreground"/>
  <span>Connecting to your server…</span>
 </div>
{:else if auth==='setup'}
 <div class="auth-screen">
  <div class="auth-card">
   <div class="auth-wordmark">{@render wordmark()}</div>
   <div class="auth-shield"><Shield size={26}/></div>
   <h1>Set up your PIN</h1>
   <p>Run this command in your server terminal to choose a six-digit PIN. Then return here to sign in.</p>
   <code>wget -qO- https://raw.githubusercontent.com/devseckobz/cloudflix/main/installer/pin.sh | sudo bash</code>
   <Button class="auth-submit" onclick={()=>void checkAuth()}><RefreshCw size={16}/>Check PIN setup</Button>
  </div>
 </div>
{:else if auth==='login'}
 <div class="auth-screen auth-minimal">
  <div class="auth-wordmark auth-corner">{@render wordmark()}</div>
  <form class="auth-card auth-compact" novalidate onsubmit={(e)=>{e.preventDefault();void authenticate()}}>
   {@render orbitMark()}
   <h1>Welcome back</h1>
   <p>Enter your PIN to unlock Cloudflix.</p>
   <InputOTP.Root
    class="pin-otp{error?' pin-otp-invalid':''}"
    maxlength="6"
    numeric
    autofocus={!window.matchMedia('(pointer: coarse)').matches}
    inputmode="numeric"
    autocomplete="off"
    aria-label="Access PIN"
    aria-invalid={Boolean(error)}
    bind:value={pin}
    disabled={submitting}
    onComplete={()=>{if(!submitting)void authenticate()}}
   >
    {#snippet children({ cells })}
     <InputOTP.Group class="pin-otp-group">
      {#each cells as cell, i (i)}
       <InputOTP.Slot {cell} class="pin-otp-slot"/>
      {/each}
     </InputOTP.Group>
    {/snippet}
   </InputOTP.Root>
   {#if error}<Alert.Root variant="destructive" class="auth-error"><AlertCircle size={15}/><Alert.Description>{error}</Alert.Description></Alert.Root>{/if}
   <div class="pin-pad" role="group" aria-label="PIN keypad">
    {#each [1,2,3,4,5,6,7,8,9,0] as digit}
     <button type="button" disabled={submitting} onclick={()=>enterDigit(digit)}>{digit}</button>
    {/each}
    <button type="button" disabled={submitting||!pin} aria-label="Delete last digit" onclick={()=>{pin=pin.slice(0,-1)}}><Delete size={19}/></button>
   </div>
   <Button class="auth-submit" type="submit" disabled={submitting||pin.length!==6}>
    {#if submitting}<Spinner class="size-4"/>Verifying…{:else}<LockKeyhole size={16}/>Unlock{/if}
   </Button>
  </form>
 </div>
{:else}
 <div class="app-shell{selected?' theater-open':''}" data-page={page} inert={!!selected}>
  <main class="main">
   <header class="topbar">
    <button class="brand-button" onclick={()=>navigate('home')} aria-label="Cloudflix homepage">{@render wordmark()}</button>
    <nav aria-label="Main navigation">
     <button aria-current={page==='home'?'page':undefined} onclick={()=>navigate('home')}>Library</button>
     <button aria-current={page==='downloader'?'page':undefined} onclick={()=>navigate('downloader')}>Downloader {#if active>0}<span class="nav-count" aria-label={active+' active downloads'}>{active}</span>{/if}</button>
     <button aria-current={page==='settings'?'page':undefined} onclick={()=>navigate('settings')}>Settings</button>
    </nav>
    <div class="nav-tools">
     {#if page!=='home'||!connected}
      <div class="topbar-status" role="status"><span class:online={connected} class="status-dot" aria-hidden="true"></span><span>{connected?'Connected':'Reconnecting'}</span></div>
     {/if}
     <button class="search-toggle" bind:this={searchToggle} onclick={toggleSearch} aria-label="Search movies" aria-expanded={page==='home'&&searchOpen}><Search size={18}/></button>
     <button class="add-magnet" onclick={addMagnet} aria-label="Add magnet"><Plus size={18}/><span>Add magnet</span></button>
    </div>
    {#if page==='home'&&searchOpen}
     <label class="nav-movie-search">
      <Search size={16} aria-hidden="true"/>
      <input bind:this={searchInput} value={search} oninput={(event)=>searchLibrary(event.currentTarget.value)} onkeydown={event=>{if(event.key==='Escape')void toggleSearch()}} enterkeyhint="search" placeholder="Search your library" aria-label="Search downloaded movies" autocomplete="off"/>
      <button type="button" aria-label="Close search" onclick={toggleSearch}><X size={17} aria-hidden="true"/></button>
     </label>
    {/if}
   </header>
   {#if page==='home'}
    <section class="movie-library" aria-label="Downloaded movies">
     <h1 class="sr-only">Your movie library</h1>
     {#if featured&&!searchOpen&&libraryView.page===1}
      <section class="spotlight" aria-label="Featured movie">
       {#key featured.hash}
        <div class="feature-art" data-scene={coverScene(featured)} aria-hidden="true">
         {#if featured.backdrop||featured.poster}
          <img src={featured.backdrop?backdrop(featured.backdrop):poster(featured.poster)} alt="" fetchpriority="high" onerror={event=>event.currentTarget.setAttribute('hidden','')}/>
         {/if}
        </div>
        <div class="feature-copy">
         <span class="feature-label">Featured movie</span>
         <h2>{featured.title}</h2>
         <div class="feature-meta">
          {#if featured.rating>0}<strong><Star size={15} fill="currentColor"/>{featured.rating.toFixed(1)}</strong>{/if}
          {#if featured.year}<span>{featured.year}</span>{/if}
          {#if featured.genre}<span>{featured.genre}</span>{/if}
          {#if featureMarker?.duration}<span>{formatPosition(featureMarker.duration)}</span>{/if}
         </div>
         {#if overview}<p>{overview}</p>{/if}
         <div class="feature-action">
          <button onclick={watchFeature} data-feature={featured.hash} aria-label={(featureMarker?'Resume ':'Play ')+featured.title}><Play size={17} fill="currentColor"/>{featureMarker?'Resume':'Play movie'}</button>
          <button class="feature-details" aria-haspopup="dialog" onclick={event=>showInfo(featured.hash,event.currentTarget)}><Info size={18}/>Details</button>
         </div>
        </div>
       {/key}
       {#if features.length>1}
        <div class="feature-controls">
         <button aria-label="Previous featured movie" onclick={()=>rotateFeature(-1)}><ChevronLeft size={18}/></button>
         <button aria-label="Next featured movie" onclick={()=>rotateFeature(1)}><ChevronRight size={18}/></button>
        </div>
       {/if}
      </section>
     {/if}
     {#if !stateLoaded}
      <div class="movie-library-grid" aria-hidden="true">
       {#each Array(shelfSize) as _, i (i)}
        <div class="movie-library-skeleton">
         <Skeleton class="movie-library-skeleton-poster"/>
         <Skeleton class="movie-library-skeleton-line"/>
         {#if searchOpen}<Skeleton class="movie-library-skeleton-meta"/>{/if}
        </div>
       {/each}
      </div>
     {:else if libraryView.movies.length}
      <div class="shelf-header">
       <h2>{search.trim()?'In your library':searchOpen||libraryView.page>1?'Movie library':'Recently added'}</h2>
       {#if !searchOpen&&libraryView.page===1}
        <button class="library-view-all" onclick={toggleSearch}>View all <ChevronRight size={15}/></button>
       {/if}
      </div>
      <div class="movie-library-grid">
       {#each libraryView.movies as movie (movie.hash)}
        {@const marker=playbackMarker(movie.hash)}
        <article class="library-tile">
         <button type="button" class="movie-library-card" data-movie-hash={movie.hash} aria-label={(marker?'Resume ':'Play ')+movie.title} onclick={()=>openMovie(movie)}>
          <span class="movie-library-poster" data-scene={coverScene(movie)}>
           {#if movie.poster||movie.backdrop}
            <img src={movie.poster?poster(movie.poster):'https://image.tmdb.org/t/p/w780'+movie.backdrop}
             srcset={movie.poster?'https://image.tmdb.org/t/p/w185'+movie.poster+' 185w, https://image.tmdb.org/t/p/w342'+movie.poster+' 342w, '+poster(movie.poster)+' 500w':undefined}
             sizes="(max-width: 720px) 30vw, (max-width: 980px) 22vw, (max-width: 1800px) 15vw, 260px"
             alt="" loading="lazy" decoding="async" onerror={event=>event.currentTarget.setAttribute('hidden','')}/>
           {/if}
           <span class="cover-type" class:poster-caption={!!movie.poster} aria-hidden="true">{movie.title}</span>
           {#if marker&&marker.duration>0}<span class="cover-progress"><span style:width={Math.min(100,marker.position*100/marker.duration)+'%'}></span></span>{/if}
           <span class="movie-library-play" aria-hidden="true"><Play size={20} fill="currentColor"/></span>
          </span>
         </button>
         <h3><button class="library-card-title" title={movie.title} aria-label={'Details for '+movie.title} aria-haspopup="dialog" onclick={event=>showInfo(movie.hash,event.currentTarget)}><span>{movie.title}</span><Info size={14}/></button></h3>
         {#if searchOpen}
          <div class="movie-library-meta">
           <span class="movie-library-tags"><span class="movie-year-badge">{movie.year||'Unknown year'}</span>{#if movie.genre}<span class="movie-genre-badge">{movie.genre}</span>{/if}</span>
           <span class="movie-library-rating"><Star size={12} fill={movie.rating>0?'currentColor':'none'}/> {movie.rating>0?movie.rating.toFixed(1):'N/A'}</span>
          </div>
         {/if}
        </article>
       {/each}
      </div>
      <div class="library-pagination-footer">
       {#if libraryView.totalPages>1}
       <Pagination.Root
        class="library-bottom-pagination"
        aria-label="Movie pages"
        count={libraryView.total}
        perPage={shelfSize}
        page={libraryView.page}
        onPageChange={changeLibraryPage}
       >
        <Pagination.Content>
         <Pagination.Item>
          <Pagination.PrevButton class="library-page-arrow" aria-label="Previous page">
           {#snippet children()}<ChevronLeft size={15}/>{/snippet}
          </Pagination.PrevButton>
         </Pagination.Item>
         {#each libraryView.pages as number (number)}
          <Pagination.Item class={libraryView.compactPages.includes(number)?'':'wide-only'}>
           <button type="button" class:active={libraryView.page===number} aria-label={'Page '+number} aria-current={libraryView.page===number?'page':undefined} onclick={()=>changeLibraryPage(number)}>{number}</button>
          </Pagination.Item>
         {/each}
         <Pagination.Item>
          <Pagination.NextButton class="library-page-arrow" aria-label="Next page">
           {#snippet children()}<ChevronRight size={15}/>{/snippet}
          </Pagination.NextButton>
         </Pagination.Item>
        </Pagination.Content>
       </Pagination.Root>
       {/if}
       <p class="library-results-count">Showing {libraryView.from}–{libraryView.to} of {libraryView.total}</p>
      </div>
     {:else}
      <Empty.Root class="movie-library-empty">
       <Empty.Header>
        <Empty.Media variant="icon"><Film size={18}/></Empty.Media>
        <Empty.Title>{search.trim()?'No matches in your library':'No movies yet'}</Empty.Title>
        <Empty.Description>{search.trim()?'Try another title or year.':'Your completed movie downloads will appear here as posters.'}</Empty.Description>
       </Empty.Header>
       <Empty.Content>
        {#if search.trim()}
         <Button variant="outline" size="sm" onclick={()=>searchLibrary('')}>Clear search</Button>
        {:else}
         <Button variant="outline" size="sm" onclick={()=>navigate('downloader')}>Open Downloader</Button>
        {/if}
       </Empty.Content>
      </Empty.Root>
     {/if}
    </section>
    <Dialog.Root open={!!movieInfo} onOpenChange={open=>{if(!open)infoHash=''}}>
     {#if movieInfo}
      {@const item=movieInfo}
      {@const marker=playbackMarker(item.hash)}
      {@const summary=item.hash===overviewHash?overview:infoOverview}
      <Dialog.Content class="movie-info" showCloseButton={false} onCloseAutoFocus={restoreInfoFocus} aria-describedby={undefined}>
       <div class="movie-info-banner" aria-hidden="true">
        <div class="feature-art" data-scene={coverScene(item)}>
         {#if item.backdrop||item.poster}
          <img src={item.backdrop?backdrop(item.backdrop):poster(item.poster)} alt="" onerror={event=>event.currentTarget.setAttribute('hidden','')}/>
         {/if}
        </div>
       </div>
       <button class="movie-info-close" aria-label="Close details" onclick={()=>infoHash=''}><X size={20}/></button>
       <div class="movie-info-body">
        <Dialog.Title>{item.title}</Dialog.Title>
        <div class="feature-meta">
         {#if item.rating>0}<strong><Star size={15} fill="currentColor"/>{item.rating.toFixed(1)}</strong>{/if}
         {#if item.year}<span>{item.year}</span>{/if}
         {#if item.genre}<span>{item.genre}</span>{/if}
         {#if item.size>0}<span>{formatBytes(item.size)}</span>{/if}
        </div>
        {#if summary}<Dialog.Description>{summary}</Dialog.Description>{/if}
        {#if marker}
         <div class="movie-info-resume">
          Resume at {formatPosition(marker.position)}{#if marker.duration>0} of {formatPosition(marker.duration)}
           <Progress value={Math.min(100,marker.position*100/marker.duration)} aria-label="Playback progress"/>
          {/if}
         </div>
        {/if}
        <div class="movie-info-actions">
         <Button onclick={()=>openMovie(item)}><Play size={17} fill="currentColor"/>{marker?'Resume':'Play movie'}</Button>
         <Button variant="outline" onclick={()=>{void showFiles(item);infoHash=''}}><Files size={16}/>Files</Button>
        </div>
       </div>
      </Dialog.Content>
     {/if}
    </Dialog.Root>
   {:else if page==='settings'}
    <div class="dashboard-content settings-page">
     <div class="page-title">
      <h1>Settings</h1>
      <Button variant="outline" onclick={signOut}><LogOut size={16}/> Sign out</Button>
     </div>
     <Card.Root class="settings-panel">
      <div class="settings-panel-header">
       <div class="settings-panel-icon"><Film size={21}/></div>
       <div class="settings-panel-intro">
        <h2>Movie metadata</h2>
        <p>Fetch titles, artwork, genres and release years from TMDB.</p>
       </div>
       <Badge variant={tmdbConfigured?'secondary':'outline'} class="integration-status{tmdbConfigured?' configured':''}">{settingsLoading?'Checking…':tmdbConfigured?'● Connected':'○ Not configured'}</Badge>
      </div>
      <form class="settings-form" onsubmit={(event)=>{event.preventDefault();saveTMDB()}}>
       <Label for="tmdb-token">TMDB API key or Read Access Token</Label>
       <Input id="tmdb-token" type="password" bind:value={tmdbToken} autocomplete="off" autocapitalize="off" spellcheck={false} maxlength={2048} placeholder={tmdbConfigured?'Enter a new token to replace the saved one':'Paste your TMDB API key or Read Access Token'} />
       <p class="settings-hint">Cloudflix verifies your token with TMDB and stores it privately on this server. Saved tokens stay hidden.</p>
       <div class="settings-actions">
        <Button type="submit" class="settings-save" disabled={settingsBusy||!tmdbToken.trim()}>{#if settingsBusy}<Spinner class="size-4"/>{:else}<CheckCircle2 size={16}/>{/if} Save &amp; verify token</Button>
        {#if tmdbConfigured}<Button type="button" variant="destructive" class="settings-remove" disabled={settingsBusy} onclick={clearTMDB}><Trash2 size={16}/> Remove token</Button>{/if}
       </div>
       <p class="settings-help">Get your token from <a href="https://www.themoviedb.org/settings/api" target="_blank" rel="noopener noreferrer">TMDB account settings</a>. Both the <strong>32-character API key</strong> and the <strong>API Read Access Token</strong> are supported.</p>
      </form>
     </Card.Root>
     <Card.Root class="settings-panel update-settings-panel" aria-label="Software updates">
      <div class="settings-panel-header">
       <div class="settings-panel-icon"><RefreshCw size={21}/></div>
       <div class="settings-panel-intro">
        <h2>Software updates</h2>
        <p>Install verified releases from GitHub. Your downloads and PIN stay intact.</p>
       </div>
       {#if updateInfo?.updateAvailable}
        <Badge variant="outline" class="integration-status update-available">● Update available</Badge>
       {:else if updateInfo && !updateInfo.checkError}
        <Badge variant="secondary" class="integration-status configured">● Up to date</Badge>
       {/if}
      </div>
      <div class="update-versions">
       <div><span>Installed version</span><strong>{updateInfo?.currentVersion||version}</strong></div>
       <div><span>Latest release</span><strong>{updateChecking?'Checking…':updateInfo?.latestVersion||'—'}</strong></div>
      </div>
      {#if updateInfo?.state==='running'||updateInfo?.state==='queued'}
       <Alert.Root class="update-progress"><Spinner class="size-4"/><Alert.Title>Updating Cloudflix</Alert.Title><Alert.Description>{updateInfo?.message||'Installing the latest release…'} This page will reconnect when the service restarts.</Alert.Description></Alert.Root>
      {:else if updateInfo?.state==='success'&&!updateInfo?.updateAvailable}
       <Alert.Root class="update-status-good"><CheckCircle2 size={15}/><Alert.Description>Your update finished successfully.</Alert.Description></Alert.Root>
      {:else if updateInfo?.state==='error'}
       <Alert.Root variant="destructive" class="update-status-error"><AlertCircle size={15}/><Alert.Description>{updateInfo.message}</Alert.Description></Alert.Root>
      {/if}
      {#if updateInfo?.checkError}
       <p class="settings-hint">{updateInfo.checkError}</p>
      {/if}
      {#if updateError}<Alert.Root variant="destructive" class="update-status-error"><AlertCircle size={15}/><Alert.Description>{updateError}</Alert.Description></Alert.Root>{/if}
      {#if updateInfo&&!updateInfo.updaterReady}
       <Alert.Root class="settings-warning"><AlertCircle size={15}/><Alert.Description>The web updater isn't installed. Run the one-line update command from your VPS terminal once to enable this feature.</Alert.Description></Alert.Root>
      {/if}
      <div class="settings-actions update-buttons">
       <Button type="button" variant="outline" disabled={updateChecking||updateBusy} onclick={()=>loadUpdateInfo()}><RefreshCw size={16}/> {updateChecking?'Checking…':'Check for updates'}</Button>
       {#if updateInfo?.updateAvailable}
        <Button type="button" disabled={updateBusy||!updateInfo.updaterReady||updateInfo.state==='running'||updateInfo.state==='queued'} onclick={startUpdate}>
         {#if updateBusy}<Spinner class="size-4"/>{:else}<ArrowUpCircle size={16}/>{/if}
         Update to {updateInfo.latestVersion}
        </Button>
       {/if}
      </div>
      <p class="settings-hint">Updates run through a restricted, root-owned systemd helper. The web app cannot run arbitrary commands.</p>
     </Card.Root>
     <SearchSettings {call}/>
     <Card.Root class="settings-panel sessions-settings-panel" aria-label="Active sessions">
      <div class="settings-panel-header">
       <div class="settings-panel-icon"><MonitorSmartphone size={21}/></div>
       <div class="settings-panel-intro">
        <h2>Active sessions</h2>
        <p>Every browser signed in with your PIN. Sign out any device you don't recognise.</p>
       </div>
       {#if sessionsLoaded}
        <span class="integration-status">{sessions.length} {sessions.length===1?'device':'devices'}</span>
       {/if}
      </div>
      {#if sessionsError}
       <Alert.Root variant="destructive" class="update-status-error"><AlertCircle size={15}/><Alert.Description>{sessionsError}</Alert.Description></Alert.Root>
      {/if}
      {#if sessionsLoading&&!sessionsLoaded}
       <div class="sessions-empty" role="status"><Spinner class="size-5"/><p>Loading sessions…</p></div>
      {:else if sessions.length}
       <div class="session-list" role="list">
        {#each sessions as session (session.id)}
         {@const client=describeSession(session.userAgent)}
         {@const detail=clientDetail(session.userAgent)}
         <article class="session-item" class:current={session.current} role="listitem">
          <Avatar.Root class="session-avatar" aria-hidden="true">
           <Avatar.Fallback>{client.initial}</Avatar.Fallback>
          </Avatar.Root>
          <div class="session-item-main">
           <div class="session-item-heading">
            <h3 title={client.label}>{client.label}</h3>
            {#if session.current}<Badge variant="secondary" class="session-badge">This device</Badge>{/if}
            <!-- A row that still shows a saved position is "Paused", not "Idle":
                 the old label contradicted the progress line right beneath it. -->
            <span class="status-pill" class:watching={session.status==='watching'} class:paused={session.status!=='watching'&&session.watching}>{session.status==='watching'?'Watching':session.watching?'Paused':'Idle'}</span>
           </div>
           <p class="session-meta">
            <span>{session.ip||'Unknown IP'}</span>
            {#if detail}<span class="session-sep" aria-hidden="true">·</span><span class="session-client" title={session.userAgent||'No user agent recorded'}>{detail}</span>{/if}
            <span class="session-sep" aria-hidden="true">·</span>
            <span>Signed in {formatDate(session.createdAt)}</span>
            <span class="session-sep" aria-hidden="true">·</span>
            <span>Active {formatRelative(session.lastSeen)}</span>
           </p>
           {#if session.watching}
            <p class="session-watching"><MonitorPlay size={13} aria-hidden="true"/><span class="session-watching-title" title={session.watching.title}>{session.watching.title}</span><span class="session-sep" aria-hidden="true">·</span><span>{formatPosition(session.watching.position)}</span></p>
           {/if}
          </div>
          {#if !session.current}
           <Button variant="outline" size="sm" class="session-revoke" disabled={revokingSession===session.id} onclick={()=>revokeSession(session.id)} aria-label={'Sign out '+browserLabel(session.userAgent)+' session'}>
            {#if revokingSession===session.id}<Spinner class="size-4"/>{:else}<LogOut size={15}/>{/if} Sign out
           </Button>
          {/if}
         </article>
        {/each}
       </div>
      {:else}
       <div class="sessions-empty" role="status">
        <Users size={20} aria-hidden="true"/>
        <p>No other sessions are signed in. Signing in from another browser will list it here.</p>
       </div>
      {/if}
      <p class="settings-hint">Revoking a session signs that browser out immediately. Your current session stays signed in.</p>
     </Card.Root>
     <Card.Root class="settings-panel">
      <div class="settings-panel-header">
       <div class="settings-panel-icon"><HardDrive size={21}/></div>
       <div class="settings-panel-intro">
        <h2>Server access</h2>
        <p>Connect using your server’s IP address on HTTP port 80.</p>
       </div>
      </div>
      <div class="settings-info">
       <span>Current server</span><strong>{typeof window!=='undefined'?window.location.host :'VPS_IP'}</strong>
      </div>
      <Alert.Root class="settings-warning"><AlertCircle size={15}/><Alert.Description>Direct HTTP access is unencrypted. On an untrusted network your PIN, session cookies, and any TMDB token submitted here may be intercepted. Restrict port 80 to trusted IP addresses where possible.</Alert.Description></Alert.Root>
     </Card.Root>
    </div>
   {:else}
    <div class="dashboard-content download-page">
     <div class="downloader-heading">
      <div class="page-title"><h1>Downloads</h1></div>
      <Button variant="outline" size="sm" class="cleanup-button" onclick={()=>void cleanUp()} disabled={cleanupBusy||leftoverCount===0}
        title={leftoverCount>0
          ?leftoverCount+' '+(leftoverCount===1?'file':'files')+' no longer belong to any download in your queue.'
          :'No leftover files detected. The Downloader checks periodically.'}
        aria-label={leftoverCount>0
          ?'Clean up '+leftoverCount+' unused '+(leftoverCount===1?'file':'files')+', freeing '+formatBytes(leftoverBytes)
          :'Clean up unused files, nothing to clean up right now'}>
       {#if cleanupBusy}<Spinner class="size-4"/>{:else}<Trash2 size={15}/>{/if}
       Clean up{#if leftoverCount>0} {formatBytes(leftoverBytes)}{/if}
      </Button>
     </div>
     <div class="stat-grid downloader-stats">
      <Card.Root class="stat"><div class="stat-icon"><Clapperboard size={17}/></div><div><span>Downloads</span><strong>{movies.length}</strong></div></Card.Root>
      <Card.Root class="stat"><div class="stat-icon"><Download size={17}/></div><div><span>Downloading</span><strong>{active}</strong></div></Card.Root>
      <Card.Root class="stat"><div class="stat-icon"><CheckCircle2 size={17}/></div><div><span>Completed</span><strong>{completed}</strong></div></Card.Root>
      <Card.Root class="stat"><div class="stat-icon"><HardDriveDownload size={17}/></div><div><span>Downloaded</span><strong>{formatBytes(movies.reduce((a,m)=>a+m.completed,0))}</strong></div></Card.Root>
      <Card.Root class="stat"><div class="stat-icon"><Database size={17}/></div>
       <div><span>Available</span><strong>{storage?.known?formatBytes(storage.available):'—'}</strong></div>
       {#if storage?.known&&storage.total>0}
        <Progress class="storage-usage" value={Math.max(0,Math.min(100,100*(1-storage.free/storage.total)))} aria-label="Disk space used"/>
       {/if}
      </Card.Root>
     </div>
     {#if storage&&!storage.known}
      <Alert.Root class="storage-overview">
       <Shield size={14}/>
       <Alert.Title>Storage check</Alert.Title>
       <Alert.Description class="storage-error">{storage.error||'Checking server storage before downloads can start.'}</Alert.Description>
      </Alert.Root>
     {/if}
     {#if tmdbChecked&&!tmdbConfigured&&!settingsLoading}
      <Alert.Root class="tmdb-required">
       <AlertCircle size={19}/>
       <Alert.Title>TMDB API key required</Alert.Title>
       <Alert.Description>Connect TMDB in Settings to search for movies and start downloads.</Alert.Description>
       <Alert.Action>
        <Button variant="outline" size="sm" class="tmdb-settings-button" onclick={()=>navigate('settings')}><Settings size={15}/> Open Settings</Button>
       </Alert.Action>
      </Alert.Root>
     {/if}
     <section class="downloader-magnet-panel" aria-label="Add a movie download">
      <div class="magnet-form downloader-magnet-form">
       <div class="magnet-panel-heading">
        <div class="download-mode" role="group" aria-label="Add a download">
         <button type="button" aria-pressed={!pasteMagnet} onclick={()=>pasteMagnet=false}><Search size={16}/>Find a movie</button>
         <button type="button" aria-pressed={pasteMagnet} onclick={()=>pasteMagnet=true}><Plus size={16}/>Paste magnet</button>
        </div>
        <Badge variant="outline" class="magnet-media-hint">MP4 · MKV · SRT</Badge>
       </div>
       {#if !pasteMagnet}
        <DownloaderSearch existing={new Set(movies.map(movie=>movie.hash))}
         getProviders={signal=>call('search-providers','GET',undefined,signal)}
         request={(source,query,signal)=>call('search/'+encodeURIComponent(source)+'?q='+encodeURIComponent(query),'GET',undefined,signal)}
         copy={copySearchMagnet} choose={add} settings={()=>navigate('settings')} {formatBytes} busy={submitting}
         configured={!tmdbChecked||tmdbConfigured}/>
       {:else}
       <form onsubmit={(e)=>{e.preventDefault();void add()}}>
        <Label for="magnet" class="sr-only">Magnet link</Label>
        <div class="magnet-entry-row">
         <Textarea id="magnet" bind:value={magnet} placeholder="Paste a magnet link…" rows={1} required spellcheck={false}/>
         <Button class="magnet-add-button" type="submit" disabled={submitting||!magnet.trim()||(tmdbChecked&&!tmdbConfigured)}>
          {#if submitting}<Spinner class="size-4"/>{:else}<Plus size={17}/>{/if}
          Add magnet
         </Button>
        </div>
        <p class="magnet-disclaimer"><Shield size={12}/> Cloudflix checks file size and free space first. Only download content you’re authorized to use.</p>
       </form>
       {/if}
      </div>
     </section>
     <section class="download-queue-section" aria-label="Download queue">
      <div class="download-queue-toolbar">
       <div class="download-queue-heading">
        <h2>Queue <span>{movies.length}</span></h2>
       </div>
       <div class="download-queue-filters" role="group" aria-label="Filter downloads">
        <Toggle class="queue-filter-toggle" pressed={queueFilter==='all'} onPressedChange={(pressed)=>{if(pressed)queueFilter='all'}} aria-label="Show all downloads">All</Toggle>
        <Toggle class="queue-filter-toggle" pressed={queueFilter==='active'} onPressedChange={(pressed)=>{if(pressed)queueFilter='active'}} aria-label="Show in-progress downloads">Active</Toggle>
        <Toggle class="queue-filter-toggle" pressed={queueFilter==='completed'} onPressedChange={(pressed)=>{if(pressed)queueFilter='completed'}} aria-label="Show completed downloads">Completed</Toggle>
       </div>
      </div>
      {#if queueItems.length}
       <div class="download-list queue-list">
        {#each queueItems as m (m.hash)}
         <article class="download-item queue-item" class:download-rejected={m.status==='rejected'} class:download-completed={m.status==='completed'}>
          <div class="download-art queue-art">
           {#if m.poster}<img src={poster(m.poster)} alt="" loading="lazy"/>{:else}<Film size={24}/>{/if}
          </div>
          <div class="download-info queue-info">
           <div class="download-top queue-item-heading">
            <h3 title={m.title}>{m.title}</h3>
            {#if m.status!=='completed'}<span class="status-pill" class:paused={m.status==='paused'} class:rejected={m.status==='rejected'}>{statusLabel(m.status)}</span>{/if}
           </div>
           {#if m.status==='rejected'}
            <p class="torrent-rejection"><AlertCircle size={13}/> {m.error||'Only MP4/MKV movies and SRT subtitles are supported.'}</p>
           {:else}
            <div class="queue-file-info">
             {#if m.year}<span class="movie-library-tags"><span class="movie-year-badge">{m.year}</span>{#if m.genre}<span class="movie-genre-badge">{m.genre}</span>{/if}</span>{/if}
             <span>{formatBytes(m.completed)} / {formatBytes(m.size)}</span>
            </div>
            {#if m.status==='completed'}<span class="queue-ready"><CheckCircle2 size={12}/> Ready to watch</span>{/if}
            {#if m.status==='downloading'||m.status==='paused'}
             <div class="queue-progress">
              <Progress class="queue-progress-bar" value={percent(m)} aria-label={m.title+' download progress'}/>
              <span>{percent(m).toFixed(1)}%</span>
             </div>
            {:else if m.status==='metadata'}
             <p class="queue-processing">Inspecting torrent metadata before downloading…</p>
            {/if}
           {/if}
          </div>
          <div class="download-actions queue-actions">
           {#if m.status==='paused'}
            <Tooltip.Root>
             <Tooltip.Trigger>
              {#snippet child({ props })}
               <button {...props} class="queue-icon-button" aria-label={'Resume '+m.title} onclick={()=>action(m,'resume')}><Play size={16}/></button>
              {/snippet}
             </Tooltip.Trigger>
             <Tooltip.Content>Resume download</Tooltip.Content>
            </Tooltip.Root>
           {:else if m.status==='downloading'}
            <Tooltip.Root>
             <Tooltip.Trigger>
              {#snippet child({ props })}
               <button {...props} class="queue-icon-button" aria-label={'Pause '+m.title} onclick={()=>action(m,'pause')}><Pause size={16}/></button>
              {/snippet}
             </Tooltip.Trigger>
             <Tooltip.Content>Pause download</Tooltip.Content>
            </Tooltip.Root>
           {/if}
           {#if m.status==='completed'}
            <Button variant="outline" size="sm" class="queue-watch-button" data-movie-hash={m.hash} onclick={()=>openMovie(m)}><MonitorPlay size={15}/><span>Watch</span></Button>
           {/if}
           <Button variant="outline" size="sm" class="queue-files-button" onclick={()=>showFiles(m)} aria-label={'View files for '+m.title}><Files size={15}/><span>Files</span></Button>
           <Tooltip.Root>
            <Tooltip.Trigger>
             {#snippet child({ props })}
              <button {...props} class="queue-copy-button queue-icon-button" aria-label={'Copy magnet link for '+m.title} onclick={()=>copyTorrentMagnet(m)}><Copy size={16}/></button>
             {/snippet}
            </Tooltip.Trigger>
            <Tooltip.Content>Copy magnet link</Tooltip.Content>
           </Tooltip.Root>
           <Tooltip.Root>
            <Tooltip.Trigger>
             {#snippet child({ props })}
              <button {...props} class="danger queue-icon-button" title={m.ownershipPending?'Remove from queue and keep files':'Delete '+m.title+' and its files'} aria-label={(m.ownershipPending?'Remove from queue ':'Delete ')+m.title} onclick={()=>action(m,'remove')}><Trash2 size={16}/></button>
             {/snippet}
            </Tooltip.Trigger>
            <Tooltip.Content>{m.ownershipPending?'Remove from queue and keep files':'Delete torrent and files'}</Tooltip.Content>
           </Tooltip.Root>
          </div>
         </article>
        {/each}
       </div>
      {:else}
       <Empty.Root class="queue-empty">
        <Empty.Header>
         <Empty.Media variant="icon"><Download size={18}/></Empty.Media>
         <Empty.Title>{movies.length?'No downloads in this view':'Your queue is empty'}</Empty.Title>
         <Empty.Description>{movies.length?'Try a different filter to see your other downloads.':'Find a movie or paste a magnet link above to start downloading.'}</Empty.Description>
        </Empty.Header>
        {#if movies.length}
         <Empty.Content><Button variant="outline" size="sm" onclick={()=>queueFilter='all'}>Show all downloads</Button></Empty.Content>
        {/if}
       </Empty.Root>
      {/if}
     </section>
    </div>
   {/if}
   <footer class="footer"><span>{@render orbitMark()} © Cloudflix · Made with ❤️ by Kobz</span><span>This product uses the <a href="https://www.themoviedb.org/" target="_blank" rel="noopener noreferrer">TMDB</a> API but is not endorsed or certified by TMDB.</span></footer>
  </main>
 </div>
 <Dialog.Root bind:open={quickAdd}>
  <Dialog.Content class="quick-add" showCloseButton={false}>
   <Dialog.Header>
    <Dialog.Title>Add magnet</Dialog.Title>
    <Dialog.Description>Paste a magnet link to queue a movie.</Dialog.Description>
   </Dialog.Header>
   <form onsubmit={(e)=>{e.preventDefault();void add()}}>
    <Label for="quick-magnet" class="sr-only">Magnet link</Label>
    <Textarea id="quick-magnet" bind:value={magnet} placeholder="magnet:?xt=urn:btih:..." rows={3} required spellcheck={false} disabled={submitting}/>
    {#if tmdbChecked&&!tmdbConfigured}
     <p>Connect TMDB in Settings before adding a movie.</p>
    {/if}
    <Dialog.Footer>
     <Button type="button" variant="outline" disabled={submitting} onclick={()=>{quickAdd=false}}>Cancel</Button>
     {#if tmdbChecked&&!tmdbConfigured}
      <Button type="button" onclick={()=>{quickAdd=false;navigate('settings')}}><Settings size={16}/>Open Settings</Button>
     {:else}
      <Button type="submit" disabled={submitting||!magnet.trim()}>
       {#if submitting}<Spinner class="size-4"/>{:else}<Plus size={17}/>{/if}
       Add download
      </Button>
     {/if}
    </Dialog.Footer>
   </form>
  </Dialog.Content>
 </Dialog.Root>
 {#if fileViewer}
  <Dialog.Root open={Boolean(fileViewer)} onOpenChange={(open)=>{if(!open)closeFileViewer()}}>
   <Dialog.Content class="file-inspector" showCloseButton={false} onInteractOutside={(event)=>event.preventDefault()} aria-label={'Torrent files for '+fileViewer.title} aria-describedby={undefined}>
    <header class="file-inspector-header">
     <div class="file-inspector-heading">
      <Dialog.Title>Files</Dialog.Title>
      <p title={fileViewer.title}>{fileViewer.title}</p>
     </div>
     <Button variant="ghost" size="icon-sm" class="file-inspector-close" aria-label="Close files" onclick={closeFileViewer}><X size={17}/></Button>
    </header>
    {#if fileViewer.status==='rejected'}
     <Alert.Root variant="destructive" class="file-inspector-alert"><AlertCircle size={16}/><Alert.Description>{inspectedFiles?.reason||'Torrent rejected. No file content was downloaded.'}</Alert.Description></Alert.Root>
    {/if}
    {#if fileViewerLoading}
     <div class="file-inspector-empty" role="status">
      <div class="file-inspector-skeleton" aria-hidden="true">
       {#each Array(5) as _, i (i)}<Skeleton class="file-inspector-skeleton-row"/>{/each}
      </div>
      <p>Inspecting torrent file list…</p>
     </div>
    {:else if fileViewerError}
     <div class="file-inspector-empty" role="alert"><AlertCircle size={21}/><p>{fileViewerError}</p><Button variant="outline" size="sm" onclick={retryFileInspection}>Retry</Button></div>
    {:else if inspectedFiles?.fetching}
     <div class="file-inspector-empty" role="status">
      <Spinner class="size-5"/>
      <p>{inspectedFiles.message||'Fetching torrent filenames from peers…'}</p>
      <p class="file-inspector-note">Only torrent metadata is requested. No movie files will be downloaded.</p>
     </div>
    {:else if inspectedFiles?.available}
     <div class="file-inspector-summary">
      <span>{inspectedFiles.total} {inspectedFiles.total===1?'file':'files'} found</span>
      <Badge variant={inspectedFiles.rejected?'destructive':'secondary'} class="file-inspector-summary-badge">{inspectedFiles.rejected?'No files downloaded':'MP4 · MKV · SRT selected'}</Badge>
     </div>
     <ScrollArea.Root class="file-inspector-list" orientation="vertical">
      <div role="list">
       {#each inspectedFiles.files as file,i (i)}
        <div class="file-inspector-item" role="listitem">
         <span class="file-inspector-item-icon"><Files size={15}/></span>
         <span class="file-inspector-filepath" title={file.path}>{file.path}</span>
         <span class="file-inspector-filesize">{formatBytes(file.size)}</span>
         <Badge variant={file.selected?'secondary':'outline'} class="file-inspector-file-status{file.selected?' selected':''}">{file.selected?'Selected':inspectedFiles.rejected?'Not downloaded':'Skipped'}</Badge>
        </div>
       {/each}
      </div>
     </ScrollArea.Root>
     {#if inspectedFiles.truncated}
      <p class="file-inspector-note">Showing the first {inspectedFiles.files.length} files of {inspectedFiles.total}. The file list is limited for performance.</p>
     {/if}
    {:else}
     <div class="file-inspector-empty">
      <Files size={22}/>
      <p>{inspectedFiles?.message||'No file metadata available yet.'}</p>
      {#if fileViewer.status==='rejected'}
       <Button variant="outline" size="sm" onclick={retryFileInspection}>Retry file inspection</Button>
      {/if}
     </div>
    {/if}
   </Dialog.Content>
  </Dialog.Root>
 {/if}
 {#if magnetDialog}
  <Dialog.Root open={Boolean(magnetDialog)} onOpenChange={(open)=>{if(!open)magnetDialog=null}}>
   <Dialog.Content class="magnet-dialog" aria-describedby={undefined}>
    <Dialog.Header>
     <Dialog.Title>Copy magnet link</Dialog.Title>
     <Dialog.Description>Your browser blocked clipboard access. Select the link below and copy it manually.</Dialog.Description>
    </Dialog.Header>
    <Label for="magnet-copy-field">Magnet link for {magnetDialog.title}</Label>
    <Input id="magnet-copy-field" class="magnet-copy-field" readonly value={magnetDialog.magnet} onfocus={(event)=>event.currentTarget.select()} onclick={(event)=>event.currentTarget.select()} spellcheck={false}/>
    <Dialog.Footer>
     <Button variant="outline" onclick={()=>magnetDialog=null}>Close</Button>
     <Button onclick={copyMagnetAgain}><Copy size={15}/> Copy again</Button>
    </Dialog.Footer>
   </Dialog.Content>
  </Dialog.Root>
 {/if}
 {#if selected}
  <div class="modal-backdrop cinema-player-backdrop" class:cinema-player-tv={tvBrowser} role="presentation">
   <div class="cinema-player-modal" bind:this={playerDialog} tabindex="-1" role="dialog" aria-modal="true" aria-label={'Watch '+selected.title}>
    <header class="cinema-player-heading">
     <Button variant="ghost" size="icon" class="cinema-player-close" onclick={closeMovie} aria-label="Close player" title="Close player"><ChevronLeft size={20}/></Button>
     {@render orbitMark()}
     <div class="player-title-group">
      <h2>{selected.title}</h2>
      <p><span class="movie-library-tags"><span class="movie-year-badge">{selected.year||'Movie'}</span>{#if selected.genre}<span class="movie-genre-badge">{selected.genre}</span>{/if}</span> {#if selected.rating>0}<span aria-hidden="true">·</span><Star size={12} fill="currentColor"/> {selected.rating.toFixed(1)} / 10{/if}</p>
     </div>
     {#if selected.status==='completed' && selectedPlayback.video}
      <button class="engine-toggle" aria-label="Playback details" title="Playback details" aria-controls="engine-stats" aria-expanded={detailsOpen} onclick={()=>detailsOpen=!detailsOpen}>
       <span>Cloudflix Engine</span>
       <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" aria-hidden="true"><circle cx="12" cy="12" r="9"/><path d="M12 11v5m0-9v.2"/></svg>
      </button>
      <div class="cinema-player-hint" id="engine-stats" hidden={!detailsOpen}>
       {#if activeCompatibleStream}
        <span>{activeCompatibleStream.copy==='audio'?'Converted audio':activeCompatibleStream.copy==='remux'?'Original video and audio':activeCompatibleStream.adaptive?'Adaptive stream':activeCompatibleStream.quality+'p stream'}</span>
       {:else}
        <span>{formatBytes(selectedPlayback.video.size)}</span>
       {/if}
       {#if playbackTracks.length}
        <span>{playbackTracks.length} {playbackTracks.length===1?'subtitle':'subtitles'} available</span>
       {/if}
       {#if detailsOpen}
        {#each details as stat}<span>{stat}</span>{/each}
       {/if}
      </div>
     {/if}
    </header>
    {#if selected.status==='completed' && selectedPlayback.video}
     <div class="cinema-video-frame">
      {#key playbackVideoURL}
       <!-- svelte-ignore a11y_media_has_caption (Movie subtitles are attached when supplied by the download.) -->
       <video
        bind:this={playerVideo}
        bind:volume={playbackVolume}
        bind:muted={playbackMuted}
        use:mountVideo={activeCompatibleStream?{url:playbackVideoURL,start:activeCompatibleStream.start}:null}
        class="cinema-video"
        tabindex="0"
        controls
        autoplay={activeCompatibleStream?.play??directAutoplay}
        playsinline
        preload="metadata"
        src={activeCompatibleStream?undefined:playbackVideoURL}
        onpointerdown={()=>autoplayTimelineSeek=Boolean(activeCompatibleStream&&playerVideo?.paused)}
        onloadedmetadata={handleMetadata}
        onseeking={handlePlaybackLoading}
        onwaiting={handlePlaybackLoading}
        onseeked={handlePlaybackReady}
        onplaying={handlePlaybackReady}
        onended={handlePlaybackReady}
        onpause={handlePause}
        poster={videoPoster(selected)}
        onerror={handlePlaybackError}
        aria-label={'Playback of '+selected.title}
       >
        {#each playbackTracks as sub,i (sub.path)}
         <track kind="subtitles" src={sub.src} srclang={sub.language} label={sub.label} onload={syncSubtitleTracks}/>
        {/each}
        Your browser does not support HTML5 video.
       </video>
      {/key}
     </div>
     {#if playbackError}<p class="player-error" role="alert"><AlertCircle size={15}/>{playbackError}</p>{/if}
     <div class="cinema-player-toolbar">
      {#if audioInfo?.present===false}<p class="cinema-no-audio">This file has no audio track.</p>{/if}
      <div class="cinema-player-actions">
       {#if videoChoices.length>1}
        <label class="cinema-field">
         <span>Video file</span>
         <select class="cinema-quality cinema-file" aria-label="Video file" value={selectedPlayback.video.path} onchange={event=>changeVideoFile(event.currentTarget.value)}>
          {#each videoChoices as file (file.path)}
           <option value={file.path}>{file.path} · {formatBytes(file.size)}</option>
          {/each}
         </select>
        </label>
       {/if}
       {#if supportsCompatibleStream}
        <label class="cinema-field">
         <span>Quality</span>
         <select class="cinema-quality" aria-label="Video quality" value={qualityMode} onchange={(event)=>changeQuality(event.currentTarget.value)}>
          <option value="auto">Auto quality</option>
          <option value="original">Original</option>
          <option value="720">720p</option>
          <option value="480">480p</option>
          <option value="360">360p</option>
          <option value="240">240p · Data saver</option>
         </select>
        </label>
       {/if}
       {#if playbackTracks.length||audioOptions.length>1}
       {#await import('$lib/components/ui/select/index.js') then Select}
        {#if playbackTracks.length}
        <div class="cinema-field">
         <span>Subtitles</span>
         <Select.Root
          type="single"
          bind:open={captionMenuOpen}
          value={selectedSubtitle>=0?String(selectedSubtitle):'none'}
          onValueChange={(value:string)=>{if(value!==undefined&&value!==null)selectCaptionTrack(value)}}
         >
          <Select.Trigger class="cinema-caption-select" size="sm" aria-label="Subtitles">
           <span class="cinema-caption-face">
            <Subtitles size={14}/>
            <Select.Value>{selectedSubtitle>=0?(playbackTracks[selectedSubtitle]?.label||'Subtitles'):'None'}</Select.Value>
           </span>
          </Select.Trigger>
          <Select.Content class={'cinema-caption-menu'+(tvBrowser?' cinema-track-menu-tv':'')}>
           <Select.Item value="none">None</Select.Item>
           {#each playbackTracks as sub,i (sub.path)}
            <Select.Item value={String(i)}>{sub.label}</Select.Item>
           {/each}
          </Select.Content>
         </Select.Root>
        </div>
        {/if}
        {#if audioOptions.length>1&&(supportsCompatibleStream||canSelectNativeAudio)}
        <div class="cinema-field">
         <span>Audio</span>
         <Select.Root type="single" bind:open={audioMenuOpen} value={String(selectedAudioIndex??preferredAudio?.index)} onValueChange={selectAudioTrack}>
          <Select.Trigger class="cinema-audio-select" size="sm" aria-label="Audio track">
           <span class="cinema-caption-face">
            <Volume2 size={14}/>
            <Select.Value>{audioOptions.find(track=>track.index===selectedAudioIndex)?.label||'Audio'}</Select.Value>
           </span>
          </Select.Trigger>
          <Select.Content class={'cinema-caption-menu'+(tvBrowser?' cinema-track-menu-tv':'')}>
           {#each audioOptions as track (track.index)}
            <Select.Item value={String(track.index)}>{track.label}</Select.Item>
           {/each}
          </Select.Content>
         </Select.Root>
        </div>
        {/if}
       {/await}
       {/if}
       {#if supportsCompatibleStream&&playbackError}
        <Button variant="outline" size="sm" class="cinema-stream-button" onclick={()=>startCompatibleStream()}>{activeCompatibleStream?'Retry stream':'Play compatible stream'}</Button>
       {/if}
       <Tooltip.Root>
        <Tooltip.Trigger>
         {#snippet child({ props })}
          <Button {...props} variant="outline" size="sm" class="cinema-download-button" onclick={downloadOriginal} aria-label={'Download '+selectedPlayback.video.path.split('/').pop()}><DownloadCloud size={15}/> <span>Download</span></Button>
         {/snippet}
        </Tooltip.Trigger>
        <Tooltip.Content>Save the original file to this device</Tooltip.Content>
       </Tooltip.Root>
       <Tooltip.Root>
        <Tooltip.Trigger>
         {#snippet child({ props })}
          <Button {...props} variant="outline" size="sm" class="cinema-fullscreen-button" onclick={enterFullscreen} aria-label="Enter fullscreen"><Maximize2 size={15}/> <span>Fullscreen</span></Button>
         {/snippet}
        </Tooltip.Trigger>
        <Tooltip.Content>Enter fullscreen</Tooltip.Content>
       </Tooltip.Root>
      </div>
     </div>
    {:else}
     <div class="cinema-player-unavailable">
      <MonitorPlay size={34} strokeWidth={1.2}/>
      <h3>{selected.status==='rejected'?'Torrent was rejected':'Movie not ready yet'}</h3>
      <p>{selected.error||'Playback is available when the movie download finishes.'}</p>
     </div>
    {/if}
   </div>
  </div>
 {/if}
{/if}
</Tooltip.Provider>
