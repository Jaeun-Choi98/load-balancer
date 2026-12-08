import { useEffect, useState } from 'react'
import { errorMessage } from '../api/client'
import { getConfig } from '../api/lb'
import type { LBSpec, TrafficRequest } from '../api/types'
import { FlowDiagram } from '../components/FlowDiagram'
import { RequestTable } from '../components/RequestTable'
import type { LiveData, RecentRequest } from '../hooks/useLiveData'
import { formatNumber, vipAddress } from '../utils/format'
import './pages.css'

export function TrafficPage({ live }: { live: LiveData }) {
  const [spec, setSpec] = useState<LBSpec | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [highlight, setHighlight] = useState<TrafficRequest | null>(null)
  // 표에 마우스/포커스가 있는 동안은 목록을 멈춰서 행이 밀려나지 않게 한다
  const [frozen, setFrozen] = useState<RecentRequest[] | null>(null)

  useEffect(() => {
    getConfig()
      .then(setSpec)
      .catch((e: unknown) => setError(errorMessage(e)))
  }, [])

  const { status, traffic } = live
  const perSec = traffic?.flows.reduce((a, f) => a + f.count, 0) ?? 0

  return (
    <div className="page">
      <NodeStatus live={live} />

      <section className="section">
        <div className="section-head">
          <h2>트래픽 흐름</h2>
          <span className="small muted">
            {live.connected ? `초당 ${formatNumber(perSec)}건 · 선 굵기는 초당 요청 수 (L4 는 새 연결 수)` : '실시간 연결이 끊겼습니다. 다시 연결하는 중입니다.'}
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
          <FlowDiagram spec={spec} status={status} traffic={traffic} highlight={highlight} />
        )}
      </section>

      <section className="section">
        <div className="section-head">
          <h2>최근 요청</h2>
          <span className="small muted">
            {frozen ? '목록 갱신을 멈췄습니다. 표 밖으로 나가면 다시 갱신됩니다.' : '행에 마우스를 올리면 흐름도에 경로가 표시됩니다. (최대 100건)'}
          </span>
        </div>
        <div
          onMouseEnter={() => setFrozen((f) => f ?? live.requests)}
          onMouseLeave={() => setFrozen(null)}
          onFocus={() => setFrozen((f) => f ?? live.requests)}
          onBlur={(e) => {
            if (!e.currentTarget.contains(e.relatedTarget as Node | null)) setFrozen(null)
          }}
        >
          <RequestTable requests={frozen ?? live.requests} onHighlight={setHighlight} />
        </div>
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
