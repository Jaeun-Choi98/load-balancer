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
	recentMax       = 500 // GET /api/traffic 로 돌려주는 최근 요청 수
	errorsMax       = 200 // 최근 오류 요청 수. 성공 요청이 많아도 밀려나지 않게 따로 보관한다
	tickRequestsMax = 20  // 1초 이벤트에 싣는 요청 수 (트래픽이 많을 때 SSE 가 커지지 않게)
	tickErrorsMax   = 50  // 1초 이벤트에 싣는 오류 요청 수
)

type flowKey struct {
	listener, route, pool, backend string
}

type flowCount struct {
	count, errors int
}

// ring 은 최근 n 개만 남기는 버퍼다.
type ring struct {
	buf   []event.TrafficRequest
	next  int // 다음에 쓸 위치
	full  bool
	added int // 마지막 tick 이후 추가된 수
}

func newRing(n int) *ring { return &ring{buf: make([]event.TrafficRequest, n)} }

func (r *ring) push(req event.TrafficRequest) {
	r.buf[r.next] = req
	r.next = (r.next + 1) % len(r.buf)
	if r.next == 0 {
		r.full = true
	}
	r.added++
}

func (r *ring) len() int {
	if r.full {
		return len(r.buf)
	}
	return r.next
}

// latest 는 최근 것부터 최대 n 개를 돌려준다.
func (r *ring) latest(n int) []event.TrafficRequest {
	n = min(n, r.len())
	out := make([]event.TrafficRequest, 0, n)
	for i := 1; i <= n; i++ {
		out = append(out, r.buf[(r.next-i+len(r.buf))%len(r.buf)])
	}
	return out
}

// sinceTick 은 마지막 tick 이후 추가된 것을 최근 것부터 최대 n 개 돌려주고 카운트를 초기화한다.
func (r *ring) sinceTick(n int) []event.TrafficRequest {
	out := r.latest(min(r.added, n))
	r.added = 0
	return out
}

// traffic 은 데이터 플레인의 TrafficRecord 를 1초 단위로 집계한다.
// 요청마다 이벤트를 보내지 않고 1초에 한 번 경로별 개수와 최근 요청 일부만 SSE 로 보낸다.
type traffic struct {
	mu     sync.Mutex
	seq    uint64
	flows  map[flowKey]*flowCount
	recent *ring
	errors *ring
}

func newTraffic() *traffic {
	return &traffic{flows: map[flowKey]*flowCount{}, recent: newRing(recentMax), errors: newRing(errorsMax)}
}

// isFailure 는 흐름도의 오류 수, 최근 오류 목록에 넣을 요청인지 판단한다 (연결/프록시 실패, 5xx)
func isFailure(r service.TrafficRecord) bool { return r.Error != "" || r.Status >= 500 }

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
	failed := isFailure(r)

	t.mu.Lock()
	defer t.mu.Unlock()
	t.seq++
	req.ID = t.seq
	k := flowKey{r.Listener, r.Route, r.Pool, r.Backend}
	fc := t.flows[k]
	if fc == nil {
		fc = &flowCount{}
		t.flows[k] = fc
	}
	fc.count++
	t.recent.push(req)
	if failed {
		fc.errors++
		t.errors.push(req)
	}
}

// snapshot 은 지난 tick 이후의 집계를 꺼내고 초기화한다.
func (t *traffic) snapshot() *event.TrafficState {
	t.mu.Lock()
	defer t.mu.Unlock()
	st := &event.TrafficState{
		Time:     time.Now().Format(time.DateTime),
		Flows:    make([]event.TrafficFlow, 0, len(t.flows)),
		Requests: t.recent.sinceTick(tickRequestsMax),
		Errors:   t.errors.sinceTick(tickErrorsMax),
	}
	for k, fc := range t.flows {
		st.Flows = append(st.Flows, event.TrafficFlow{
			Listener: k.listener, Route: k.route, Pool: k.pool, Backend: k.backend,
			Count: fc.count, Errors: fc.errors,
		})
	}
	clear(t.flows)
	return st
}

// recentRequests 는 최근 요청과 최근 오류를 최신 것부터 돌려준다.
func (t *traffic) recentRequests() (requests, errors []event.TrafficRequest) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.recent.latest(recentMax), t.errors.latest(errorsMax)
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
