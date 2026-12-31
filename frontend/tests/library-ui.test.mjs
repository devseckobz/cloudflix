import { readFileSync } from 'node:fs'
import { test } from 'node:test'
import assert from 'node:assert/strict'

const component=readFileSync(new URL('../src/App.svelte',import.meta.url),'utf8')
const styles=readFileSync(new URL('../src/app.css',import.meta.url),'utf8')
const homeStart=component.indexOf("{#if page==='home'}")
const homeEnd=component.indexOf("{:else if page==='settings'}",homeStart)
const downloadStart=component.indexOf('<div class="dashboard-content download-page">')
assert.ok(homeStart>=0 && homeEnd>homeStart && downloadStart>homeEnd)
const home=component.slice(homeStart,homeEnd)
const topbar=component.slice(component.indexOf('<header class="topbar">'),component.indexOf('</header>',component.indexOf('<header class="topbar">'))+9)
const download=component.slice(downloadStart,component.indexOf('   {/if}\n   <footer',downloadStart))

test('Home shows completed movie cards with title, year and TMDB ratings',()=>{
 assert.match(component,/const shelfSize=12/)
 assert.match(component,/selectLibraryPage\(movies,search,libraryPage,shelfSize,'recent'\)/)
 assert.match(home,/Array\(shelfSize\)/)
 assert.match(home,/perPage=\{shelfSize\}/)
 assert.match(home,/libraryView\.movies/)
 assert.match(home,/movie\.rating\.toFixed\(1\)/)
 assert.match(home,/movie\.year/)
 assert.match(topbar,/Search downloaded movies/)
 assert.doesNotMatch(home,/class="stat-grid"/)
 assert.match(home,/onclick=\{watchFeature\}/)
 assert.match(home,/featureMarker\?'Resume':'Play movie'/)
 assert.doesNotMatch(home,/YOUR PERSONAL MOVIE HUB/)
 assert.doesNotMatch(home,/PRIVATE SCREENING ROOM/)
 assert.doesNotMatch(home,/The collection/)
 assert.doesNotMatch(home,/shelf-divider/)
 assert.doesNotMatch(home,/class="movie-library-toolbar"/)
 assert.doesNotMatch(home,/movie-library-heading/)
 assert.doesNotMatch(home,/movie-library-search/)
 assert.doesNotMatch(home,/<h1>Movies<\/h1>/)
 assert.match(home,/class="movie-library-grid"/)
 assert.match(home,/class="movie-library-play"/)
 assert.match(home,/openMovie\(movie\)/)
})

test('Orbit uses responsive posters and keeps resume progress visible on each card',()=>{
 assert.match(home,/src=\{movie\.poster\?poster\(movie\.poster\)/)
 assert.match(home,/srcset=\{movie\.poster\?[^}]+185w[^}]+342w[^}]+500w/)
 assert.match(home,/loading="lazy" decoding="async"/)
 assert.match(home,/class="cover-progress"[\s\S]*?marker\.position\*100\/marker\.duration/)
 for(const count of [6,4,3]){
  assert.match(styles,new RegExp('\\.movie-library-grid\\s*\\{[^}]*grid-template-columns: repeat\\('+count+','))
 }
})

test('Featured and grid details share a dialog with playback, file access and focus restoration',()=>{
 assert.match(home,/aria-haspopup="dialog" onclick=\{event=>showInfo\(featured\.hash,event\.currentTarget\)/)
 assert.match(home,/aria-haspopup="dialog" onclick=\{event=>showInfo\(movie\.hash,event\.currentTarget\)/)
 assert.match(home,/<Dialog\.Title>\{item.title\}<\/Dialog\.Title>/)
 assert.match(home,/<Dialog\.Description>\{summary\}<\/Dialog\.Description>/)
 assert.match(home,/Resume at \{formatPosition\(marker\.position\)\}/)
 assert.match(home,/onCloseAutoFocus=\{restoreInfoFocus\}/)
 assert.match(home,/openMovie\(item\)/)
 // Clearing infoHash invalidates the reactive item, so pass it to Files first.
 assert.match(home,/showFiles\(item\);infoHash=''/)
 assert.match(component,/infoOpener\.focus\(/)
})

test('Home puts pagination above the results count below the grid',()=>{
 assert.doesNotMatch(topbar,/top-library-pagination/)
 assert.match(home,/class="library-pagination-footer"/)
 assert.match(home,/class="library-bottom-pagination"/)
 assert.match(home,/libraryView\.pages/)
 assert.match(home,/onPageChange=\{changeLibraryPage\}/)
 assert.doesNotMatch(home,/<Pagination\.(Prev|Next)Button[^>]*onclick=/)
 assert.match(home,/changeLibraryPage\(number\)/)
 assert.match(home,/Showing \{libraryView\.from\}–\{libraryView\.to\} of \{libraryView\.total\}/)
 assert.ok(home.indexOf('class="library-bottom-pagination"') > home.indexOf('class="movie-library-grid"'))
 assert.ok(home.indexOf('class="library-results-count"') > home.indexOf('class="library-bottom-pagination"'))
})

test('stats stay on Downloader and the header has no duplicate library section',()=>{
 assert.match(download,/class="stat-grid downloader-stats"/)
 assert.doesNotMatch(component,/YOUR LIBRARY/)
 assert.doesNotMatch(component,/All movies <span/)
 assert.match(component,/active>0/)
})

test('Downloader warns when TMDB is missing and links to settings',()=>{
 assert.match(download,/TMDB API key required/)
 assert.match(download,/navigate\('settings'\)/)
 assert.match(component,/tmdbChecked&&!tmdbConfigured/)
 assert.match(component,/call\('settings'\)/)
})

test('movie search appears once in top navigation, not above the movie grid',()=>{
 assert.match(topbar,/class="nav-movie-search"/)
 assert.match(topbar,/value=\{search\}/)
 assert.match(topbar,/searchLibrary\(event\.currentTarget\.value\)/)
 assert.match(component,/const searchLibrary=[^}]+libraryPage=1\s+window\.scrollTo\(0,0\)/)
 assert.doesNotMatch(topbar,/class="top-right"/)
 assert.doesNotMatch(topbar,/class="avatar"/)
 assert.doesNotMatch(topbar,/class="version"/)
 assert.equal((component.match(/aria-label="Search downloaded movies"/g)||[]).length,1)
 assert.doesNotMatch(home+topbar,/DownloaderSearch|Online results|call\('search\//)
 assert.match(home,/No matches in your library/)
 assert.match(download,/<DownloaderSearch /)
})
