import Alpine from 'alpinejs'
import Sortable from 'sortablejs'
import './style.css'

// Make Sortable available globally for backward compatibility
window.Sortable = Sortable

// Import the app function
import { app } from './app.js'

// Register the app function globally for Alpine.js
window.app = app

// Start Alpine
Alpine.start()
