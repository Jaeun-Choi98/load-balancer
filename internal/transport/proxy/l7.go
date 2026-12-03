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

type backendKey struct{}

// l7Server 는 Host/Path 규칙으로 풀을 고르고 HTTP 요청을 백엔드로 중계한다.
// TLS 리스너면 여기서 복호화하고 백엔드로는 HTTP 로 보낸다.
type l7Server struct {
	name   string
	ln     net.Listener
	srv    *http.Server
	routes []config.RouteSpec
	picker service.Picker
	proxy  *httputil.ReverseProxy
}

func newL7Server(ls config.ListenerSpec, ln net.Listener, picker service.Picker, dialTimeout time.Duration) *l7Server {
	s := &l7Server{
		name:   ls.Name,
		ln:     ln,
		routes: ls.Routes,
		picker: picker,
	}
	errLog := logger.Default().StdLogger(logger.WARN)

	s.proxy = &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			addr, _ := pr.In.Context().Value(backendKey{}).(string)
			pr.SetURL(&url.URL{Scheme: "http", Host: addr})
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
			addr, _ := r.Context().Value(backendKey{}).(string)
			if !errors.Is(err, context.Canceled) {
				logger.Warnf("[Proxy][%s] %s %s -> %s: %v", s.name, r.Method, r.URL.Path, addr, err)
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
	pool := s.match(r)
	if pool == "" {
		http.Error(w, "no route", http.StatusNotFound)
		return
	}
	addr, done, ok := s.picker.Pick(pool)
	if !ok {
		logger.Warnf("[Proxy][%s] no healthy backend in pool %q", s.name, pool)
		http.Error(w, "service unavailable", http.StatusServiceUnavailable)
		return
	}
	defer done()
	s.proxy.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), backendKey{}, addr)))
}

// match 는 Host 가 명시된 규칙을 우선하고, 그 안에서 가장 긴 PathPrefix 를 고른다.
func (s *l7Server) match(r *http.Request) string {
	host := strings.ToLower(r.Host)
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}

	best, bestHost, bestLen := "", false, -1
	for _, rt := range s.routes {
		if rt.Host != "" && rt.Host != host {
			continue
		}
		if !strings.HasPrefix(r.URL.Path, rt.PathPrefix) {
			continue
		}
		exact := rt.Host != ""
		if (exact && !bestHost) || (exact == bestHost && len(rt.PathPrefix) > bestLen) {
			best, bestHost, bestLen = rt.Pool, exact, len(rt.PathPrefix)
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
