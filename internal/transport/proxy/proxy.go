package proxy

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"sync"
	"time"

	"load-balancer/internal/config"
	"load-balancer/internal/service"

	"github.com/Jaeun-Choi98/modules/logger"
)

// Manager 는 lb.json 의 리스너들을 띄우고 내린다. service.DataPlane 구현체.
type Manager struct {
	dialTimeout  time.Duration
	drainTimeout time.Duration

	mu      sync.Mutex
	servers []server
}

type server interface {
	serve()
	// stop 은 새 연결을 받지 않고, ctx 가 끝날 때까지 기존 연결을 기다린 뒤 남은 연결을 끊는다.
	stop(ctx context.Context)
}

func NewManager(cfg *config.Configuration) *Manager {
	return &Manager{
		dialTimeout:  cfg.DialTimeout,
		drainTimeout: cfg.DrainTimeout,
	}
}

// Start 는 모든 리스너를 bind 한 뒤에 서비스를 시작한다. 하나라도 실패하면 모두 닫고 에러를 돌려준다.
func (m *Manager) Start(spec *config.LBSpec, lb service.Balancer) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	var lns []net.Listener
	closeAll := func() {
		for _, ln := range lns {
			ln.Close()
		}
	}

	// 풀별 백엔드 HTTPS 설정 (L7 리스너가 공유)
	backendTLS := map[string]*tls.Config{}
	for _, ps := range spec.Pools {
		if ps.TLS == nil {
			continue
		}
		cfg, err := ps.TLS.ClientConfig()
		if err != nil {
			return fmt.Errorf("pool %q: backend tls: %w", ps.Name, err)
		}
		backendTLS[ps.Name] = cfg
	}

	servers := make([]server, 0, len(spec.Listeners))
	for _, ls := range spec.Listeners {
		ln, err := net.Listen("tcp", ls.Address)
		if err != nil {
			closeAll()
			return fmt.Errorf("listener %q: %w", ls.Name, err)
		}
		lns = append(lns, ln)

		switch ls.Mode {
		case config.ModeL4:
			servers = append(servers, newL4Server(ls, ln, lb, m.dialTimeout))
		case config.ModeL7:
			if ls.TLS != nil {
				cert, err := tls.LoadX509KeyPair(ls.TLS.CertFile, ls.TLS.KeyFile)
				if err != nil {
					closeAll()
					return fmt.Errorf("listener %q: load tls cert: %w", ls.Name, err)
				}
				ln = tls.NewListener(ln, &tls.Config{
					Certificates: []tls.Certificate{cert},
					MinVersion:   tls.VersionTLS12,
				})
			}
			servers = append(servers, newL7Server(ls, ln, lb, m.dialTimeout, backendTLS))
		}
		logger.Infof("[Proxy] listen %s %s (%s)", ls.Mode, ls.Address, ls.Name)
	}

	for _, s := range servers {
		go s.serve()
	}
	m.servers = servers
	return nil
}

// Stop 은 모든 리스너를 동시에 내린다. 최대 drainTimeout 동안 기존 연결이 끝나길 기다린다.
func (m *Manager) Stop() {
	m.mu.Lock()
	defer m.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), m.drainTimeout)
	defer cancel()

	var wg sync.WaitGroup
	for _, s := range m.servers {
		wg.Add(1)
		go func(s server) {
			defer wg.Done()
			s.stop(ctx)
		}(s)
	}
	wg.Wait()
	m.servers = nil
}
