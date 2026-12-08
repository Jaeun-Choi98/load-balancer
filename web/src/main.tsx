import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
// 공통 스타일을 먼저 불러와서 컴포넌트 CSS 가 덮어쓸 수 있게 한다
import './styles/tokens.css'
import './styles/global.css'
import { App } from './App'

createRoot(document.getElementById('root') as HTMLElement).render(
  <StrictMode>
    <App />
  </StrictMode>,
)
