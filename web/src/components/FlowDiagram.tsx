import { useMemo, type KeyboardEvent } from 'react'
import type { LBSpec, Status, TrafficFlow, TrafficRequest, TrafficState } from '../api/types'
import { entryAddress, formatNumber, routeKey } from '../utils/format'
import './FlowDiagram.css'

/**
 * 트래픽 흐름도: VIP:포트(리스너) → 규칙(L7) → 풀 → 백엔드
 * 선 굵기는 지난 1초 동안의 요청 수(L4 는 새 연결 수)다.
 * highlight 가 있으면 그 요청이 지나간 경로를 진하게 표시한다.
 * 리스너/풀/백엔드를 누르면 onFilter 로 알린다 (최근 요청 목록 필터). 같은 것을 다시 누르면 해제한다.
 */

const COL_X = [16, 266, 516, 746] // 리스너, 규칙, 풀, 백엔드
const NODE_W = [210, 210, 190, 220]
const NODE_H = 46
const ROW = 58 // 행 간격
const GROUP_GAP = 14 // 리스너/풀 묶음 사이 간격
const PAD = 16
const WIDTH = COL_X[3] + NODE_W[3] + PAD

// FlowFilter 는 흐름도에서 고른 노드다. 빈 값은 조건 없음
export interface FlowFilter {
  listener: string
  pool: string
  backend: string
}

export const emptyFlowFilter: FlowFilter = { listener: '', pool: '', backend: '' }

interface Props {
  spec: LBSpec
  status: Status | null
  traffic: TrafficState | null
  highlight: TrafficRequest | null
  filter: FlowFilter
  onFilter: (f: FlowFilter) => void
}

// 노드를 눌렀을 때의 필터 (규칙 노드는 필터 대상이 아니다)
function filterOf(n: DiagramNode): FlowFilter | null {
  const key = n.id.slice(2)
  switch (n.kind) {
    case 'listener':
      return { ...emptyFlowFilter, listener: key }
    case 'pool':
      return { ...emptyFlowFilter, pool: key }
    case 'backend': {
      const i = key.indexOf('|')
      return { ...emptyFlowFilter, pool: key.slice(0, i), backend: key.slice(i + 1) }
    }
    default:
      return null
  }
}

const sameFilter = (a: FlowFilter, b: FlowFilter) => a.listener === b.listener && a.pool === b.pool && a.backend === b.backend

type NodeKind = 'listener' | 'route' | 'pool' | 'backend'

interface DiagramNode {
  id: string
  kind: NodeKind
  x: number
  y: number // 중심
  w: number
  title: string
  sub: string
  subTone?: 'muted' | 'danger' | 'ok'
  dot?: 'ok' | 'danger'
  dim?: boolean
  badge?: string // 실패 표시 (규칙 없음, 정상 백엔드 없음)
}

interface DiagramEdge {
  id: string
  from: DiagramNode
  to: DiagramNode
  count: number
}

const sum = (flows: TrafficFlow[], pred: (f: TrafficFlow) => boolean) =>
  flows.reduce((acc, f) => (pred(f) ? acc + f.count : acc), 0)

const rate = (n: number) => `${formatNumber(n)}/s`

// 글자 수로 자른다 (SVG text 는 말줄임을 지원하지 않는다). 전체 값은 <title> 로 보여준다
const clip = (s: string, max: number) => (s.length > max ? s.slice(0, max - 1) + '…' : s)

