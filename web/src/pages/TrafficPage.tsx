import { useEffect, useMemo, useState } from 'react'
import { errorMessage } from '../api/client'
import { getConfig } from '../api/lb'
import type { LBSpec, TrafficRequest } from '../api/types'
import { emptyFlowFilter, FlowDiagram, type FlowFilter } from '../components/FlowDiagram'
import { RequestTable } from '../components/RequestTable'
import type { LiveData } from '../hooks/useLiveData'
import { formatNumber, vipAddress } from '../utils/format'
import './pages.css'
import './TrafficPage.css'

type Tab = 'all' | 'errors'

interface Frozen {
  requests: TrafficRequest[]
  errors: TrafficRequest[]
}

const matches = (r: TrafficRequest, f: FlowFilter, q: string) =>
  (f.listener === '' || r.listener === f.listener) &&
  (f.pool === '' || r.pool === f.pool) &&
  (f.backend === '' || r.backend === f.backend) &&
  (q === '' || [r.client, r.host, r.path, r.error, r.method].some((v) => v.toLowerCase().includes(q)))

export function TrafficPage({ live }: { live: LiveData }) {
  const [spec, setSpec] = useState<LBSpec | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [hover, setHover] = useState<TrafficRequest | null>(null)
  const [selected, setSelected] = useState<TrafficRequest | null>(null)
  const [tab, setTab] = useState<Tab>('all')
  const [filter, setFilter] = useState<FlowFilter>(emptyFlowFilter)
  const [query, setQuery] = useState('')
  // 일시정지 중에는 멈춘 시점의 목록을 보여준다
  const [frozen, setFrozen] = useState<Frozen | null>(null)

  useEffect(() => {
    getConfig()
      .then(setSpec)
      .catch((e: unknown) => setError(errorMessage(e)))
  }, [])

  const { status, traffic } = live
  const perSec = traffic?.flows.reduce((a, f) => a + f.count, 0) ?? 0

  const shown = frozen ?? { requests: live.requests, errors: live.errors }
  const source = tab === 'all' ? shown.requests : shown.errors
  const q = query.trim().toLowerCase()
  const filtered = useMemo(() => source.filter((r) => matches(r, filter, q)), [source, filter, q])
  const filtering = q !== '' || filter.listener !== '' || filter.pool !== '' || filter.backend !== ''

  // 멈춘 뒤 새로 들어온 수
  const newCount = frozen
    ? (tab === 'all' ? live.requests : live.errors).filter((r) => r.id > ((tab === 'all' ? frozen.requests : frozen.errors)[0]?.id ?? 0)).length
    : 0

  const pause = () => setFrozen((f) => f ?? { requests: live.requests, errors: live.errors })
  const resume = () => setFrozen(null)

  // 행을 펼치면 목록이 밀려나지 않도록 멈춘다
  const select = (r: TrafficRequest | null) => {
    setSelected(r)
    if (r) pause()
  }

  const pools = spec?.pools ?? []
  const backends = pools.find((p) => p.name === filter.pool)?.backends ?? []

  return (
    <div className="page">
      <NodeStatus live={live} />

      <section className="section">
        <div className="section-head">
          <h2>트래픽 흐름</h2>
          <span className="small muted">
            {live.connected
              ? `초당 ${formatNumber(perSec)}건 · 선 굵기는 초당 요청 수 (L4 는 새 연결 수) · 리스너/풀/백엔드를 누르면 아래 목록을 거릅니다`
              : '실시간 연결이 끊겼습니다. 다시 연결하는 중입니다.'}
          </span>
        </div>
        {status && !status.lb.active && (
          <div className="notice">
            이 노드는 Standby 입니다. 트래픽은 Active 노드
            {status.ha.peer.nodeId ? ` (${status.ha.peer.nodeId})` : ''}에서 처리됩니다.
          </div>
        )}
        {status?.lb.dataPlaneError && (
          <div className="notice notice-danger">리스너를 시작하지 못했습니다: {status.lb.dataPlaneError}</div>
        )}
        {error ? (
          <p className="state state-error">설정을 불러오지 못했습니다: {error}</p>
        ) : spec === null ? (
          <p className="state">불러오는 중입니다…</p>
        ) : spec.listeners.length === 0 && spec.pools.length === 0 ? (
          <p className="state">등록된 리스너와 풀이 없습니다. LB 설정에서 추가해 주세요.</p>
        ) : (
          <FlowDiagram
            spec={spec}
            status={status}
            traffic={traffic}
            highlight={hover ?? selected}
            filter={filter}
            onFilter={(f) => {
              setFilter(f)
              setSelected(null)
            }}
          />
        )}
      </section>

      <section className="section">
        <div className="section-head">
          <h2>최근 요청</h2>
          <span className="small muted">행을 누르면 상세 정보가 펼쳐지고, 마우스를 올리면 흐름도에 경로가 표시됩니다.</span>
        </div>

        <div className="req-toolbar">
          <div className="req-tabs" role="tablist" aria-label="최근 요청 종류">
            {(
              [
                ['all', '전체', shown.requests.length],
                ['errors', '오류만', shown.errors.length],
              ] as [Tab, string, number][]
            ).map(([t, label, n]) => (
              <button
                key={t}
                type="button"
                role="tab"
                aria-selected={tab === t}
                className={`req-tab${tab === t ? ' is-active' : ''}`}
                onClick={() => {
                  setTab(t)
                  setSelected(null)
                }}
              >
                {label} <span className={t === 'errors' && n > 0 ? 'danger' : 'muted'}>{formatNumber(n)}</span>
              </button>
            ))}
          </div>

          <label className="sr-only" htmlFor="req-listener">
            리스너
          </label>
          <select
            id="req-listener"
            className="input req-select"
            value={filter.listener}
            onChange={(e) => setFilter({ ...filter, listener: e.target.value })}
          >
            <option value="">리스너 전체</option>
            {(spec?.listeners ?? []).map((l) => (
              <option key={l.name} value={l.name}>
                {l.name}
              </option>
            ))}
          </select>
          <label className="sr-only" htmlFor="req-pool">
            풀
          </label>
          <select
            id="req-pool"
            className="input req-select"
            value={filter.pool}
            onChange={(e) => setFilter({ ...filter, pool: e.target.value, backend: '' })}
          >
            <option value="">풀 전체</option>
            {pools.map((p) => (
              <option key={p.name} value={p.name}>
                {p.name}
              </option>
            ))}
          </select>
          <label className="sr-only" htmlFor="req-backend">
            백엔드
          </label>
          <select
            id="req-backend"
            className="input req-select"
            value={filter.backend}
            disabled={filter.pool === ''}
            title={filter.pool === '' ? '풀을 먼저 고르세요' : undefined}
            onChange={(e) => setFilter({ ...filter, backend: e.target.value })}
          >
            <option value="">백엔드 전체</option>
            {backends.map((b) => (
              <option key={b.address} value={b.address}>
                {b.address}
              </option>
            ))}
          </select>
          <label className="sr-only" htmlFor="req-query">
            검색
          </label>
          <input
            id="req-query"
            className="input req-search"
            placeholder="호스트, 경로, 클라이언트, 오류 검색"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
          />
          {filtering && (
            <button
              type="button"
              className="btn btn-sm btn-ghost"
              onClick={() => {
                setFilter(emptyFlowFilter)
                setQuery('')
              }}
            >
              필터 해제
            </button>
          )}

          <div className="req-live">
            {frozen ? (
              <>
                <span className="small muted">{newCount > 0 ? `멈춘 뒤 새 요청 ${formatNumber(newCount)}건` : '일시정지됨'}</span>
                <button type="button" className="btn btn-sm" onClick={resume}>
                  이어보기
                </button>
              </>
            ) : (
              <button type="button" className="btn btn-sm" onClick={pause}>
                일시정지
              </button>
            )}
          </div>
        </div>

        <p className="small muted req-note">
          {tab === 'all'
            ? `최근 ${formatNumber(shown.requests.length)}건 (최대 500건, 트래픽이 많으면 초당 20건씩만 표시)`
            : `최근 오류 ${formatNumber(shown.errors.length)}건 (최대 200건) · 5xx 응답, 백엔드 연결 실패, 정상 백엔드 없음`}
          {filtering && ` · 조건에 맞는 ${formatNumber(filtered.length)}건`}
        </p>

        <RequestTable
          requests={filtered}
          selectedId={selected?.id ?? null}
          empty={
            filtering
              ? '조건에 맞는 요청이 없습니다.'
              : tab === 'errors'
                ? '최근 오류가 없습니다.'
                : '최근 요청이 없습니다.'
          }
          onSelect={select}
          onHighlight={setHover}
        />
      </section>
    </div>
  )
}

