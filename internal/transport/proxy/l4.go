package proxy

import (
	"context"
	"errors"
	"io"
	"net"
	"sync"
	"time"

	"load-balancer/internal/config"
	"load-balancer/internal/service"

	"github.com/Jaeun-Choi98/modules/logger"
)

// l4Server 는 TCP 연결을 그대로 백엔드로 중계한다.
type l4Server struct {
	name        string
	pool        string
	ln          net.Listener
	lb          service.Balancer
	dialTimeout time.Duration

	acceptDone chan struct{}
	wg         sync.WaitGroup // 처리 중인 연결

	mu    sync.Mutex
	conns map[net.Conn]struct{}
}

func newL4Server(ls config.ListenerSpec, ln net.Listener, lb service.Balancer, dialTimeout time.Duration) *l4Server {
	return &l4Server{
		name:        ls.Name,
		pool:        ls.Pool,
		ln:          ln,
		lb:          lb,
		dialTimeout: dialTimeout,
		acceptDone:  make(chan struct{}),
		conns:       make(map[net.Conn]struct{}),
	}
}

func (s *l4Server) serve() {
	defer close(s.acceptDone)
	for {
		c, err := s.ln.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			logger.Warnf("[Proxy][%s] accept error: %v", s.name, err)
			time.Sleep(50 * time.Millisecond)
			continue
		}
		s.wg.Add(1)
		go s.handle(c)
	}
}

func (s *l4Server) handle(client net.Conn) {
	defer s.wg.Done()
	s.track(client)
	defer s.untrack(client)

	// L4 는 연결 단위로 기록한다. 연결이 길 수 있으므로 백엔드 연결 결과가 나온 시점에 남긴다.
	rec := service.TrafficRecord{Time: time.Now(), Listener: s.name, Pool: s.pool, Client: hostOf(client.RemoteAddr().String())}

	addr, done, ok := s.lb.Pick(s.pool)
	if !ok {
		logger.Warnf("[Proxy][%s] no healthy backend in pool %q, close %s", s.name, s.pool, client.RemoteAddr())
		rec.Error = "no healthy backend"
		s.lb.Record(rec)
		return
	}
	defer done()
	rec.Backend = addr

	upstream, err := net.DialTimeout("tcp", addr, s.dialTimeout)
	rec.Duration = time.Since(rec.Time)
	if err != nil {
		logger.Warnf("[Proxy][%s] dial %s failed: %v", s.name, addr, err)
		rec.Error = err.Error()
		s.lb.Record(rec)
		return
	}
	s.lb.Record(rec)
	s.track(upstream)
	defer s.untrack(upstream)

	pipe(client, upstream)
}

// pipe 는 양방향으로 복사한다. 한쪽이 EOF 면 반대쪽에 FIN 만 보내(half-close) 남은 응답을 마저 받는다.
func pipe(a, b net.Conn) {
	var wg sync.WaitGroup
	cp := func(dst, src net.Conn) {
		defer wg.Done()
		// 필요시 타임아웃 살장, 데드락 방지
		// src.SetDeadline(time.Now().Add(10 * time.Second))
		io.Copy(dst, src)
		if tc, ok := dst.(*net.TCPConn); ok {
			tc.CloseWrite()
		} else {
			dst.Close()
		}
	}
	wg.Add(2)
	go cp(a, b)
	go cp(b, a)
	wg.Wait()
}

func (s *l4Server) track(c net.Conn) {
	s.mu.Lock()
	s.conns[c] = struct{}{}
	s.mu.Unlock()
}

func (s *l4Server) untrack(c net.Conn) {
	c.Close()
	s.mu.Lock()
	delete(s.conns, c)
	s.mu.Unlock()
}

func (s *l4Server) stop(ctx context.Context) {
	s.ln.Close()
	<-s.acceptDone

	drained := make(chan struct{})
	go func() {
		s.wg.Wait()
		close(drained)
	}()

	select {
	case <-drained:
	case <-ctx.Done():
		s.mu.Lock()
		n := len(s.conns)
		for c := range s.conns {
			c.Close()
		}
		s.mu.Unlock()
		logger.Warnf("[Proxy][%s] drain timeout, closed %d connections", s.name, n)
		<-drained
	}
	logger.Infof("[Proxy][%s] stopped", s.name)
}

// hostOf 는 "ip:port" 에서 ip 만 꺼낸다.
func hostOf(addr string) string {
	if h, _, err := net.SplitHostPort(addr); err == nil {
		return h
	}
	return addr
}
