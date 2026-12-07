import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { createBrowserRouter } from 'react-router'
import './styles/global.css'
import { i18nReady } from './i18n'
import { getAccessStatus } from './services/auth'
import { AccessGate } from './components/AccessGate'
import { AppRoutes } from './router'
import App from './App.tsx'

// Start the session check while translations load. The gate handles connection errors.
const startupAccess = new AbortController()
const initialAccess = getAccessStatus(startupAccess.signal).catch(() => null)

// A data router provides blockers for browser Back/Forward as well as links.
const router = createBrowserRouter([{
  path: '*',
  element: <AccessGate initialAccess={initialAccess}><AppRoutes /></AccessGate>,
}])

void i18nReady.then(() => {
  createRoot(document.getElementById('root')!).render(
    <StrictMode>
      <App router={router} />
    </StrictMode>,
  )
}).catch(() => {
  startupAccess.abort()
  const root = document.getElementById('root')!
  const message = document.createElement('p')
  message.setAttribute('role', 'alert')
  message.textContent = '语言资源加载失败 / Could not load translations.'
  const retry = document.createElement('button')
  retry.type = 'button'
  retry.textContent = '重新加载 / Reload'
  retry.onclick = () => window.location.reload()
  root.replaceChildren(message, retry)
})