function NodeStatus({ live }: { live: LiveData }) {
  const { status, statusError } = live
  if (statusError && !status) return <p className="state state-error">상태를 불러오지 못했습니다: {statusError}</p>
  if (!status) return <p className="state">불러오는 중입니다…</p>

  const { ha } = status
  const vip = vipAddress(ha.vip)
  return (
    <div className="nodes">
      <div className="node-item">
        <span className="label">이 노드</span>
        <span className="value">
          <span className={`dot ${status.lb.active ? 'dot-ok' : ''}`} />
          {ha.nodeId} · {ha.enabled ? ha.role : '단일 노드'}
        </span>
        <span className="small muted">
          {ha.enabled ? `우선순위 ${ha.priority} · ${ha.since} 부터` : `${ha.since} 부터 Active`}
        </span>
      </div>
      {ha.enabled && (
        <div className="node-item">
          <span className="label">상대 노드</span>
          <span className="value">
            <span className={`dot ${ha.peer.reachable ? (ha.peer.role === 'ACTIVE' ? 'dot-ok' : '') : 'dot-danger'}`} />
            {ha.peer.reachable ? `${ha.peer.nodeId} · ${ha.peer.role}` : '응답 없음'}
          </span>
          <span className="small muted">
            {ha.peer.address}
            {ha.peer.lastSeen ? ` · 마지막 하트비트 ${ha.peer.lastSeen}` : ''}
          </span>
        </div>
      )}
      <div className="node-item">
        <span className="label">VIP</span>
        <span className="value mono">{vip || '미설정'}</span>
        <span className="small muted">{vip ? `Active 노드가 보유` : '리스너는 노드의 모든 주소에서 수신합니다'}</span>
      </div>
    </div>
  )
}
