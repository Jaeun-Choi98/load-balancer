import { useEffect, useState, type ReactNode } from 'react'
import { errorMessage } from '../api/client'
import { getConfig, pushConfig, putConfig } from '../api/lb'
import type { CheckType, LBSpec, ListenerMode, ListenerSpec, PoolSpec, Status } from '../api/types'
import { ConfirmModal } from '../components/ConfirmModal'
import './pages.css'
import './LbConfigPage.css'

const newPool = (n: number): PoolSpec => ({
  name: `pool${n}`,
  healthCheck: { type: 'tcp', path: '', intervalMs: 2000, timeoutMs: 1000, fall: 3, rise: 2 },
  backends: [{ address: '' }],
})

const newListener = (n: number, pool: string): ListenerSpec => ({
  name: `listener${n}`,
  mode: 'l7',
  address: '',
  pool: '',
  routes: [{ host: '', pathPrefix: '/', pool }],
})

// 저장 전에 빈 필수값만 확인한다. 나머지 검사(중복, 주소 형식 등)는 서버가 한다.
function checkRequired(spec: LBSpec): string | null {
  for (const [i, p] of spec.pools.entries()) {
    if (!p.name.trim()) return `풀 ${i + 1}의 이름을 입력해 주세요.`
    if (p.backends.length === 0) return `풀 "${p.name}"에 백엔드를 하나 이상 추가해 주세요.`
    if (p.backends.some((b) => !b.address.trim())) return `풀 "${p.name}"의 백엔드 주소를 입력해 주세요.`
  }
  for (const [i, l] of spec.listeners.entries()) {
    if (!l.name.trim()) return `리스너 ${i + 1}의 이름을 입력해 주세요.`
    if (!l.address.trim()) return `리스너 "${l.name}"의 주소를 입력해 주세요.`
    if (l.mode === 'l4' && !l.pool) return `리스너 "${l.name}"의 풀을 선택해 주세요.`
    if (l.mode === 'l7' && (l.routes ?? []).length === 0) return `리스너 "${l.name}"에 규칙을 하나 이상 추가해 주세요.`
    if (l.mode === 'l7' && (l.routes ?? []).some((r) => !r.pool)) return `리스너 "${l.name}" 규칙의 풀을 선택해 주세요.`
    if (l.tls && (!l.tls.certFile.trim() || !l.tls.keyFile.trim())) return `리스너 "${l.name}"의 인증서/키 파일 경로를 입력해 주세요.`
  }
  return null
}

// 모드에 맞지 않는 필드를 정리해 서버 검사(l4 에 routes/tls 금지)를 통과하게 한다
function normalize(spec: LBSpec): LBSpec {
  return {
    pools: spec.pools,
    listeners: spec.listeners.map((l) =>
      l.mode === 'l4' ? { name: l.name, mode: l.mode, address: l.address, pool: l.pool } : { ...l, pool: '' },
    ),
  }
}

