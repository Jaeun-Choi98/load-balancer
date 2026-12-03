package controller

import (
	"encoding/json"

	"load-balancer/internal/event"
	"load-balancer/internal/transport/http-rest/http-utils/httperr"
	"load-balancer/internal/transport/http-rest/response"

	"github.com/Jaeun-Choi98/modules/eventbus"
	"github.com/Jaeun-Choi98/modules/logger"
	"github.com/Jaeun-Choi98/modules/sse"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type CustomSSEMsg struct {
	Type    string
	Payload any
}

func (m *CustomSSEMsg) GetEvent() any {
	return m.Type
}

func (m *CustomSSEMsg) GetData() any {
	return m.Payload
}

func (m *CustomSSEMsg) GetId() any {
	return nil
}

func (m *CustomSSEMsg) GetRetry() any {
	return nil
}

// HandleSSEConnect 는 event.TopicSSE 로 발행된 이벤트(ha, backend)를 클라이언트에 전달한다.
func (ctl *Controller) HandleSSEConnect(ctx *gin.Context) {
	clientId := uuid.New().ID()
	userId := clientId

	client, err := sse.NewSSEClient[uint32, uint32](clientId, userId, ctx)
	if err != nil {
		ctx.Error(httperr.INNER_ERROR.Add(err, response.FAIL))
		return
	}

	session := ctl.SseManager.GetSessionByUserId(userId)
	if session == nil {
		session = ctl.SseManager.NewSession(userId)
	}
	session.AddClient(clientId, client)

	client.SendMessage(&CustomSSEMsg{
		Type:    "connect",
		Payload: map[string]any{"message": "Connected successfully", "client_id": clientId},
	})

	unsubscribe := eventbus.Subscribe(event.GetEventBus(), event.TopicSSE,
		func(se *event.SseEvent) (any, error) {
			msg := &CustomSSEMsg{Type: se.Event, Payload: se.Data}
			if b, err := json.Marshal(se.Data); err == nil {
				msg.Payload = string(b)
			} else {
				logger.Infoln("[SSE] failed to serialize event payload to json")
			}
			if err := client.SendMessage(msg); err != nil {
				session.RemoveClient(clientId)
				return nil, err
			}
			return nil, nil
		})

	go func() {
		<-client.Ctx.Done()
		session.RemoveClient(clientId)
		unsubscribe()
		if session.Count() == 0 {
			ctl.SseManager.RemoveSession(userId)
		}
	}()

	// 클라이언트가 연결을 끊을 때까지 연결 유지
	<-client.Ctx.Done()
}
