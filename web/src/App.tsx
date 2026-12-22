import { useCallback, useEffect, useState } from 'react'
import { setUnauthorizedHandler } from './api/client'
import { getMe, logout } from './api/lb'
import { HelpModal } from './components/HelpModal'
import { useLiveData } from './hooks/useLiveData'
import { EnvPage } from './pages/EnvPage'
import { LbConfigPage } from './pages/LbConfigPage'
import { LoginPage } from './pages/LoginPage'
import { TrafficPage } from './pages/TrafficPage'
import './App.css'

// 해시 라우팅: 서버(SpaHandlerRoot)는 없는 경로를 index.html 로 돌려주지 않는다
const PAGES = [
  { hash: '#/traffic', label: '트래픽' },
  { hash: '#/lb', label: 'LB 설정' },
  { hash: '#/env', label: '환경 설정' },
] as const
type PageHash = (typeof PAGES)[number]['hash']

const currentPage = (): PageHash => PAGES.find((p) => p.hash === window.location.hash)?.hash ?? '#/traffic'

type Auth = 'checking' | 'out' | 'in'

export function App() {
  const [auth, setAuth] = useState<Auth>('checking')
  const [page, setPage] = useState<PageHash>(currentPage)
  const [helpOpen, setHelpOpen] = useState(false)
  const closeHelp = useCallback(() => setHelpOpen(false), [])

  useEffect(() => {
    setUnauthorizedHandler(() => setAuth('out'))
    getMe()
      .then(() => setAuth('in'))
      .catch(() => setAuth('out'))
    const onHash = () => {
      setPage(currentPage())
      window.scrollTo(0, 0)
    }
    window.addEventListener('hashchange', onHash)
    return () => window.removeEventListener('hashchange', onHash)
  }, [])

  const live = useLiveData(auth === 'in')
  const { refreshStatus } = live

  const doLogout = useCallback(() => {
    logout()
      .catch(() => {})
      .finally(() => setAuth('out'))
  }, [])

  if (auth === 'checking') return <p className="state">불러오는 중입니다…</p>
  if (auth === 'out') return <LoginPage onLogin={() => setAuth('in')} />

  const ha = live.status?.ha
  return (
    <div className="app">
      <header className="app-header">
        <div className="app-brand">
          <strong>로드 밸런서</strong>
          {ha && (
            <span className="small muted">
              <span className={`dot ${live.status?.lb.active ? 'dot-ok' : ''}`} /> {ha.nodeId} · {ha.enabled ? ha.role : '단일 노드'}
            </span>
          )}
        </div>
        <nav className="app-nav" aria-label="메뉴">
          {PAGES.map((p) => (
            <a key={p.hash} href={p.hash} className={page === p.hash ? 'is-current' : undefined} aria-current={page === p.hash ? 'page' : undefined}>
              {p.label}
            </a>
          ))}
        </nav>
        <div className="app-actions">
          <button type="button" className="btn btn-sm btn-ghost" onClick={() => setHelpOpen(true)}>
            도움말
          </button>
          <button type="button" className="btn btn-sm btn-ghost" onClick={doLogout}>
            로그아웃
          </button>
        </div>
      </header>
      {helpOpen && <HelpModal onClose={closeHelp} />}
      <main>
        {page === '#/traffic' && <TrafficPage live={live} />}
        {page === '#/lb' && <LbConfigPage status={live.status} onChanged={refreshStatus} />}
        {page === '#/env' && <EnvPage status={live.status} onRestarted={refreshStatus} />}
      </main>
    </div>
  )
}
