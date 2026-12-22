import { useCallback, useEffect, useState } from 'react'
import { errorMessage } from '../api/client'
import { getEnv, getPeerEnv, getStatus, putClusterEnv, restart, restartPeer } from '../api/lb'
import type { EnvFile, EnvScope, EnvSection, Status } from '../api/types'
import { ConfirmModal } from '../components/ConfirmModal'
import './pages.css'
import './EnvPage.css'

const RESTART_WAIT_MS = 60_000
const HA_WAIT_MS = 15_000

type Side = 'self' | 'peer'
type Phase = 'idle' | 'saving' | 'restarting'

interface NodeEnv {
  env: EnvFile | null
  draft: EnvSection[]
  error: string | null
}

interface Row {
  sec: string
  key: string
  scope: EnvScope
}

const empty: NodeEnv = { env: null, draft: [], error: null }

const findKey = (secs: EnvSection[], sec: string, key: string) => secs.find((s) => s.name === sec)?.keys.find((k) => k.key === key)

const valueOf = (secs: EnvSection[], sec: string, key: string): string | undefined => findKey(secs, sec, key)?.value

const commentOf = (secs: EnvSection[], sec: string, key: string): string => findKey(secs, sec, key)?.comment ?? ''

const isDirty = (n: NodeEnv) => n.env !== null && JSON.stringify(n.draft) !== JSON.stringify(n.env.sections)

const toPayload = (secs: EnvSection[]) => secs.map((s) => ({ ...s, keys: s.keys.map(({ key, value }) => ({ key, value, comment: '' })) }))

const sleep = (ms: number) => new Promise((r) => window.setTimeout(r, ms))

// rowsOf 는 두 노드 env.ini 의 키를 합친 목록이다 (이 노드 순서, 상대에만 있는 키는 뒤에)
function rowsOf(a: EnvSection[], b: EnvSection[]): Row[] {
  const out: Row[] = []
  for (const s of [...a, ...b]) {
    for (const k of s.keys) {
      if (!out.some((r) => r.sec === s.name && r.key === k.key)) out.push({ sec: s.name, key: k.key, scope: k.scope ?? 'node' })
    }
  }
  return out
}

const GROUPS: { scope: EnvScope; title: string; desc: (withPeer: boolean) => string }[] = [
  {
    scope: 'common',
    title: '공통 설정',
    desc: (withPeer) => (withPeer ? '두 노드에 같은 값으로 저장됩니다.' : '두 노드 HA 구성에서는 두 노드 값이 같아야 합니다.'),
  },
  { scope: 'node', title: '노드별 설정', desc: () => '노드마다 따로 저장됩니다.' },
  {
    scope: 'fixed',
    title: '접속·정체성 설정',
    desc: () =>
      '잘못 바꾸면 이 화면에 접속할 수 없게 되어 여기서는 바꿀 수 없습니다. 바꾸려면 각 노드의 env.ini 를 직접 수정하고 재시작해 주세요.',
  },
]

