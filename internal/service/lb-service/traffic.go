package service

import (
	"sync"
	"time"

	"load-balancer/internal/event"
	"load-balancer/internal/service"

	"github.com/Jaeun-Choi98/modules/eventbus"
)

const (
	trafficInterval = time.Second
	recentMax       = 100 // GET /api/traffic 로 돌려주는 최근 요청 수
	tickRequestsMax = 20  // 1초 이벤트에 싣는 요청 수 (트래픽이 많을 때 SSE 가 커지지 않게)
)

type flowKey struct {
	listener, route, pool, backend string
}

type flowCount struct {
	count, errors int
}

// traffic 은 데이터 플레인의 TrafficRecord 를 1초 단위로 집계한다.
// 요청마다 이벤트를 보내지 않고 1초에 한 번 경로별 개수와 최근 요청 일부만 SSE 로 보낸다.
type traffic struct {
	mu     sync.Mutex
	flows  map[flowKey]*flowCount
	recent []event.TrafficRequest // 오래된 것부터, 최대 recentMax
	added  int                    // 마지막 tick 이후 추가된 요청 수
}

func newTraffic() *traffic {
	return &traffic{flows: map[flowKey]*flowCount{}}
}

func (t *traffic) record(r service.TrafficRecord) {
	req := event.TrafficRequest{
		Time:      r.Time.Format(time.DateTime),
		Listener:  r.Listener,
		Route:     r.Route,
		Pool:      r.Pool,
		Backend:   r.Backend,
		Client:    r.Client,
		Method:    r.Method,
		Host:      r.Host,
		Path:      r.Path,
		Status:    r.Status,
		Error:     r.Error,
		LatencyMs: float64(r.Duration.Microseconds()) / 1000,
	}
	failed := r.Error != "" || r.Status >= 500

	t.mu.Lock()
	defer t.mu.Unlock()
	k := flowKey{r.Listener, r.Route, r.Pool, r.Backend}
	fc := t.flows[k]
	if fc == nil {
		fc = &flowCount{}
		t.flows[k] = fc
	}
	fc.count++
	if failed {
		fc.errors++
	}
	if len(t.recent) == recentMax {
		copy(t.recent, t.recent[1:])
		t.recent = t.recent[:recentMax-1]
	}
	t.recent = append(t.recent, req)
	t.added++
}

// snapshot 은 지난 tick 이후의 집계를 꺼내고 초기화한다.
func (t *traffic) snapshot() *event.TrafficState {
	t.mu.Lock()
	defer t.mu.Unlock()
	st := &event.TrafficState{
		Time:     time.Now().Format(time.DateTime),
		Flows:    make([]event.TrafficFlow, 0, len(t.flows)),
		Requests: []event.TrafficRequest{},
	}
	for k, fc := range t.flows {
		st.Flows = append(st.Flows, event.TrafficFlow{
			Listener: k.listener, Route: k.route, Pool: k.pool, Backend: k.backend,
			Count: fc.count, Errors: fc.errors,
		})
	}
	n := min(t.added, tickRequestsMax, len(t.recent))
	for i := len(t.recent) - 1; i >= len(t.recent)-n; i-- {
		st.Requests = append(st.Requests, t.recent[i])
	}
	clear(t.flows)
	t.added = 0
	return st
}

// recentRequests 는 최근 요청을 최신 것부터 돌려준다.
func (t *traffic) recentRequests() []event.TrafficRequest {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make([]event.TrafficRequest, 0, len(t.recent))
	for i := len(t.recent) - 1; i >= 0; i-- {
		out = append(out, t.recent[i])
	}
	return out
}

// runTraffic 은 1초마다 집계와 백엔드 연결 수를 SSE 로 보낸다. stop 이 닫히면 끝난다.
func (s *LBService) runTraffic(stop <-chan struct{}) {
	ticker := time.NewTicker(trafficInterval)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
		}
		st := s.traffic.snapshot()
		st.Conns = []event.BackendConns{}
		for _, p := range *s.pools.Load() {
			for _, b := range p.backends {
				st.Conns = append(st.Conns, event.BackendConns{Pool: p.name, Address: b.addr, Active: b.active.Load()})
			}
		}
		eventbus.Publish(event.GetEventBus(), event.TopicSSE, event.NewSseEventTraffic(st))
	}
}