export function LbConfigPage({ status, onChanged }: { status: Status | null; onChanged: () => void }) {
  const [saved, setSaved] = useState<LBSpec | null>(null)
  const [draft, setDraft] = useState<LBSpec | null>(null)
  const [loadError, setLoadError] = useState<string | null>(null)
  const [message, setMessage] = useState<{ tone: 'ok' | 'warn' | 'danger'; text: string } | null>(null)
  const [confirming, setConfirming] = useState(false)
  const [confirmPush, setConfirmPush] = useState(false)
  const [busy, setBusy] = useState(false)

  useEffect(() => {
    getConfig()
      .then((s) => {
        setSaved(s)
        setDraft(structuredClone(s))
      })
      .catch((e: unknown) => setLoadError(errorMessage(e)))
  }, [])

  if (loadError) return <p className="state state-error">설정을 불러오지 못했습니다: {loadError}</p>
  if (!draft || !saved) return <p className="state">불러오는 중입니다…</p>

  const dirty = JSON.stringify(draft) !== JSON.stringify(saved)
  const poolNames = draft.pools.map((p) => p.name).filter((n) => n.trim() !== '')

  const edit = (fn: (s: LBSpec) => void) => {
    setMessage(null)
    setDraft((prev) => {
      const next = structuredClone(prev as LBSpec)
      fn(next)
      return next
    })
  }

  const askSave = () => {
    const err = checkRequired(draft)
    if (err) {
      setMessage({ tone: 'danger', text: err })
      return
    }
    setConfirming(true)
  }

  const save = async () => {
    setBusy(true)
    try {
      const res = await putConfig(normalize(draft))
      setSaved(res.spec)
      setDraft(structuredClone(res.spec))
      if (!res.peer.enabled) setMessage({ tone: 'ok', text: '저장되었습니다.' })
      else if (res.peer.synced) setMessage({ tone: 'ok', text: '두 노드에 저장되었습니다.' })
      else setMessage({ tone: 'warn', text: `이 노드에만 저장되었습니다. 상대 노드: ${res.peer.error}` })
    } catch (e) {
      setMessage({ tone: 'danger', text: `적용하지 못했습니다: ${errorMessage(e)}` })
    } finally {
      setBusy(false)
      setConfirming(false)
      window.setTimeout(onChanged, 500) // 두 노드 설정 비교 결과를 다시 읽는다
    }
  }

  const push = async () => {
    setBusy(true)
    try {
      await pushConfig()
      setMessage({ tone: 'ok', text: '상대 노드에 보냈습니다.' })
    } catch (e) {
      setMessage({ tone: 'danger', text: `상대 노드에 보내지 못했습니다: ${errorMessage(e)}` })
    } finally {
      setBusy(false)
      setConfirmPush(false)
      window.setTimeout(onChanged, 500)
    }
  }

  // 풀 이름을 바꾸면 그 풀을 쓰는 리스너/규칙도 함께 바꾼다
  const renamePool = (i: number, name: string) =>
    edit((s) => {
      const old = s.pools[i].name
      s.pools[i].name = name
      for (const l of s.listeners) {
        if (l.pool === old) l.pool = name
        for (const r of l.routes ?? []) if (r.pool === old) r.pool = name
      }
    })

  return (
    <div className="page">
      <div className="page-head">
        <div>
          <h1>LB 설정</h1>
          <p className="small muted">
            lb.json · 저장하면 바로 적용됩니다. 적용에 실패하면 이전 설정으로 되돌립니다.
            {status?.cluster.enabled && ' 두 노드에 함께 저장됩니다.'}
          </p>
        </div>
        <div className="page-actions">
          {message && (
            <span className={`small ${message.tone}`} role="status">
              {message.text}
            </span>
          )}
          <button type="button" className="btn" disabled={!dirty || busy} onClick={() => setDraft(structuredClone(saved))}>
            되돌리기
          </button>
          <button type="button" className="btn btn-primary" disabled={!dirty || busy} onClick={askSave}>
            저장
          </button>
        </div>
      </div>

      <SyncNotice status={status} busy={busy} onPush={() => setConfirmPush(true)} />

      {/* ---- 풀 ---- */}
      <section className="section">
        <div className="section-head">
          <h2>풀</h2>
          <button type="button" className="btn btn-sm" onClick={() => edit((s) => s.pools.push(newPool(s.pools.length + 1)))}>
            풀 추가
          </button>
        </div>
        {draft.pools.length === 0 && <p className="state">등록된 풀이 없습니다.</p>}
        {draft.pools.map((p, i) => {
          const id = `pool-${i}`
          const hc = p.healthCheck
          const setHc = (fn: (h: typeof hc) => void) => edit((s) => fn(s.pools[i].healthCheck))
          return (
            <div key={i} className="cfg-item">
              <div className="cfg-row">
                <Field id={`${id}-name`} label="이름" required className="w-name">
                  <input id={`${id}-name`} className="input" value={p.name} onChange={(e) => renamePool(i, e.target.value)} />
                </Field>
                <Field id={`${id}-type`} label="헬스체크" className="w-type">
                  <select
                    id={`${id}-type`}
                    className="input"
                    value={hc.type}
                    onChange={(e) => setHc((h) => (h.type = e.target.value as CheckType))}
                  >
                    <option value="tcp">TCP 연결</option>
                    <option value="http">HTTP GET</option>
                  </select>
                </Field>
                {hc.type === 'http' && (
                  <Field id={`${id}-path`} label="검사 경로" className="w-path">
                    <input
                      id={`${id}-path`}
                      className="input input-mono"
                      value={hc.path}
                      placeholder="/"
                      onChange={(e) => setHc((h) => (h.path = e.target.value))}
                    />
                  </Field>
                )}
                <NumField id={`${id}-interval`} label="주기(ms)" value={hc.intervalMs} onChange={(v) => setHc((h) => (h.intervalMs = v))} />
                <NumField id={`${id}-timeout`} label="타임아웃(ms)" value={hc.timeoutMs} onChange={(v) => setHc((h) => (h.timeoutMs = v))} />
                <NumField id={`${id}-fall`} label="fall" title="연속 실패 횟수만큼 실패하면 down" value={hc.fall} onChange={(v) => setHc((h) => (h.fall = v))} />
                <NumField id={`${id}-rise`} label="rise" title="연속 성공 횟수만큼 성공하면 up" value={hc.rise} onChange={(v) => setHc((h) => (h.rise = v))} />
                <label className="cfg-check" title="LB 에서 백엔드로 HTTPS 로 요청합니다 (L7 중계, HTTP 헬스체크)">
                  <input
                    type="checkbox"
                    checked={p.tls !== undefined}
                    onChange={(e) => edit((s) => (s.pools[i].tls = e.target.checked ? {} : undefined))}
                  />
                  백엔드 HTTPS
                </label>
                <button type="button" className="btn btn-sm btn-ghost btn-danger cfg-del" onClick={() => edit((s) => s.pools.splice(i, 1))}>
                  풀 삭제
                </button>
              </div>

              {p.tls && (
                <div className="cfg-row">
                  <Field id={`${id}-ca`} label="CA 인증서 파일" className="w-file">
                    <input
                      id={`${id}-ca`}
                      className="input input-mono"
                      value={p.tls.caFile ?? ''}
                      placeholder={p.tls.insecureSkipVerify ? '검증하지 않음' : '비우면 시스템 CA'}
                      disabled={p.tls.insecureSkipVerify}
                      onChange={(e) => edit((s) => s.pools[i].tls && (s.pools[i].tls.caFile = e.target.value || undefined))}
                    />
                  </Field>
                  <Field id={`${id}-sn`} label="인증서 이름" className="w-host">
                    <input
                      id={`${id}-sn`}
                      className="input input-mono"
                      value={p.tls.serverName ?? ''}
                      placeholder="비우면 백엔드 IP"
                      onChange={(e) => edit((s) => s.pools[i].tls && (s.pools[i].tls.serverName = e.target.value || undefined))}
                    />
                  </Field>
                  <label className="cfg-check" title="백엔드 인증서를 확인하지 않습니다. 중간자 공격을 막지 못하므로 시험용으로만 사용하세요">
                    <input
                      type="checkbox"
                      checked={p.tls.insecureSkipVerify ?? false}
                      onChange={(e) =>
                        edit((s) => {
                          const t = s.pools[i].tls
                          if (!t) return
                          t.insecureSkipVerify = e.target.checked || undefined
                          if (e.target.checked) t.caFile = undefined
                        })
                      }
                    />
                    인증서 검증 안 함
                  </label>
                </div>
              )}

              <div className="cfg-sub">
                <span className="label required">백엔드 (host:port)</span>
                {p.backends.map((b, j) => (
                  <div key={j} className="cfg-line">
                    <input
                      aria-label={`${p.name} 백엔드 ${j + 1} 주소`}
                      className="input input-mono w-addr"
                      value={b.address}
                      placeholder="10.0.0.11:8080"
                      onChange={(e) => edit((s) => (s.pools[i].backends[j].address = e.target.value))}
                    />
                    <button type="button" className="btn btn-sm btn-ghost btn-danger" onClick={() => edit((s) => s.pools[i].backends.splice(j, 1))}>
                      삭제
                    </button>
                  </div>
                ))}
                <div>
                  <button type="button" className="btn btn-sm" onClick={() => edit((s) => s.pools[i].backends.push({ address: '' }))}>
                    백엔드 추가
                  </button>
                </div>
              </div>
            </div>
          )
        })}
      </section>

      {/* ---- 리스너 ---- */}
      <section className="section">
        <div className="section-head">
          <h2>리스너</h2>
          <button
            type="button"
            className="btn btn-sm"
            onClick={() => edit((s) => s.listeners.push(newListener(s.listeners.length + 1, s.pools[0]?.name ?? '')))}
          >
            리스너 추가
          </button>
        </div>
        {draft.listeners.length === 0 && <p className="state">등록된 리스너가 없습니다.</p>}
        {draft.listeners.map((l, i) => {
          const id = `ls-${i}`
          const setL = (fn: (x: ListenerSpec) => void) => edit((s) => fn(s.listeners[i]))
          return (
            <div key={i} className="cfg-item">
              <div className="cfg-row">
                <Field id={`${id}-name`} label="이름" required className="w-name">
                  <input id={`${id}-name`} className="input" value={l.name} onChange={(e) => setL((x) => (x.name = e.target.value))} />
                </Field>
                <Field id={`${id}-mode`} label="모드" className="w-type">
                  <select
                    id={`${id}-mode`}
                    className="input"
                    value={l.mode}
                    onChange={(e) =>
                      setL((x) => {
                        x.mode = e.target.value as ListenerMode
                        if (x.mode === 'l7' && !x.routes?.length) x.routes = [{ host: '', pathPrefix: '/', pool: poolNames[0] ?? '' }]
                        if (x.mode === 'l4' && !x.pool) x.pool = poolNames[0] ?? ''
                      })
                    }
                  >
                    <option value="l7">L7 (HTTP)</option>
                    <option value="l4">L4 (TCP)</option>
                  </select>
                </Field>
                <Field id={`${id}-addr`} label="수신 주소" required className="w-addr">
                  <input
                    id={`${id}-addr`}
                    className="input input-mono"
                    value={l.address}
                    placeholder=":80"
                    onChange={(e) => setL((x) => (x.address = e.target.value))}
                  />
                </Field>
                {l.mode === 'l4' && (
                  <Field id={`${id}-pool`} label="풀" required className="w-name">
                    <PoolSelect id={`${id}-pool`} value={l.pool} pools={poolNames} onChange={(v) => setL((x) => (x.pool = v))} />
                  </Field>
                )}
                {l.mode === 'l7' && (
                  <label className="cfg-check" title="클라이언트의 HTTPS 요청을 LB 인증서로 받습니다 (TLS 종료). 백엔드로 HTTPS 를 보내려면 풀의 백엔드 HTTPS 를 켭니다">
                    <input
                      type="checkbox"
                      checked={l.tls !== undefined}
                      onChange={(e) => setL((x) => (x.tls = e.target.checked ? { certFile: '', keyFile: '' } : undefined))}
                    />
                    HTTPS 수신
                  </label>
                )}
                <button type="button" className="btn btn-sm btn-ghost btn-danger cfg-del" onClick={() => edit((s) => s.listeners.splice(i, 1))}>
                  리스너 삭제
                </button>
              </div>

              {l.mode === 'l7' && l.tls && (
                <div className="cfg-row">
                  <Field id={`${id}-cert`} label="인증서 파일" required className="w-file">
                    <input
                      id={`${id}-cert`}
                      className="input input-mono"
                      value={l.tls.certFile}
                      placeholder="cert/server.crt"
                      onChange={(e) => setL((x) => x.tls && (x.tls.certFile = e.target.value))}
                    />
                  </Field>
                  <Field id={`${id}-key`} label="키 파일" required className="w-file">
                    <input
                      id={`${id}-key`}
                      className="input input-mono"
                      value={l.tls.keyFile}
                      placeholder="cert/server.key"
                      onChange={(e) => setL((x) => x.tls && (x.tls.keyFile = e.target.value))}
                    />
                  </Field>
                </div>
              )}

              {l.mode === 'l7' && (
                <div className="cfg-sub">
                  <span className="label">규칙 · Host 가 지정된 규칙, 그다음 경로 접두사가 긴 규칙이 우선합니다</span>
                  <div className="cfg-line cfg-route-head small muted">
                    <span className="w-host">호스트 (비우면 모두)</span>
                    <span className="w-prefix">경로 접두사</span>
                    <span className="w-name">풀</span>
                  </div>
                  {(l.routes ?? []).map((r, j) => {
                    const setR = (fn: (x: typeof r) => void) => setL((x) => x.routes && fn(x.routes[j]))
                    return (
                      <div key={j} className="cfg-line">
                        <input
                          aria-label={`${l.name} 규칙 ${j + 1} 호스트`}
                          className="input input-mono w-host"
                          value={r.host}
                          placeholder="api.example.com"
                          onChange={(e) => setR((x) => (x.host = e.target.value))}
                        />
                        <input
                          aria-label={`${l.name} 규칙 ${j + 1} 경로 접두사`}
                          className="input input-mono w-prefix"
                          value={r.pathPrefix}
                          placeholder="/"
                          onChange={(e) => setR((x) => (x.pathPrefix = e.target.value))}
                        />
                        <PoolSelect
                          id={`${id}-r${j}-pool`}
                          label={`${l.name} 규칙 ${j + 1} 풀`}
                          className="w-name"
                          value={r.pool}
                          pools={poolNames}
                          onChange={(v) => setR((x) => (x.pool = v))}
                        />
                        <button type="button" className="btn btn-sm btn-ghost btn-danger" onClick={() => setL((x) => x.routes?.splice(j, 1))}>
                          삭제
                        </button>
                      </div>
                    )
                  })}
                  <div>
                    <button
                      type="button"
                      className="btn btn-sm"
                      onClick={() => setL((x) => (x.routes = [...(x.routes ?? []), { host: '', pathPrefix: '/', pool: poolNames[0] ?? '' }]))}
                    >
                      규칙 추가
                    </button>
                  </div>
                </div>
              )}
            </div>
          )
        })}
      </section>

      {confirming && (
        <ConfirmModal title="설정을 적용하시겠습니까?" confirmLabel="적용" busy={busy} onConfirm={save} onCancel={() => setConfirming(false)}>
          {status?.cluster.enabled && <p>상대 노드에서 먼저 검사한 뒤 두 노드에 함께 저장합니다.</p>}
          <p>Active 노드에서는 리스너가 다시 시작됩니다.</p>
          <p className="muted">처리 중인 연결은 DRAIN_TIMEOUT_MS 동안 기다린 뒤 끊어지고, 다시 시작되는 동안 새 연결은 받지 않습니다.</p>
        </ConfirmModal>
      )}

      {confirmPush && (
        <ConfirmModal title="상대 노드에 보내시겠습니까?" confirmLabel="보내기" busy={busy} onConfirm={push} onCancel={() => setConfirmPush(false)}>
          <p>
            상대 노드({status?.ha.peer.nodeId || status?.cluster.peerApi})의 LB 설정을 이 노드({status?.ha.nodeId})의 저장된 설정으로 바꿉니다.
          </p>
          <p className="muted">화면에서 고친 뒤 저장하지 않은 내용은 보내지 않습니다. 상대가 Active 노드면 리스너가 다시 시작됩니다.</p>
        </ConfirmModal>
      )}
    </div>
  )
}

