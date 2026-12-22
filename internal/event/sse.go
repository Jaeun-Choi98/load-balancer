package event

// HAState 는 HA 역할이 바뀔 때 SSE 로 전달된다. (event: "ha")
type HAState struct {
	NodeId string `json:"nodeId"`
	Role   string `json:"role"`
	Reason string `json:"reason"`
	Time   string `json:"time"`
}

func NewSseEventHA(s *HAState) *SseEvent {
	return &SseEvent{Event: "ha", Data: s}
}

// BackendState 는 백엔드 헬스 상태가 바뀔 때 SSE 로 전달된다. (event: "backend")
type BackendState struct {
	Pool    string `json:"pool"`
	Address string `json:"address"`
	Healthy bool   `json:"healthy"`
	Error   string `json:"error"`
	Time    string `json:"time"`
}

func NewSseEventBackend(s *BackendState) *SseEvent {
	return &SseEvent{Event: "backend", Data: s}
}

// TrafficState 는 1초마다 SSE 로 전달된다. (event: "traffic")
type TrafficState struct {
	Time     string           `json:"time"`
	Flows    []TrafficFlow    `json:"flows"`    // 지난 1초 동안 경로별 요청(L4 는 연결) 수
	Conns    []BackendConns   `json:"conns"`    // 백엔드별 현재 연결 수
	Requests []TrafficRequest `json:"requests"` // 지난 1초 동안의 요청 (최근 것부터 최대 20건)
	Errors   []TrafficRequest `json:"errors"`   // 지난 1초 동안의 오류 요청 (최근 것부터 최대 50건). Requests 와 겹칠 수 있다
}

// TrafficFlow 는 리스너 → 규칙 → 풀 → 백엔드 경로 하나의 집계다.
// 규칙이 없거나(Pool "") 정상 백엔드가 없으면(Backend "") 그 단계까지만 채워진다.
type TrafficFlow struct {
	Listener string `json:"listener"`
	Route    string `json:"route"`
	Pool     string `json:"pool"`
	Backend  string `json:"backend"`
	Count    int    `json:"count"`
	Errors   int    `json:"errors"` // 실패 또는 5xx 응답
}

type BackendConns struct {
	Pool    string `json:"pool"`
	Address string `json:"address"`
	Active  int64  `json:"active"`
}

type TrafficRequest struct {
	ID        uint64  `json:"id"` // 프로세스 안에서 증가하는 번호 (화면에서 목록 key, 중복 제거에 사용)
	Time      string  `json:"time"`
	Listener  string  `json:"listener"`
	Route     string  `json:"route"`
	Pool      string  `json:"pool"`
	Backend   string  `json:"backend"`
	Client    string  `json:"client"`
	Method    string  `json:"method"`
	Host      string  `json:"host"`
	Path      string  `json:"path"`
	Status    int     `json:"status"`
	Error     string  `json:"error"`
	LatencyMs float64 `json:"latencyMs"`
}

func NewSseEventTraffic(s *TrafficState) *SseEvent {
	return &SseEvent{Event: "traffic", Data: s}
}
