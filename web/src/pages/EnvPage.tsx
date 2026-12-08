import { useCallback, useEffect, useState } from 'react'
import { errorMessage } from '../api/client'
import { getEnv, getMe, putEnv, restart } from '../api/lb'
import type { EnvFile, EnvSection } from '../api/types'
import { ConfirmModal } from '../components/ConfirmModal'
import './pages.css'
import './EnvPage.css'

const RESTART_WAIT_MS = 60_000

type Phase = 'idle' | 'saving' | 'restarting'

const valueOf = (env: EnvFile | null, sec: string, key: string) =>
  env?.sections.find((s) => s.name === sec)?.keys.find((k) => k.key === key)?.value ?? ''

const sleep = (ms: number) => new Promise((r) => window.setTimeout(r, ms))

export function EnvPage({ onRestarted }: { onRestarted: () => void }) {
  const [env, setEnv] = useState<EnvFile | null>(null)
  const [draft, setDraft] = useState<EnvSection[]>([])
  const [loadError, setLoadError] = useState<string | null>(null)
  const [message, setMessage] = useState<{ tone: 'ok' | 'danger'; text: string } | null>(null)
  const [phase, setPhase] = useState<Phase>('idle')
  const [confirmRestart, setConfirmRestart] = useState(false)

  const load = useCallback(() => {
    return getEnv()
      .then((e) => {
        setEnv(e)
        setDraft(structuredClone(e.sections))
        setLoadError(null)
      })
      .catch((e: unknown) => setLoadError(errorMessage(e)))
  }, [])

  useEffect(() => {
    load()
  }, [load])

  if (loadError && !env) return <p className="state state-error">env.ini 를 불러오지 못했습니다: {loadError}</p>
  if (!env) return <p className="state">불러오는 중입니다…</p>

  const dirty = JSON.stringify(draft) !== JSON.stringify(env.sections)
  const busy = phase !== 'idle'
  const restAddr = `${valueOf(env, 'REST', 'IP') || '0.0.0.0'}:${valueOf(env, 'REST', 'PORT')}`

  const setValue = (si: number, ki: number, value: string) => {
    setMessage(null)
    setDraft((prev) => {
      const next = structuredClone(prev)
      next[si].keys[ki].value = value
      return next
    })
  }

  const save = async () => {
    setPhase('saving')
    try {
      const saved = await putEnv(draft.map((s) => ({ ...s, keys: s.keys.map(({ key, value }) => ({ key, value, comment: '' })) })))
      setEnv(saved)
      setDraft(structuredClone(saved.sections))
      setMessage({ tone: 'ok', text: '저장되었습니다. 재시작하면 적용됩니다.' })
    } catch (e) {
      setMessage({ tone: 'danger', text: `저장하지 못했습니다: ${errorMessage(e)}` })
    } finally {
      setPhase('idle')
    }
  }

  // 재시작 요청 후 서버가 다시 응답할 때까지 기다린다
  const doRestart = async () => {
    setConfirmRestart(false)
    setPhase('restarting')
    setMessage(null)
    try {
      await restart()
    } catch (e) {
      setMessage({ tone: 'danger', text: `재시작을 요청하지 못했습니다: ${errorMessage(e)}` })
      setPhase('idle')
      return
    }
    const deadline = Date.now() + RESTART_WAIT_MS
    await sleep(1000)
    while (Date.now() < deadline) {
      try {
        await getMe()
        await load()
        onRestarted()
        setMessage({ tone: 'ok', text: '재시작되었습니다.' })
        setPhase('idle')
        return
      } catch {
        await sleep(1000)
      }
    }
    setMessage({ tone: 'danger', text: `재시작 후 응답이 없습니다. 관리 주소(${restAddr})로 접속하거나 서버 로그를 확인해 주세요.` })
    setPhase('idle')
  }

  return (
    <div className="page">
      <div className="page-head">
        <div>
          <h1>환경 설정</h1>
          <p className="small muted">env.ini · 저장한 값은 재시작해야 적용됩니다.</p>
        </div>
        <div className="page-actions">
          {message && (
            <span className={`small ${message.tone}`} role="status">
              {message.text}
            </span>
          )}
          {phase === 'restarting' && <span className="small muted">재시작하는 중입니다…</span>}
          <button type="button" className="btn" disabled={!dirty || busy} onClick={() => setDraft(structuredClone(env.sections))}>
            되돌리기
          </button>
          <button type="button" className="btn" disabled={dirty || busy} onClick={() => setConfirmRestart(true)} title={dirty ? '저장한 뒤 재시작할 수 있습니다' : undefined}>
            재시작
          </button>
          <button type="button" className="btn btn-primary" disabled={!dirty || busy} onClick={save}>
            {phase === 'saving' ? '저장 중…' : '저장'}
          </button>
        </div>
      </div>

      {env.restartRequired && phase !== 'restarting' && (
        <div className="notice">저장된 env.ini 가 실행 중인 설정과 다릅니다. 재시작하면 적용됩니다.</div>
      )}

      {draft.map((sec, si) => (
        <section key={sec.name} className="section">
          <h2 className="mono env-sec">[{sec.name}]</h2>
          {sec.keys.length === 0 && <p className="small muted">키가 없습니다.</p>}
          <div className="env-grid">
            {sec.keys.map((k, ki) => {
              const id = `env-${sec.name}-${k.key}`
              const changed = k.value !== env.sections[si]?.keys[ki]?.value
              return (
                <div key={k.key} className="env-row">
                  <label htmlFor={id} className="mono env-key">
                    {k.key}
                    {changed && <span className="warn"> •</span>}
                  </label>
                  <div>
                    <input
                      id={id}
                      className="input input-mono"
                      value={k.value}
                      disabled={busy}
                      onChange={(e) => setValue(si, ki, e.target.value)}
                    />
                  </div>
                  <span className="small muted env-comment">{k.comment}</span>
                </div>
              )
            })}
          </div>
        </section>
      ))}

      {confirmRestart && (
        <ConfirmModal title="재시작하시겠습니까?" confirmLabel="재시작" onConfirm={doRestart} onCancel={() => setConfirmRestart(false)}>
          <p>env.ini 를 다시 읽어 서비스를 다시 시작합니다. 그동안 이 노드의 트래픽 처리가 잠시 멈춥니다.</p>
          <p className="muted">HA 를 사용 중이면 재시작하는 동안 상대 노드가 Active 를 이어받습니다.</p>
          <p className="muted">
            관리 주소: <span className="mono">{restAddr}</span> · REST IP/PORT 를 바꿨다면 재시작 후 새 주소로 접속해 주세요.
          </p>
        </ConfirmModal>
      )}
    </div>
  )
}
