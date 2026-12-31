import { mount } from 'svelte'
import App from './App.svelte'
import '@fontsource-variable/dm-sans'
import './theme.css'
import './app.css'

mount(App, { target: document.getElementById('app')! })
