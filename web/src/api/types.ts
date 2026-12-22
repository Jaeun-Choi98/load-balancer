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
  cluster: ClusterStatus
}

// 상대 노드와의 설정 동기화 상태 (HA + PEER_API 구성에서만 enabled)
export interface ClusterStatus {
  enabled: boolean
  peerApi: string
  reachable: boolean
  configInSync: boolean
  lastError: string
  checkedAt: string
}

// PUT /api/config 응답
export interface ConfigSaveResult {
  spec: LBSpec
  peer: PeerSync
}

export interface PeerSync {
  enabled: boolean
  synced: boolean
  error: string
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
  // 지난 1초 동안의 오류 요청 (최근 것부터 최대 50건, requests 와 겹칠 수 있음)
  errors: TrafficRequest[]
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
  id: number // 노드 프로세스 안에서 증가하는 번호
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
  // 그 노드 프로세스가 시작된 시각 (재시작이 끝났는지 확인할 때 사용)
  startedAt: string
}

// PUT /api/cluster/env 결과. 저장하지 않은 쪽은 없다
export interface EnvSaveResult {
  self?: EnvFile
  peer?: EnvFile
  // 이 노드는 저장했지만 상대 노드 저장에 실패한 이유
  peerError?: string
}

// common: 두 노드 공통 · node: 노드별 · fixed: 화면에서 바꿀 수 없음 (env.ini 직접 수정)
export type EnvScope = 'common' | 'node' | 'fixed'

export interface EnvSection {
  name: string
  keys: EnvKey[]
}

export interface EnvKey {
  key: string
  value: string
  comment: string
  scope?: EnvScope
}
