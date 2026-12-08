// 백엔드 응답 JSON 필드명 그대로 (internal/config/lb_config.go, internal/service/service.go, internal/event/sse.go)

export interface BaseResponse<T> {
  result: number
  data: T
}

// ---- lb.json ----
export interface LBSpec {
  pools: PoolSpec[]
  listeners: ListenerSpec[]
}

export interface PoolSpec {
  name: string
  healthCheck: HealthCheckSpec
  backends: BackendSpec[]
  tls?: BackendTLSSpec // 있으면 백엔드로 HTTPS (L7 중계, HTTP 헬스체크)
}

// 백엔드 인증서 검증 방법. caFile 이 없으면 시스템 CA 로 검증한다.
export interface BackendTLSSpec {
  caFile?: string
  serverName?: string // 비우면 백엔드 주소의 host
  insecureSkipVerify?: boolean
}

export interface BackendSpec {
  address: string
}

export type CheckType = 'tcp' | 'http'

export interface HealthCheckSpec {
  type: CheckType
  path: string
  intervalMs: number
  timeoutMs: number
  fall: number
  rise: number
}

export type ListenerMode = 'l4' | 'l7'

export interface ListenerSpec {
  name: string
  mode: ListenerMode
  address: string
  pool: string // l4 전용
  tls?: TLSSpec
  routes?: RouteSpec[] // l7 전용
}

export interface TLSSpec {
  certFile: string
  keyFile: string
}

export interface RouteSpec {
  host: string
  pathPrefix: string
  pool: string
}

// ---- 상태 (GET /api/status) ----
export type Role = 'ACTIVE' | 'STANDBY' | ''

export interface Status {
  ha: HAStatus
  lb: LBStatus
}

export interface HAStatus {
  enabled: boolean
  nodeId: string
  role: Role
  priority: number
  preempt: boolean
  vip: string
  since: string
  peer: PeerStatus
}

export interface PeerStatus {
  address: string
  reachable: boolean
  nodeId: string
  role: Role
  priority: number
  lastSeen: string
}

export interface LBStatus {
  active: boolean
  dataPlaneError: string
  pools: PoolStatus[]
}

export interface PoolStatus {
  name: string
  backends: BackendStatus[]
}

export interface BackendStatus {
  address: string
  healthy: boolean
  activeConns: number
  totalConns: number
  lastCheck: string
  lastError: string
}

// ---- 트래픽 (GET /api/traffic, SSE "traffic") ----
export interface TrafficState {
  time: string
  flows: TrafficFlow[]
  conns: BackendConns[]
  requests: TrafficRequest[]
}

export interface TrafficFlow {
  listener: string
  route: string
  pool: string
  backend: string
  count: number
  errors: number
}

export interface BackendConns {
  pool: string
  address: string
  active: number
}

export interface TrafficRequest {
  time: string
  listener: string
  route: string
  pool: string
  backend: string
  client: string
  method: string
  host: string
  path: string
  status: number
  error: string
  latencyMs: number
}

// ---- env.ini (GET/PUT /api/env) ----
export interface EnvFile {
  sections: EnvSection[]
  restartRequired: boolean
}

export interface EnvSection {
  name: string
  keys: EnvKey[]
}

export interface EnvKey {
  key: string
  value: string
  comment: string
}
