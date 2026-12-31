import { readFileSync } from 'node:fs'
import { test } from 'node:test'
import assert from 'node:assert/strict'

const component = readFileSync(new URL('../src/App.svelte', import.meta.url), 'utf8').replace(/\r\n/g, '\n')
const start = component.indexOf("{:else if auth==='login'}")
const end = component.indexOf('{:else}\n <div class="app-shell', start)
assert.ok(start !== -1 && end > start, 'Login block should be present')
const login = component.slice(start, end)

test('PIN login uses app validation rather than native browser popup', () => {
  assert.match(login, /<form[^>]*\bnovalidate\b/)
  assert.doesNotMatch(login, /\bpattern=/)
  assert.doesNotMatch(login, /\bminlength=/)
  assert.doesNotMatch(login, /\brequired\b/)
  assert.match(login, /inputmode="numeric"/)
  assert.match(login, /maxlength="6"/)
})

test('Orbit sign-in has a labelled keypad with a single native PIN field', () => {
  assert.match(login, /<h1>Welcome back<\/h1>/)
  assert.match(login, /Enter your PIN to unlock Cloudflix/)
  assert.equal(login.match(/<InputOTP.Root/g).length,1)
  assert.match(login, /aria-label="PIN keypad"/)
  assert.match(login, /aria-label="Delete last digit"/)
  assert.match(login, /onclick=\{\(\)=>enterDigit\(digit\)\}/)
  assert.match(login, /type="submit" disabled=\{submitting\|\|pin.length!==6\}/)
  assert.match(login, /aria-label="Access PIN"/)
  assert.match(login, /Unlock/)
  const slot=readFileSync(new URL('../src/lib/components/ui/input-otp/input-otp-slot.svelte',import.meta.url),'utf8')
  assert.doesNotMatch(slot,/\{cell\.char\}/)
  assert.match(slot,/aria-hidden="true">•/)
})

test('successful logout clears the session then navigates to the root URL', () => {
  const start = component.indexOf('const signOut=async()=>')
  const end = component.indexOf('const add=async(', start)
  assert.ok(start > 0 && end > start, 'logout handler must exist')
  const signOut = component.slice(start, end)
  assert.match(signOut, /await call\('auth\/logout','POST',\{\}\)/)
  assert.match(signOut, /window\.location\.replace\('\/'\)/)
  assert.doesNotMatch(signOut, /window\.history\.pushState/)
  assert.ok(signOut.indexOf("await call('auth/logout','POST',{})") < signOut.indexOf("window.location.replace('/')"), 'redirect only after server confirms logout')
  assert.match(signOut, /catch\(e\)/)
})
