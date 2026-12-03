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
