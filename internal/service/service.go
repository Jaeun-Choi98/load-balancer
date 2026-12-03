package service

import "load-balancer/internal/config"

// LBServiceInterface 는 관리 API(controller)가 사용하는 LB 서비스다.
type LBServiceInterface interface {
	GetSpec() *config.LBSpec
	UpdateSpec(spec *config.LBSpec) error
	Status() *LBStatus
	Close() error
}

// HAServiceInterface 는 LB 노드 이중화 상태를 제공한다.
type HAServiceInterface interface {
	Status() *HAStatus
}

// Picker 는 데이터 플레인이 요청마다 백엔드를 고를 때 사용한다.
// ok 가 false 면 사용할 수 있는 백엔드가 없다. 연결이 끝나면 done 을 호출한다.
type Picker interface {
	Pick(pool string) (addr string, done func(), ok bool)
}

// DataPlane 은 L4/L7 리스너 묶음이다. transport/proxy 가 구현한다.
// Active 노드에서만 Start 되고, Standby 로 바뀌거나 설정이 바뀌면 Stop 된다.
type DataPlane interface {
	Start(spec *config.LBSpec, picker Picker) error
	Stop()
}

type Role string

const (
	RoleStandby Role = "STANDBY"
	RoleActive  Role = "ACTIVE"
)

type LBStatus struct {
	Active         bool         `json:"active"`
	DataPlaneError string       `json:"dataPlaneError"`
	Pools          []PoolStatus `json:"pools"`
}

type PoolStatus struct {
	Name     string          `json:"name"`
	Backends []BackendStatus `json:"backends"`
}

type BackendStatus struct {
	Address     string `json:"address"`
	Healthy     bool   `json:"healthy"`
	ActiveConns int64  `json:"activeConns"`
	TotalConns  uint64 `json:"totalConns"`
	LastCheck   string `json:"lastCheck"`
	LastError   string `json:"lastError"`
}

type HAStatus struct {
	Enabled  bool       `json:"enabled"`
	NodeId   string     `json:"nodeId"`
	Role     Role       `json:"role"`
	Priority int        `json:"priority"`
	Preempt  bool       `json:"preempt"`
	VIP      string     `json:"vip"`
	Since    string     `json:"since"`
	Peer     PeerStatus `json:"peer"`
}

type PeerStatus struct {
	Address   string `json:"address"`
	Reachable bool   `json:"reachable"`
	NodeId    string `json:"nodeId"`
	Role      Role   `json:"role"`
	Priority  int    `json:"priority"`
	LastSeen  string `json:"lastSeen"`
}
