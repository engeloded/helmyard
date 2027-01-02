// First, so that the browser's offer to install is never missed.
import '@/pwa/installPrompt'
import React from 'react'
import ReactDOM from 'react-dom/client'
import App from './App'
import { ThemeProvider } from '@/components/ui/theme-provider'
import { onAlertOpened, registerServiceWorker } from '@/pwa/registerSW'
import { clearFrontSignIn } from '@/lib/frontSignIn'
import { recallPalette, watchSeasons } from '@/lib/palette'
import { panWhenZoomed } from '@/lib/zoomPan'
import { recallChatTextSize } from '@/components/chat/textSizeChoice'
import { IN_PANE } from '@/lib/workspace/pane'
import { router } from './router'
import './index.css'

// For public/start-again.js.
document.documentElement.dataset.started = ''

clearFrontSignIn()
recallPalette()
watchSeasons()
recallChatTextSize()
panWhenZoomed()

// Dark first; the choice is kept under the app's own key.
ReactDOM.createRoot(document.getElementById('root')!).render(
  <React.StrictMode>
    <ThemeProvider defaultTheme="dark" storageKey="sessionbay-theme">
      <App />
    </ThemeProvider>
  </React.StrictMode>,
)

// The service worker makes the app installable, keeps its files for offline use and shows push
// messages. It never keeps an answer of the API.
// A pane leaves all of that to its window.
if (IN_PANE) document.documentElement.dataset.pane = ''
else {
  registerServiceWorker()
  onAlertOpened((url) => router.history.push(url))
}