// EnvPage 는 이 노드와 상대 노드(HA + PEER_API 구성)의 env.ini 를 한 화면에서 보여주고 고친다.
// 키는 공통 / 노드별 / 읽기 전용으로 나눠 보여준다 (나누는 기준은 백엔드 config.EnvScope).
// 상대 노드는 이 노드가 대신 호출한다 (브라우저 → 이 노드 → 상대 노드).
export function EnvPage({ status, onRestarted }: { status: Status | null; onRestarted: () => void }) {
  const [self, setSelf] = useState<NodeEnv>(empty)
  const [peer, setPeer] = useState<NodeEnv>(empty)
  const [message, setMessage] = useState<{ tone: 'ok' | 'warn' | 'danger'; text: string } | null>(null)
  const [phase, setPhase] = useState<Phase>('idle')
  const [progress, setProgress] = useState('')
  const [confirmRestart, setConfirmRestart] = useState<Side | 'all' | null>(null)

  const withPeer = status?.cluster.enabled ?? false

  const loadSelf = useCallback(
    () =>
      getEnv()
        .then((e) => setSelf({ env: e, draft: structuredClone(e.sections), error: null }))
        .catch((e: unknown) => setSelf((p) => ({ ...p, error: errorMessage(e) }))),
    [],
  )
  const loadPeer = useCallback(
    () =>
      getPeerEnv()
        .then((e) => {
          setPeer({ env: e, draft: structuredClone(e.sections), error: null })
          return true
        })
        .catch((e: unknown) => {
          setPeer({ env: null, draft: [], error: errorMessage(e) })
          return false
        }),
    [],
  )

  useEffect(() => {
    loadSelf()
  }, [loadSelf])
  useEffect(() => {
    if (withPeer) loadPeer()
  }, [withPeer, loadPeer])

  if (self.error && !self.env) return <p className="state state-error">env.ini 를 불러오지 못했습니다: {self.error}</p>
  if (!self.env) return <p className="state">불러오는 중입니다…</p>

  const busy = phase !== 'idle'
  const hasPeer = withPeer && peer.env !== null
  const dirty = isDirty(self) || (hasPeer && isDirty(peer))
  const restAddr = `${valueOf(self.env.sections, 'REST', 'IP') || '0.0.0.0'}:${valueOf(self.env.sections, 'REST', 'PORT') ?? ''}`
  const rows = rowsOf(self.draft, withPeer ? peer.draft : [])

  const selfName = status?.ha.nodeId || '이 노드'
  const peerName = status?.ha.peer.nodeId || '상대 노드'
  const nameOf = (side: Side) => (side === 'self' ? selfName : peerName)

  const setValue = (sides: Side[], sec: string, key: string, value: string) => {
    setMessage(null)
    for (const side of sides) {
      ;(side === 'self' ? setSelf : setPeer)((prev) => {
        const draft = structuredClone(prev.draft)
        const k = findKey(draft, sec, key)
        if (!k) return prev
        k.value = value
        return { ...prev, draft }
      })
    }
  }

  const revert = () => {
    setMessage(null)
    setSelf((p) => (p.env ? { ...p, draft: structuredClone(p.env.sections) } : p))
    setPeer((p) => (p.env ? { ...p, draft: structuredClone(p.env.sections) } : p))
  }

  // 바뀐 노드만 저장한다. 서버가 양쪽을 먼저 검사하므로 어느 한쪽이 틀리면 아무 데도 저장되지 않는다.
  const save = async () => {
    setPhase('saving')
    setMessage(null)
    try {
      const res = await putClusterEnv(isDirty(self) ? toPayload(self.draft) : null, hasPeer && isDirty(peer) ? toPayload(peer.draft) : null)
      if (res.self) setSelf({ env: res.self, draft: structuredClone(res.self.sections), error: null })
      if (res.peer) setPeer({ env: res.peer, draft: structuredClone(res.peer.sections), error: null })
      if (res.peerError) {
        setMessage({ tone: 'warn', text: `이 노드에만 저장되었습니다. 상대 노드: ${res.peerError}` })
      } else if (withPeer && !hasPeer) {
        setMessage({ tone: 'warn', text: '상대 노드를 불러오지 못해 이 노드에만 저장되었습니다. 재시작하면 적용됩니다.' })
      } else {
        setMessage({ tone: 'ok', text: '저장되었습니다. 재시작하면 적용됩니다.' })
      }
    } catch (e) {
      setMessage({ tone: 'danger', text: `저장하지 못했습니다. ${errorMessage(e)}` })
    }
    setPhase('idle')
  }

  // restartOne 은 재시작을 요청하고, 그 노드 프로세스가 새로 시작될 때까지(startedAt 이 바뀔 때까지) 기다린다.
  // 이 노드가 Active 면 재시작 중에 VIP 가 상대로 넘어가고, 다시 응답하는 쪽은 상대 노드일 수 있다 (로그인은 유지됨).
  const restartOne = async (side: Side): Promise<boolean> => {
    const before = (side === 'self' ? self : peer).env?.startedAt
    try {
      await (side === 'self' ? restart() : restartPeer())
    } catch (e) {
      setMessage({ tone: 'danger', text: `${nameOf(side)} 재시작을 요청하지 못했습니다: ${errorMessage(e)}` })
      return false
    }
    const deadline = Date.now() + RESTART_WAIT_MS
    await sleep(1000)
    while (Date.now() < deadline) {
      try {
        const e = side === 'self' ? await getEnv() : await getPeerEnv()
        if (!before || e.startedAt !== before) {
          ;(side === 'self' ? setSelf : setPeer)({ env: e, draft: structuredClone(e.sections), error: null })
          if (side === 'self' && withPeer) {
            // 상대 노드 칸도 다시 읽는다 (VIP 가 넘어갔다면 방금 재시작한 노드가 상대 노드가 된다)
            while (Date.now() < deadline && !(await loadPeer())) await sleep(1000)
          }
          onRestarted()
          return true
        }
      } catch {
        // 재시작 중
      }
      await sleep(1000)
    }
    setMessage({
      tone: 'danger',
      text:
        side === 'self'
          ? `재시작 후 응답이 없습니다. 관리 주소(${restAddr})로 접속하거나 서버 로그를 확인해 주세요.`
          : `${peerName} 이(가) 재시작 후 응답하지 않습니다. 상대 노드 서버 로그를 확인해 주세요.`,
    })
    return false
  }

  // waitPeerHA 는 재시작한 노드가 HA 하트비트를 다시 주고받는지 확인한다. (두 노드가 함께 내려가지 않도록)
  const waitPeerHA = async (): Promise<boolean> => {
    const deadline = Date.now() + HA_WAIT_MS
    await sleep(2000)
    while (Date.now() < deadline) {
      try {
        if ((await getStatus()).ha.peer.reachable) return true
      } catch {
        // 다시 시도
      }
      await sleep(1000)
    }
    return false
  }

  const doRestart = async (target: Side | 'all') => {
    setConfirmRestart(null)
    setPhase('restarting')
    setMessage(null)
    if (target !== 'all') {
      setProgress(`${nameOf(target)} 재시작하는 중입니다…`)
      if (await restartOne(target)) setMessage({ tone: 'ok', text: `${nameOf(target)} 이(가) 재시작되었습니다.` })
    } else {
      // Standby 를 먼저, Active 를 나중에 재시작한다. 앞 노드의 HA 연결을 확인한 뒤 다음 노드를 재시작해 두 노드가 함께 내려가지 않게 한다.
      const order: Side[] = status?.ha.role === 'ACTIVE' ? ['peer', 'self'] : ['self', 'peer']
      const names = order.map(nameOf)
      setProgress(`1/2 ${names[0]} 재시작하는 중입니다…`)
      if (await restartOne(order[0])) {
        setProgress(`${names[0]} 의 HA 연결을 확인하는 중입니다…`)
        if (!(await waitPeerHA())) {
          setMessage({ tone: 'danger', text: `${names[0]} 의 HA 연결이 확인되지 않아 ${names[1]} 은(는) 재시작하지 않았습니다.` })
        } else {
          setProgress(`2/2 ${names[1]} 재시작하는 중입니다…`)
          if (await restartOne(order[1])) setMessage({ tone: 'ok', text: '두 노드가 재시작되었습니다.' })
        }
      }
    }
    setProgress('')
    setPhase('idle')
  }

  // 컴포넌트가 아닌 함수로 그린다 (렌더마다 새 컴포넌트가 되면 입력 칸이 다시 만들어져 포커스를 잃는다)
  const nodeHead = (side: Side, n: NodeEnv) => {
    const role = side === 'self' ? status?.ha.role : status?.ha.peer.role
    return (
      <div key={`head-${side}`} className="env-node">
        <div className="env-node-title">
          <strong className="mono">{nameOf(side)}</strong>
          <span className="small muted">
            {side === 'self' ? '이 노드' : '상대 노드'}
            {status?.ha.enabled && role ? ` · ${role}` : ''}
          </span>
        </div>
        {n.env?.restartRequired && <span className="small warn">재시작 필요</span>}
        {side === 'peer' && n.error && (
          <span className="small danger" title={n.error}>
            불러오지 못했습니다
          </span>
        )}
        {side === 'peer' && n.error ? (
          <button type="button" className="btn btn-sm" disabled={busy} onClick={loadPeer}>
            다시 시도
          </button>
        ) : (
          <button
            type="button"
            className="btn btn-sm"
            disabled={busy || isDirty(n) || !n.env}
            title={isDirty(n) ? '저장한 뒤 재시작할 수 있습니다' : undefined}
            onClick={() => setConfirmRestart(side)}
          >
            재시작
          </button>
        )}
      </div>
    )
  }

  const missing = (side: Side, n: NodeEnv) => (
    <div key={side} className="env-cell">
      <span className="muted" title={n.env ? `${nameOf(side)} 의 env.ini 에 없는 키입니다` : undefined}>
        —
      </span>
    </div>
  )

  const input = (id: string, label: string, value: string, changed: boolean, onChange: (v: string) => void) => (
    <input
      id={id}
      aria-label={label}
      className={`input input-mono${changed ? ' is-changed' : ''}`}
      value={value}
      disabled={busy}
      onChange={(e) => onChange(e.target.value)}
    />
  )

  // 노드별 칸 (노드별 키는 입력, 읽기 전용 키는 값만)
  const cell = (side: Side, n: NodeEnv, r: Row) => {
    const v = valueOf(n.draft, r.sec, r.key)
    if (v === undefined) return missing(side, n)
    if (r.scope === 'fixed') {
      return (
        <div key={side} className="env-cell">
          <span className="mono env-readonly" title={v || '비어 있음'}>
            {v || <span className="muted">(비어 있음)</span>}
          </span>
        </div>
      )
    }
    const changed = n.env !== null && v !== valueOf(n.env.sections, r.sec, r.key)
    return (
      <div key={side} className="env-cell">
        {input(`env-${side}-${r.sec}-${r.key}`, `${nameOf(side)} [${r.sec}] ${r.key}`, v, changed, (val) => setValue([side], r.sec, r.key, val))}
      </div>
    )
  }

  // 공통 칸: 두 노드 칸을 합친 입력 하나. 고치면 두 노드 값을 함께 바꾼다.
  const commonCell = (r: Row) => {
    const sv = valueOf(self.draft, r.sec, r.key)
    const pv = valueOf(peer.draft, r.sec, r.key)
    const v = sv ?? pv ?? ''
    const changed =
      (sv !== undefined && sv !== valueOf(self.env?.sections ?? [], r.sec, r.key)) ||
      (pv !== undefined && pv !== valueOf(peer.env?.sections ?? [], r.sec, r.key))
    const differs = sv !== undefined && pv !== undefined && sv !== pv
    return (
      <div key="common" className="env-cell env-cell-span">
        {input(`env-self-${r.sec}-${r.key}`, `[${r.sec}] ${r.key} (두 노드 공통)`, v, changed, (val) => setValue(['self', 'peer'], r.sec, r.key, val))}
        {differs && (
          <span className="small warn env-diff">
            두 노드 값이 다릅니다 · {peerName}: <span className="mono">{pv || '(비어 있음)'}</span>
            <button type="button" className="btn btn-sm" disabled={busy} onClick={() => setValue(['peer'], r.sec, r.key, sv)}>
              이 값으로 맞추기
            </button>
          </span>
        )}
        {sv !== undefined && pv === undefined && <span className="small muted env-diff">{peerName} 의 env.ini 에는 없는 키입니다</span>}
      </div>
    )
  }

  const row = (r: Row) => {
    const changed =
      valueOf(self.draft, r.sec, r.key) !== (self.env ? valueOf(self.env.sections, r.sec, r.key) : undefined) ||
      (hasPeer && valueOf(peer.draft, r.sec, r.key) !== valueOf(peer.env?.sections ?? [], r.sec, r.key))
    const editable = r.scope !== 'fixed'
    const Label = editable ? 'label' : 'span'
    return (
      <div key={`${r.sec}.${r.key}`} className="env-row">
        <Label {...(editable ? { htmlFor: `env-self-${r.sec}-${r.key}` } : {})} className="mono env-key">
          <span className="muted">[{r.sec}]&nbsp;</span>
          {r.key}
          {changed && <span className="warn"> •</span>}
        </Label>
        {r.scope === 'common' && hasPeer ? (
          commonCell(r)
        ) : (
          <>
            {cell('self', self, r)}
            {withPeer && cell('peer', peer, r)}
          </>
        )}
        <span className="small muted env-comment">{commentOf(self.draft, r.sec, r.key) || commentOf(peer.draft, r.sec, r.key)}</span>
      </div>
    )
  }

  const restartOrder = status?.ha.role === 'ACTIVE' ? [peerName, selfName] : [selfName, peerName]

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
          {progress && <span className="small muted">{progress}</span>}
          {hasPeer && (
            <button
              type="button"
              className="btn"
              disabled={busy || dirty}
              title={dirty ? '저장한 뒤 재시작할 수 있습니다' : undefined}
              onClick={() => setConfirmRestart('all')}
            >
              두 노드 순차 재시작
            </button>
          )}
          <button type="button" className="btn" disabled={!dirty || busy} onClick={revert}>
            되돌리기
          </button>
          <button type="button" className="btn btn-primary" disabled={!dirty || busy} onClick={save}>
            {phase === 'saving' ? '저장 중…' : '저장'}
          </button>
        </div>
      </div>

      {status?.ha.enabled && !withPeer && (
        <div className="notice">[HA] PEER_API 를 설정하면 상대 노드의 환경 설정도 이 화면에서 보고 고칠 수 있습니다.</div>
      )}
      {withPeer && peer.error && (
        <div className="notice notice-danger">
          <span>
            상대 노드 env.ini 를 불러오지 못했습니다: <span className="muted">{peer.error}</span> · 공통 설정은 이 노드에만 저장됩니다.
          </span>
        </div>
      )}

      <div className={`env-grid${withPeer ? ' env-grid-two' : ''}`}>
        <div className="env-head" />
        {nodeHead('self', self)}
        {withPeer && nodeHead('peer', peer)}
        <div className="env-head" />

        {GROUPS.map((g) => {
          const list = rows.filter((r) => r.scope === g.scope)
          if (list.length === 0) return null
          return (
            <div key={g.scope} className="env-sec-group">
              <div className="env-sec">
                <h2>{g.title}</h2>
                <p className="small muted">{g.desc(withPeer)}</p>
              </div>
              {list.map(row)}
            </div>
          )
        })}
      </div>

      {confirmRestart && (
        <ConfirmModal
          title={confirmRestart === 'all' ? '두 노드를 차례로 재시작하시겠습니까?' : `${nameOf(confirmRestart)} 을(를) 재시작하시겠습니까?`}
          confirmLabel="재시작"
          onConfirm={() => doRestart(confirmRestart)}
          onCancel={() => setConfirmRestart(null)}
        >
          <p>env.ini 를 다시 읽어 서비스를 다시 시작합니다. 그동안 그 노드의 트래픽 처리가 잠시 멈춥니다.</p>
          {confirmRestart === 'all' ? (
            <p className="muted">
              <span className="mono">{restartOrder[0]}</span> 을(를) 먼저 재시작하고, HA 연결이 확인되면{' '}
              <span className="mono">{restartOrder[1]}</span> 을(를) 재시작합니다. 두 노드가 함께 내려가지 않습니다.
            </p>
          ) : (
            status?.ha.enabled && <p className="muted">재시작하는 노드가 Active 면 상대 노드가 Active 를 이어받습니다.</p>
          )}
          {confirmRestart !== 'peer' && (
            <p className="muted">
              관리 주소: <span className="mono">{restAddr}</span>
            </p>
          )}
        </ConfirmModal>
      )}
    </div>
  )
}
