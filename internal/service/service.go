package service

import (
	"time"

	"load-balancer/internal/config"
	"load-balancer/internal/event"
)

// LBServiceInterface 는 관리 API(controller)가 사용하는 LB 서비스다.
type LBServiceInterface interface {
	GetSpec() *config.LBSpec
	UpdateSpec(spec *config.LBSpec) error
	Status() *LBStatus
	RecentRequests() []event.TrafficRequest
	Close() error
}

// HAServiceInterface 는 LB 노드 이중화 상태를 제공한다.
type HAServiceInterface interface {
	Status() *HAStatus
}

// AuthServiceInterface 는 관리 GUI 로그인과 세션 토큰 검증을 담당한다.
type AuthServiceInterface interface {
	Login(id, password string) (token string, err error)
	Verify(token string) (id string, err error)
}

// EnvServiceInterface 는 env.ini 조회/저장과 재시작 요청을 담당한다.
// env.ini 는 기동 시에만 읽으므로 저장한 값은 Restart 후에 적용된다.
type EnvServiceInterface interface {
	Get() (*EnvFile, error)
	Update(sections []EnvSection) error
	Restart()
}

// Balancer 는 데이터 플레인이 요청마다 백엔드를 고르고, 처리 결과를 남길 때 사용한다.
// Pick 의 ok 가 false 면 사용할 수 있는 백엔드가 없다. 연결이 끝나면 done 을 호출한다.
type Balancer interface {
	Pick(pool string) (addr string, done func(), ok bool)
	Record(r TrafficRecord)
}

// TrafficRecord 는 L7 요청 하나, L4 연결 하나마다 남긴다. 트래픽 경로 시각화에 쓰인다.
type TrafficRecord struct {
	Time     time.Time
	Listener string
	Route    string // L7 에서 일치한 규칙(host+pathPrefix). L4 는 ""
	Pool     string // 일치한 규칙이 없으면 ""
	Backend  string // 고른 백엔드가 없으면 ""
	Client   string
	Method   string // 이하 L7 전용
	Host     string
	Path     string
	Status   int
	Error    string        // no route, no healthy backend, 백엔드 연결 실패 등
	Duration time.Duration // L7: 응답 완료까지, L4: 백엔드 연결까지
}

// DataPlane 은 L4/L7 리스너 묶음이다. transport/proxy 가 구현한다.
// Active 노드에서만 Start 되고, Standby 로 바뀌거나 설정이 바뀌면 Stop 된다.
type DataPlane interface {
	Start(spec *config.LBSpec, lb Balancer) error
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

// EnvFile 은 env.ini 의 섹션/키 목록이다. Comment 는 키 위에 적힌 설명이다.
type EnvFile struct {
	Sections []EnvSection `json:"sections"`
	// 기동 이후 env.ini 가 바뀌어 재시작해야 적용되는 값이 있는지
	RestartRequired bool `json:"restartRequired"`
}

type EnvSection struct {
	Name string   `json:"name"`
	Keys []EnvKey `json:"keys"`
}

type EnvKey struct {
	Key     string `json:"key"`
	Value   string `json:"value"`
	Comment string `json:"comment"`
}
