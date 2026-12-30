import { readFileSync } from 'node:fs'
import { test } from 'node:test'
import assert from 'node:assert/strict'

const component=readFileSync(new URL('../src/App.svelte',import.meta.url),'utf8')
const homeStart=component.indexOf("{#if page==='home'}")
const homeEnd=component.indexOf("{:else if page==='settings'}",homeStart)
const downloadStart=component.indexOf('<div class="dashboard-content download-page">')
assert.ok(homeStart>=0 && homeEnd>homeStart && downloadStart>homeEnd)
const home=component.slice(homeStart,homeEnd)
const topbar=component.slice(component.indexOf('<header class="topbar">'),component.indexOf('</header>',component.indexOf('<header class="topbar">'))+9)
const download=component.slice(downloadStart,component.indexOf('   {/if}\n   <footer',downloadStart))

test('Home shows completed movie cards with title, year and TMDB ratings',()=>{
 assert.match(component,/selectLibraryPage\(movies,search,libraryPage,10,'recent'\)/)
 assert.match(home,/libraryView\.movies/)
 assert.match(home,/movie\.rating\.toFixed\(1\)/)
 assert.match(home,/movie\.year/)
 assert.match(topbar,/Search downloaded movies/)
 assert.doesNotMatch(home,/class="stat-grid"/)
 assert.match(home,/onclick=\{watchFeature\}/)
 assert.match(home,/featureMarker\?'Resume':'Watch now'/)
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

test('Home puts boxed pagination above the results count below the grid',()=>{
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
})