export function FlowDiagram({ spec, status, traffic, highlight, filter, onFilter }: Props) {
  const { nodes, edges, height } = useMemo(() => layout(spec, status, traffic), [spec, status, traffic])

  const onPath = useMemo(() => (highlight ? pathIds(highlight) : null), [highlight])
  const maxCount = Math.max(1, ...edges.map((e) => e.count))

  return (
    <div className="flow-scroll">
      <svg
        className="flow"
        viewBox={`0 0 ${WIDTH} ${height}`}
        width={WIDTH}
        height={height}
        role="img"
        aria-label="트래픽 흐름도"
      >
        {['VIP:포트 (리스너)', '규칙 (L7)', '풀', '백엔드'].map((h, i) => (
          <text key={h} className="flow-col" x={COL_X[i]} y={PAD + 4}>
            {h}
          </text>
        ))}

        {edges.map((e) => {
          const active = e.count > 0
          const hl = onPath?.has(e.id) ?? false
          const w = active ? 2 + 8 * Math.sqrt(e.count / maxCount) : 1.5
          const x1 = e.from.x + e.from.w
          const x2 = e.to.x
          const dx = (x2 - x1) / 2
          return (
            <path
              key={e.id}
              className={`flow-edge${active ? ' is-active' : ''}${hl ? ' is-hl' : ''}${onPath && !hl ? ' is-faded' : ''}`}
              d={`M${x1},${e.from.y} C${x1 + dx},${e.from.y} ${x2 - dx},${e.to.y} ${x2},${e.to.y}`}
              strokeWidth={hl ? Math.max(w, 3) : w}
            />
          )
        })}

        {nodes.map((n) => {
          const hl = onPath?.has(n.id) ?? false
          const top = n.y - NODE_H / 2
          const textX = n.x + (n.dot ? 24 : 12)
          const f = filterOf(n)
          const selected = f !== null && sameFilter(f, filter)
          const pick = () => f && onFilter(selected ? emptyFlowFilter : f)
          return (
            <g
              key={n.id}
              className={`flow-node kind-${n.kind}${n.dim ? ' is-dim' : ''}${hl ? ' is-hl' : ''}${onPath && !hl ? ' is-faded' : ''}${f ? ' is-pickable' : ''}${selected ? ' is-selected' : ''}`}
              {...(f
                ? {
                    role: 'button',
                    tabIndex: 0,
                    'aria-pressed': selected,
                    'aria-label': `${n.title} 요청만 보기`,
                    onClick: pick,
                    onKeyDown: (e: KeyboardEvent) => {
                      if (e.key === 'Enter' || e.key === ' ') {
                        e.preventDefault()
                        pick()
                      }
                    },
                  }
                : {})}
            >
              <title>{`${n.title}\n${n.sub}${n.badge ? `\n${n.badge}` : ''}${f ? `\n누르면 최근 요청을 이 ${n.kind === 'listener' ? '리스너' : n.kind === 'pool' ? '풀' : '백엔드'}로 거릅니다` : ''}`}</title>
              <rect x={n.x} y={top} width={n.w} height={NODE_H} rx={6} />
              {n.dot && <circle className={`flow-dot ${n.dot}`} cx={n.x + 13} cy={top + 16} r={4} />}
              <text className="flow-title" x={textX} y={top + 20}>
                {clip(n.title, n.kind === 'pool' ? 22 : 26)}
              </text>
              <text className={`flow-sub tone-${n.subTone ?? 'muted'}`} x={textX} y={top + 37}>
                {clip(n.sub, 30)}
              </text>
              {n.badge && (
                <text className="flow-badge" x={n.x} y={top + NODE_H + 13}>
                  {n.badge}
                </text>
              )}
            </g>
          )
        })}
      </svg>
    </div>
  )
}

// pathIds 는 요청 하나가 지나간 노드/선의 id 를 돌려준다.
function pathIds(r: TrafficRequest): Set<string> {
  const ids = new Set<string>([`l:${r.listener}`])
  if (r.route !== '') {
    ids.add(`r:${r.listener}|${r.route}`)
    ids.add(`e:l:${r.listener}>r:${r.listener}|${r.route}`)
  }
  if (r.pool !== '') {
    ids.add(`p:${r.pool}`)
    ids.add(r.route !== '' ? `e:r:${r.listener}|${r.route}>p:${r.pool}` : `e:l:${r.listener}>p:${r.pool}`)
  }
  if (r.backend !== '') {
    ids.add(`b:${r.pool}|${r.backend}`)
    ids.add(`e:p:${r.pool}>b:${r.pool}|${r.backend}`)
  }
  return ids
}

