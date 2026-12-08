package proxy

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"time"

	"load-balancer/internal/config"
	"load-balancer/internal/service"

	"github.com/Jaeun-Choi98/modules/logger"
)

// recordKey 로 요청 context 에 *service.TrafficRecord 를 넣어 Rewrite/ErrorHandler 와 공유한다.
type recordKey struct{}

// l7Server 는 Host/Path 규칙으로 풀을 고르고 HTTP 요청을 백엔드로 중계한다.
// TLS 리스너면 여기서 복호화하고 백엔드로는 HTTP 로 보낸다.
type l7Server struct {
	name   string
	ln     net.Listener
	srv    *http.Server
	routes []config.RouteSpec
	lb     service.Balancer
	proxy  *httputil.ReverseProxy
}

func newL7Server(ls config.ListenerSpec, ln net.Listener, lb service.Balancer, dialTimeout time.Duration) *l7Server {
	s := &l7Server{
		name:   ls.Name,
		ln:     ln,
		routes: ls.Routes,
		lb:     lb,
	}
	errLog := logger.Default().StdLogger(logger.WARN)

	s.proxy = &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			rec := pr.In.Context().Value(recordKey{}).(*service.TrafficRecord)
			pr.SetURL(&url.URL{Scheme: "http", Host: rec.Backend})
			pr.SetXForwarded()
			pr.Out.Host = pr.In.Host // 백엔드가 원래 Host 로 가상 호스트를 구분할 수 있게 유지
		},
		Transport: &http.Transport{
			DialContext:         (&net.Dialer{Timeout: dialTimeout, KeepAlive: 30 * time.Second}).DialContext,
			MaxIdleConnsPerHost: 64,
			IdleConnTimeout:     90 * time.Second,
		},
		ErrorLog: errLog,
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			rec := r.Context().Value(recordKey{}).(*service.TrafficRecord)
			rec.Error = err.Error()
			if !errors.Is(err, context.Canceled) {
				logger.Warnf("[Proxy][%s] %s %s -> %s: %v", s.name, r.Method, r.URL.Path, rec.Backend, err)
			}
			http.Error(w, "bad gateway", http.StatusBadGateway)
		},
	}

	s.srv = &http.Server{
		Handler:           s,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
		ErrorLog:          errLog,
	}
	return s
}

func (s *l7Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	rec := &service.TrafficRecord{
		Time:     time.Now(),
		Listener: s.name,
		Client:   hostOf(r.RemoteAddr),
		Method:   r.Method,
		Host:     r.Host,
		Path:     r.URL.Path, // 쿼리 문자열은 토큰 등이 들어있을 수 있어 남기지 않는다
	}
	defer func() {
		rec.Duration = time.Since(rec.Time)
		s.lb.Record(*rec)
	}()

	rt := s.match(r)
	if rt == nil {
		rec.Status, rec.Error = http.StatusNotFound, "no route"
		http.Error(w, "no route", http.StatusNotFound)
		return
	}
	rec.Route, rec.Pool = rt.Host+rt.PathPrefix, rt.Pool

	addr, done, ok := s.lb.Pick(rt.Pool)
	if !ok {
		logger.Warnf("[Proxy][%s] no healthy backend in pool %q", s.name, rt.Pool)
		rec.Status, rec.Error = http.StatusServiceUnavailable, "no healthy backend"
		http.Error(w, "service unavailable", http.StatusServiceUnavailable)
		return
	}
	defer done()
	rec.Backend = addr

	sw := &statusWriter{ResponseWriter: w}
	s.proxy.ServeHTTP(sw, r.WithContext(context.WithValue(r.Context(), recordKey{}, rec)))
	rec.Status = sw.status
}

// statusWriter 는 백엔드 응답 코드를 기록한다.
// Unwrap 으로 원래 ResponseWriter 를 노출해 ReverseProxy 의 Flush/Hijack(WebSocket) 이 그대로 동작한다.
type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	if w.status == 0 && (code >= 200 || code == http.StatusSwitchingProtocols) {
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.ResponseWriter.Write(b)
}

func (w *statusWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

// match 는 Host 가 명시된 규칙을 우선하고, 그 안에서 가장 긴 PathPrefix 를 고른다.
func (s *l7Server) match(r *http.Request) *config.RouteSpec {
	host := strings.ToLower(r.Host)
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}

	var best *config.RouteSpec
	bestHost, bestLen := false, -1
	for i := range s.routes {
		rt := &s.routes[i]
		if rt.Host != "" && rt.Host != host {
			continue
		}
		if !strings.HasPrefix(r.URL.Path, rt.PathPrefix) {
			continue
		}
		exact := rt.Host != ""
		if (exact && !bestHost) || (exact == bestHost && len(rt.PathPrefix) > bestLen) {
			best, bestHost, bestLen = rt, exact, len(rt.PathPrefix)
		}
	}
	return best
}

func (s *l7Server) serve() {
	if err := s.srv.Serve(s.ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		logger.Errorf("[Proxy][%s] serve error: %v", s.name, err)
	}
}

func (s *l7Server) stop(ctx context.Context) {
	if err := s.srv.Shutdown(ctx); err != nil {
		logger.Warnf("[Proxy][%s] drain timeout, force close: %v", s.name, err)
		s.srv.Close()
	}
	s.proxy.Transport.(*http.Transport).CloseIdleConnections()
	logger.Infof("[Proxy][%s] stopped", s.name)
}
