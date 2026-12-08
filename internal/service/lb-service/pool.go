package service

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"load-balancer/internal/config"
	"load-balancer/internal/event"
	"load-balancer/internal/service"

	"github.com/Jaeun-Choi98/modules/eventbus"
	"github.com/Jaeun-Choi98/modules/logger"
)

type backend struct {
	addr    string
	healthy atomic.Bool
	active  atomic.Int64
	total   atomic.Uint64

	mu        sync.Mutex
	checked   bool // 첫 검사 결과는 rise/fall 없이 바로 반영한다
	okCnt     int
	failCnt   int
	lastCheck time.Time
	lastErr   string
}

type pool struct {
	name     string
	hc       config.HealthCheckSpec
	backends []*backend
	rr       atomic.Uint64

	client *http.Client
	scheme string // http 헬스체크 요청 scheme (풀에 tls 가 있으면 https)
	tlsErr error  // tls 설정을 읽지 못하면 검사마다 이 오류로 실패시킨다
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

// newPool 은 old 에 같은 주소의 백엔드가 있으면 헬스 상태를 이어받는다.
// 설정 변경 직후 첫 검사가 끝나기 전까지 정상 백엔드가 down 으로 보이는 것을 막기 위해서다.
func newPool(spec config.PoolSpec, old *pool) *pool {
	tr := &http.Transport{DisableKeepAlives: true}
	p := &pool{
		name:   spec.Name,
		hc:     spec.HealthCheck,
		scheme: "http",
		client: &http.Client{
			Timeout:   time.Duration(spec.HealthCheck.TimeoutMs) * time.Millisecond,
			Transport: tr,
			// 리다이렉트는 따라가지 않고 3xx 를 그대로 정상으로 본다
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
	if spec.TLS != nil {
		p.scheme = "https"
		tr.TLSClientConfig, p.tlsErr = spec.TLS.ClientConfig()
		if p.tlsErr != nil {
			p.tlsErr = fmt.Errorf("backend tls: %w", p.tlsErr)
		}
	}
	for _, bs := range spec.Backends {
		b := &backend{addr: bs.Address}
		if prev := old.find(bs.Address); prev != nil {
			prev.mu.Lock()
			b.checked, b.lastCheck, b.lastErr = prev.checked, prev.lastCheck, prev.lastErr
			prev.mu.Unlock()
			b.healthy.Store(prev.healthy.Load())
		}
		p.backends = append(p.backends, b)
	}
	return p
}

func (p *pool) find(addr string) *backend {
	if p == nil {
		return nil
	}
	for _, b := range p.backends {
		if b.addr == addr {
			return b
		}
	}
	return nil
}

// pick 은 정상 백엔드 사이에서 라운드로빈으로 고른다.
// (전체 목록에서 down 을 건너뛰면 down 바로 다음 백엔드에 요청이 몰린다)
func (p *pool) pick() (*backend, bool) {
	healthy := make([]*backend, 0, len(p.backends))
	for _, b := range p.backends {
		if b.healthy.Load() {
			healthy = append(healthy, b)
		}
	}
	if len(healthy) == 0 {
		return nil, false
	}
	return healthy[(p.rr.Add(1)-1)%uint64(len(healthy))], true
}

// startHealthCheck 는 IntervalMs 마다 모든 백엔드를 동시에 검사(check)하고
// 결과를 반영(updateHealth)한다. 첫 검사는 즉시 실행한다.
func (p *pool) startHealthCheck() {
	ctx, cancel := context.WithCancel(context.Background())
	p.cancel = cancel
	p.wg.Add(1)
	go func() {
		defer p.wg.Done()
		ticker := time.NewTicker(time.Duration(p.hc.IntervalMs) * time.Millisecond)
		defer ticker.Stop()
		for {
			var wg sync.WaitGroup
			for _, b := range p.backends {
				wg.Add(1)
				go func(b *backend) {
					defer wg.Done()
					err := p.check(ctx, b.addr)
					if ctx.Err() == nil { // 중지 중에 끝난 검사는 반영하지 않는다
						p.updateHealth(b, err)
					}
				}(b)
			}
			wg.Wait()

			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
}

func (p *pool) stopHealthCheck() {
	if p.cancel != nil {
		p.cancel()
	}
	p.wg.Wait()
	p.client.CloseIdleConnections()
}

func (p *pool) check(ctx context.Context, addr string) error {
	timeout := time.Duration(p.hc.TimeoutMs) * time.Millisecond
	if p.hc.Type == config.CheckHTTP {
		if p.tlsErr != nil {
			return p.tlsErr
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.scheme+"://"+addr+p.hc.Path, nil)
		if err != nil {
			return err
		}
		resp, err := p.client.Do(req)
		if err != nil {
			return err
		}
		resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 400 {
			return fmt.Errorf("unexpected status %d", resp.StatusCode)
		}
		return nil
	}
	d := net.Dialer{Timeout: timeout}
	conn, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return err
	}
	return conn.Close()
}

// updateHealth 는 검사 결과를 rise/fall 기준으로 반영하고, 상태가 바뀌면 로그와 SSE 이벤트를 남긴다.
func (p *pool) updateHealth(b *backend, err error) {
	b.mu.Lock()
	b.lastCheck = time.Now()
	b.lastErr = ""
	if err != nil {
		b.lastErr = err.Error()
	}

	was := b.healthy.Load()
	now := was
	first := !b.checked
	switch {
	case first:
		b.checked = true
		now = err == nil
	case err == nil:
		b.failCnt = 0
		b.okCnt++
		if !was && b.okCnt >= p.hc.Rise {
			now = true
		}
	default:
		b.okCnt = 0
		b.failCnt++
		if was && b.failCnt >= p.hc.Fall {
			now = false
		}
	}
	b.healthy.Store(now)
	lastErr := b.lastErr
	b.mu.Unlock()

	// 첫 검사 결과는 상태가 같아도(down→down) 알린다
	if now == was && !first {
		return
	}
	if now {
		logger.Infof("[LB] backend up: pool=%s addr=%s", p.name, b.addr)
	} else {
		logger.Warnf("[LB] backend down: pool=%s addr=%s err=%s", p.name, b.addr, lastErr)
	}
	eventbus.Publish(event.GetEventBus(), event.TopicSSE, event.NewSseEventBackend(&event.BackendState{
		Pool:    p.name,
		Address: b.addr,
		Healthy: now,
		Error:   lastErr,
		Time:    time.Now().Format(time.DateTime),
	}))
}

func (p *pool) status() service.PoolStatus {
	ps := service.PoolStatus{Name: p.name, Backends: make([]service.BackendStatus, 0, len(p.backends))}
	for _, b := range p.backends {
		b.mu.Lock()
		bs := service.BackendStatus{
			Address:     b.addr,
			Healthy:     b.healthy.Load(),
			ActiveConns: b.active.Load(),
			TotalConns:  b.total.Load(),
			LastError:   b.lastErr,
		}
		if !b.lastCheck.IsZero() {
			bs.LastCheck = b.lastCheck.Format(time.DateTime)
		}
		b.mu.Unlock()
		ps.Backends = append(ps.Backends, bs)
	}
	return ps
}