function layout(spec: LBSpec, status: Status | null, traffic: TrafficState | null) {
  const flows = traffic?.flows ?? []
  const vip = status?.ha.vip ?? ''
  const poolStatus = new Map((status?.lb.pools ?? []).map((p) => [p.name, p]))
  const conns = new Map((traffic?.conns ?? []).map((c) => [`${c.pool}|${c.address}`, c.active]))

  // ---- 왼쪽: 리스너, 규칙 ----
  const leftNodes: DiagramNode[] = []
  const leftEdges: { from: string; to: string; count: number }[] = []
  let y = 0
  for (const ls of spec.listeners) {
    const routes = ls.mode === 'l7' ? (ls.routes ?? []) : []
    const rows = Math.max(1, routes.length)
    const total = sum(flows, (f) => f.listener === ls.name)
    const noRoute = sum(flows, (f) => f.listener === ls.name && f.pool === '')

    leftNodes.push({
      id: `l:${ls.name}`,
      kind: 'listener',
      x: COL_X[0],
      y: y + ((rows - 1) * ROW) / 2,
      w: NODE_W[0],
      title: entryAddress(ls.address, vip),
      sub: `${ls.name} · ${ls.mode.toUpperCase()}${ls.tls ? ' TLS' : ''} · ${rate(total)}`,
      badge: noRoute > 0 ? `규칙 없음 ${rate(noRoute)}` : undefined,
    })

    if (ls.mode === 'l4') {
      leftEdges.push({ from: `l:${ls.name}`, to: `p:${ls.pool}`, count: total })
    }
    routes.forEach((rt, i) => {
      const key = routeKey(rt.host, rt.pathPrefix)
      const id = `r:${ls.name}|${key}`
      const count = sum(flows, (f) => f.listener === ls.name && f.route === key)
      leftNodes.push({
        id,
        kind: 'route',
        x: COL_X[1],
        y: y + i * ROW,
        w: NODE_W[1],
        title: key,
        sub: `→ ${rt.pool} · ${rate(count)}`,
      })
      leftEdges.push({ from: `l:${ls.name}`, to: id, count })
      leftEdges.push({ from: id, to: `p:${rt.pool}`, count })
    })
    y += rows * ROW + GROUP_GAP
  }
  const leftHeight = Math.max(0, y - GROUP_GAP - ROW + NODE_H)

  // ---- 오른쪽: 풀, 백엔드 ----
  const used = new Set<string>()
  for (const ls of spec.listeners) {
    if (ls.mode === 'l4') used.add(ls.pool)
    for (const rt of ls.routes ?? []) used.add(rt.pool)
  }
  const rightNodes: DiagramNode[] = []
  const rightEdges: { from: string; to: string; count: number }[] = []
  y = 0
  for (const p of spec.pools) {
    const rows = Math.max(1, p.backends.length)
    const st = poolStatus.get(p.name)
    const healthy = st?.backends.filter((b) => b.healthy).length ?? 0
    const total = sum(flows, (f) => f.pool === p.name)
    const noBackend = sum(flows, (f) => f.pool === p.name && f.backend === '')

    rightNodes.push({
      id: `p:${p.name}`,
      kind: 'pool',
      x: COL_X[2],
      y: y + ((rows - 1) * ROW) / 2,
      w: NODE_W[2],
      title: p.name,
      sub: `정상 ${healthy}/${p.backends.length} · ${rate(total)}`,
      subTone: st && healthy === 0 ? 'danger' : 'muted',
      dim: !used.has(p.name),
      badge: noBackend > 0 ? `정상 백엔드 없음 ${rate(noBackend)}` : undefined,
    })

    p.backends.forEach((b, i) => {
      const bs = st?.backends.find((x) => x.address === b.address)
      const id = `b:${p.name}|${b.address}`
      const count = sum(flows, (f) => f.pool === p.name && f.backend === b.address)
      const errors = flows.reduce((acc, f) => (f.pool === p.name && f.backend === b.address ? acc + f.errors : acc), 0)
      const active = conns.get(`${p.name}|${b.address}`) ?? bs?.activeConns ?? 0
      const down = bs !== undefined && !bs.healthy
      rightNodes.push({
        id,
        kind: 'backend',
        x: COL_X[3],
        y: y + i * ROW,
        w: NODE_W[3],
        title: b.address,
        sub: down
          ? `down${bs.lastError ? ` · ${bs.lastError}` : ''}`
          : `${rate(count)} · 연결 ${formatNumber(active)}${errors > 0 ? ` · 오류 ${formatNumber(errors)}` : ''}`,
        subTone: down || errors > 0 ? 'danger' : 'muted',
        dot: bs === undefined ? undefined : bs.healthy ? 'ok' : 'danger',
        dim: !used.has(p.name),
      })
      rightEdges.push({ from: `p:${p.name}`, to: id, count })
    })
    y += rows * ROW + GROUP_GAP
  }
  const rightHeight = Math.max(0, y - GROUP_GAP - ROW + NODE_H)

  // 두 쪽 높이가 다르면 짧은 쪽을 가운데로 맞춘다
  const inner = Math.max(leftHeight, rightHeight, NODE_H)
  const top = PAD + 28 + NODE_H / 2
  const leftOff = top + (inner - leftHeight) / 2
  const rightOff = top + (inner - rightHeight) / 2
  for (const n of leftNodes) n.y += leftOff
  for (const n of rightNodes) n.y += rightOff

  const byId = new Map([...leftNodes, ...rightNodes].map((n) => [n.id, n]))
  const edges: DiagramEdge[] = []
  for (const e of [...leftEdges, ...rightEdges]) {
    const from = byId.get(e.from)
    const to = byId.get(e.to)
    if (from && to) edges.push({ id: `e:${e.from}>${e.to}`, from, to, count: e.count })
  }

  return { nodes: [...leftNodes, ...rightNodes], edges, height: top - NODE_H / 2 + inner + PAD + 14 }
}
