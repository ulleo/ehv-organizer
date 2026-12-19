import { createApp } from 'vue'
import App from './App.vue'
import { enableActionLogging } from './bridge'
import './style.css'

enableActionLogging()
createApp(App).mount('#app')
