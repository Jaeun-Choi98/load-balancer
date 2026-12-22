import { Fragment } from 'react'
import type { TrafficRequest } from '../api/types'
import { formatLatency } from '../utils/format'
import './RequestTable.css'

interface Props {
  requests: TrafficRequest[]
  selectedId: number | null
  empty: string
  onSelect: (r: TrafficRequest | null) => void
  onHighlight: (r: TrafficRequest | null) => void
}

const isL4 = (r: TrafficRequest) => r.method === ''
const requestText = (r: TrafficRequest) => (isL4(r) ? 'TCP 연결' : `${r.method} ${r.host}${r.path}`)
const pathText = (r: TrafficRequest) =>
  [r.listener, r.route || (isL4(r) ? '' : '-'), r.pool || '-', r.backend || '-'].filter((s) => s !== '').join(' → ')

// 최근 요청 목록.
// 행에 마우스를 올리거나 Tab 으로 이동하면 흐름도에 경로가 표시되고, 누르면(Enter) 아래에 상세 정보가 펼쳐진다.
export function RequestTable({ requests, selectedId, empty, onSelect, onHighlight }: Props) {
  if (requests.length === 0) {
    return <p className="state">{empty}</p>
  }
  return (
    <table className="req-table">
      <colgroup>
        <col style={{ width: 168 }} />
        <col style={{ width: 150 }} />
        <col />
        <col />
        <col style={{ width: 170 }} />
        <col style={{ width: 84 }} />
      </colgroup>
      <thead>
        <tr>
          <th>시각</th>
          <th>클라이언트</th>
          <th>요청</th>
          <th>경로 (리스너 → 규칙 → 풀 → 백엔드)</th>
          <th>결과</th>
          <th className="num">지연</th>
        </tr>
      </thead>
      <tbody>
        {requests.map((r) => {
          const open = r.id === selectedId
          const toggle = () => onSelect(open ? null : r)
          return (
            <Fragment key={r.id}>
              <tr
                tabIndex={0}
                className={open ? 'is-open' : undefined}
                aria-expanded={open}
                onClick={toggle}
                onKeyDown={(e) => {
                  if (e.key === 'Enter' || e.key === ' ') {
                    e.preventDefault()
                    toggle()
                  }
                }}
                onMouseEnter={() => onHighlight(r)}
                onMouseLeave={() => onHighlight(null)}
                onFocus={() => onHighlight(r)}
                onBlur={() => onHighlight(null)}
              >
                <td className="mono muted">{r.time}</td>
                <td className="mono ellipsis" title={r.client}>
                  {r.client}
                </td>
                <td className="mono ellipsis" title={requestText(r)}>
                  {requestText(r)}
                </td>
                <td className="mono muted ellipsis" title={pathText(r)}>
                  {pathText(r)}
                </td>
                <td className="ellipsis" title={r.error || undefined}>
                  <Result r={r} />
                </td>
                <td className="mono num">{formatLatency(r.latencyMs)}</td>
              </tr>
              {open && (
                <tr className="req-detail">
                  <td colSpan={6}>
                    <Detail r={r} />
                  </td>
                </tr>
              )}
            </Fragment>
          )
        })}
      </tbody>
    </table>
  )
}

function Result({ r }: { r: TrafficRequest }) {
  if (isL4(r)) {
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

function Detail({ r }: { r: TrafficRequest }) {
  const l4 = isL4(r)
  const items: [string, string][] = [
    ['시각', r.time],
    ['클라이언트', r.client],
    ...(l4
      ? ([['종류', 'TCP 연결 (L4)']] as [string, string][])
      : ([
          ['메서드', r.method],
          ['호스트', r.host || '-'],
          ['경로', r.path || '-'],
        ] as [string, string][])),
    ['리스너', r.listener],
    ...(l4 ? [] : ([['규칙', r.route || '(일치하는 규칙 없음)']] as [string, string][])),
    ['풀', r.pool || '-'],
    ['백엔드', r.backend || '(정상 백엔드 없음)'],
    ['결과', l4 ? (r.error ? '실패' : '연결됨') : r.status ? String(r.status) : '-'],
    [l4 ? '연결 지연' : '지연', formatLatency(r.latencyMs)],
  ]
  return (
    <div className="req-detail-body">
      <dl>
        {items.map(([k, v]) => (
          <Fragment key={k}>
            <dt>{k}</dt>
            <dd className="mono">{v}</dd>
          </Fragment>
        ))}
      </dl>
      {r.error && (
        <div className="req-error">
          <span className="small muted">오류</span>
          <pre className="mono danger">{r.error}</pre>
        </div>
      )}
    </div>
  )
}
