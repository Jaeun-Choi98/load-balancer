import type { TrafficRequest } from '../api/types'
import type { RecentRequest } from '../hooks/useLiveData'
import { formatLatency } from '../utils/format'
import './RequestTable.css'

interface Props {
  requests: RecentRequest[]
  onHighlight: (r: TrafficRequest | null) => void
}

// 최근 요청 목록. 행에 마우스를 올리거나 Tab 으로 이동하면 흐름도에 경로가 표시된다.
export function RequestTable({ requests, onHighlight }: Props) {
  if (requests.length === 0) {
    return <p className="state">최근 요청이 없습니다.</p>
  }
  return (
    <table className="req-table">
      <colgroup>
        <col style={{ width: 176 }} />
        <col />
        <col />
        <col style={{ width: 170 }} />
        <col style={{ width: 84 }} />
      </colgroup>
      <thead>
        <tr>
          <th>시각</th>
          <th>요청</th>
          <th>경로 (리스너 → 규칙 → 풀 → 백엔드)</th>
          <th>결과</th>
          <th className="num">지연</th>
        </tr>
      </thead>
      <tbody>
        {requests.map((r) => {
          const l4 = r.method === ''
          const req = l4 ? `TCP 연결 · ${r.client}` : `${r.method} ${r.host}${r.path}`
          const path = [r.listener, r.route || (l4 ? '' : '-'), r.pool || '-', r.backend || '-'].filter((s) => s !== '').join(' → ')
          return (
            <tr
              key={r.seq}
              tabIndex={0}
              onMouseEnter={() => onHighlight(r)}
              onMouseLeave={() => onHighlight(null)}
              onFocus={() => onHighlight(r)}
              onBlur={() => onHighlight(null)}
            >
              <td className="mono muted">{r.time}</td>
              <td className="mono ellipsis" title={`${req}\n클라이언트 ${r.client}`}>
                {req}
              </td>
              <td className="mono muted ellipsis" title={path}>
                {path}
              </td>
              <td className="ellipsis" title={r.error || undefined}>
                <Result r={r} />
              </td>
              <td className="mono num">{formatLatency(r.latencyMs)}</td>
            </tr>
          )
        })}
      </tbody>
    </table>
  )
}

function Result({ r }: { r: TrafficRequest }) {
  if (r.method === '') {
    return r.error ? <span className="danger">{r.error}</span> : <span className="ok">연결됨</span>
  }
  const tone = r.status >= 500 || r.status === 0 ? 'danger' : r.status >= 400 ? 'warn' : 'ok'
  return (
    <span className={tone}>
      <span className="mono">{r.status || '-'}</span>
      {r.error && <span className="small"> {r.error}</span>}
    </span>
  )
}