function Field({ id, label, required, className, children }: { id: string; label: string; required?: boolean; className?: string; children: ReactNode }) {
  return (
    <div className={className}>
      <label className={`label${required ? ' required' : ''}`} htmlFor={id}>
        {label}
      </label>
      {children}
    </div>
  )
}

function NumField({ id, label, title, value, onChange }: { id: string; label: string; title?: string; value: number; onChange: (v: number) => void }) {
  return (
    <div className="w-num" title={title}>
      <label className="label" htmlFor={id}>
        {label}
      </label>
      <input
        id={id}
        className="input input-mono"
        type="number"
        min={0}
        value={value || ''}
        placeholder="기본값"
        onChange={(e) => onChange(Number.parseInt(e.target.value, 10) || 0)}
      />
    </div>
  )
}

function PoolSelect(props: { id: string; label?: string; className?: string; value: string; pools: string[]; onChange: (v: string) => void }) {
  const { id, label, className, value, pools, onChange } = props
  const missing = value !== '' && !pools.includes(value)
  return (
    <select id={id} aria-label={label} className={`input ${className ?? ''}`} value={value} onChange={(e) => onChange(e.target.value)}>
      <option value="" disabled>
        풀 선택
      </option>
      {missing && <option value={value}>{value} (없음)</option>}
      {pools.map((p) => (
        <option key={p} value={p}>
          {p}
        </option>
      ))}
    </select>
  )
}

