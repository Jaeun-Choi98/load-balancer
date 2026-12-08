package event

import (
	"github.com/Jaeun-Choi98/modules/eventbus"
)

var eb *eventbus.EventBus

func SetEventBus(e *eventbus.EventBus) {
	eb = e
}

func GetEventBus() *eventbus.EventBus {
	return eb
}

// TopicSSE 로 발행한 이벤트는 /sse/connect 로 연결된 모든 클라이언트에 전달된다.
const TopicSSE = "sse.event"

// TopicRestart 로 발행하면 app 이 정리 후 env.ini 를 다시 읽어 재시작한다. (GUI 재시작 버튼)
const TopicRestart = "app.restart"

type RestartRequest struct{}

type SseEvent struct {
	Event string
	Data  any
}
