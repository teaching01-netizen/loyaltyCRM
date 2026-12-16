import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { Providers } from './app/providers'
import './styles/theme.css'
import './styles/staff.css'

const container = document.getElementById('root')
if (!container) {
  throw new Error('index.html is missing the root element')
}

createRoot(container).render(
  <StrictMode>
    <Providers />
  </StrictMode>,
)