// SyncNotice 는 두 노드 설정 동기화 상태를 알린다.
function SyncNotice({ status, busy, onPush }: { status: Status | null; busy: boolean; onPush: () => void }) {
  if (!status?.ha.enabled) return null
  const c = status.cluster
  const peer = status.ha.peer.nodeId || '상대 노드'
  if (!c.enabled) {
    return <div className="notice">[HA] PEER_API 가 설정되지 않아 이 노드({status.ha.nodeId})에만 저장됩니다. 상대 노드에도 같은 설정을 적용해 주세요.</div>
  }
  if (!c.reachable) {
    return (
      <div className="notice notice-danger">
        <span>
          상대 노드 관리 API(<span className="mono">{c.peerApi}</span>)에 연결할 수 없습니다. 저장하면 이 노드에만 적용됩니다.
          {c.lastError && <span className="muted"> ({c.lastError})</span>}
        </span>
      </div>
    )
  }
  if (!c.configInSync) {
    return (
      <div className="notice notice-danger">
        <span>
          {peer} 의 LB 설정이 이 노드({status.ha.nodeId})와 다릅니다.
        </span>
        <button type="button" className="btn btn-sm" disabled={busy} onClick={onPush}>
          상대 노드에 보내기
        </button>
      </div>
    )
  }
  return null
}
