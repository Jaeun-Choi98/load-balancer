package config

import (
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
)

const (
	ModeL4 = "l4"
	ModeL7 = "l7"

	CheckTCP  = "tcp"
	CheckHTTP = "http"
)

// LBSpec 은 lb.json 의 내용이다. REST API 로 조회/변경하며 변경 시 파일에 저장된다.
type LBSpec struct {
	Pools     []PoolSpec     `json:"pools"`
	Listeners []ListenerSpec `json:"listeners"`
}

type PoolSpec struct {
	Name        string          `json:"name"`
	HealthCheck HealthCheckSpec `json:"healthCheck"`
	Backends    []BackendSpec   `json:"backends"`
	TLS         *BackendTLSSpec `json:"tls,omitempty"` // 있으면 백엔드로 HTTPS 요청 (L7 중계, HTTP 헬스체크)
}

// BackendTLSSpec 은 LB 가 백엔드에 HTTPS 로 연결할 때의 인증서 검증 방법이다.
// CAFile 이 없으면 시스템 CA 로 검증하고, InsecureSkipVerify 면 검증하지 않는다.
type BackendTLSSpec struct {
	CAFile             string `json:"caFile,omitempty"`     // 백엔드 인증서를 발급한 CA (PEM)
	ServerName         string `json:"serverName,omitempty"` // 인증서 확인 이름, 비우면 백엔드 주소의 host
	InsecureSkipVerify bool   `json:"insecureSkipVerify,omitempty"`
}

// ClientConfig 는 백엔드 연결용 tls.Config 를 만든다.
func (t *BackendTLSSpec) ClientConfig() (*tls.Config, error) {
	cfg := &tls.Config{
		MinVersion:         tls.VersionTLS12,
		ServerName:         t.ServerName,
		InsecureSkipVerify: t.InsecureSkipVerify,
	}
	if t.CAFile != "" {
		pem, err := os.ReadFile(t.CAFile)
		if err != nil {
			return nil, err
		}
		cfg.RootCAs = x509.NewCertPool()
		if !cfg.RootCAs.AppendCertsFromPEM(pem) {
			return nil, fmt.Errorf("no PEM certificate in %s", t.CAFile)
		}
	}
	return cfg, nil
}

type BackendSpec struct {
	Address string `json:"address"` // host:port
}

type HealthCheckSpec struct {
	Type       string `json:"type"`       // tcp | http
	Path       string `json:"path"`       // http 일 때 요청 경로
	IntervalMs int    `json:"intervalMs"` // 검사 주기
	TimeoutMs  int    `json:"timeoutMs"`  // 1회 검사 타임아웃
	Fall       int    `json:"fall"`       // 연속 실패 횟수 도달 시 down
	Rise       int    `json:"rise"`       // 연속 성공 횟수 도달 시 up
}

type ListenerSpec struct {
	Name    string      `json:"name"`
	Mode    string      `json:"mode"`    // l4 | l7
	Address string      `json:"address"` // ip:port
	Pool    string      `json:"pool"`    // l4 전용
	TLS     *TLSSpec    `json:"tls,omitempty"`
	Routes  []RouteSpec `json:"routes,omitempty"` // l7 전용
}

type TLSSpec struct {
	CertFile string `json:"certFile"`
	KeyFile  string `json:"keyFile"`
}

// RouteSpec 은 L7 라우팅 규칙이다. Host 가 비어 있으면 모든 호스트와 일치한다.
// 일치하는 규칙 중 Host 가 명시된 규칙, 그다음 PathPrefix 가 긴 규칙이 우선한다.
type RouteSpec struct {
	Host       string `json:"host"`
	PathPrefix string `json:"pathPrefix"`
	Pool       string `json:"pool"`
}

// Hash 는 두 노드의 설정이 같은지 비교하는 값이다. Validate 를 거친(기본값이 채워진) 설정끼리 비교한다.
// 설정 파일이 없을 때(nil)와 빈 목록([])은 같은 설정으로 본다.
func (s *LBSpec) Hash() string {
	c := *s
	if c.Pools == nil {
		c.Pools = []PoolSpec{}
	}
	if c.Listeners == nil {
		c.Listeners = []ListenerSpec{}
	}
	b, _ := json.Marshal(c)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:8])
}

func LoadLBSpec(path string) (*LBSpec, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	spec := &LBSpec{}
	if err := json.Unmarshal(b, spec); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	if err := spec.Validate(); err != nil {
		return nil, fmt.Errorf("invalid %s: %w", path, err)
	}
	return spec, nil
}

// SaveLBSpec 은 임시 파일에 쓴 뒤 rename 해서 저장 도중 파일이 깨지지 않게 한다.
func SaveLBSpec(path string, spec *LBSpec) error {
	b, err := json.MarshalIndent(spec, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".lb-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// Validate 는 기본값을 채우고 설정 오류를 검사한다.
func (s *LBSpec) Validate() error {
	pools := map[string]bool{}
	for i := range s.Pools {
		p := &s.Pools[i]
		if p.Name == "" {
			return fmt.Errorf("pools[%d]: name is required", i)
		}
		if pools[p.Name] {
			return fmt.Errorf("pool %q: duplicated name", p.Name)
		}
		pools[p.Name] = true
		if len(p.Backends) == 0 {
			return fmt.Errorf("pool %q: at least one backend is required", p.Name)
		}
		addrs := map[string]bool{}
		for _, b := range p.Backends {
			if _, _, err := net.SplitHostPort(b.Address); err != nil {
				return fmt.Errorf("pool %q: invalid backend address %q", p.Name, b.Address)
			}
			if addrs[b.Address] {
				return fmt.Errorf("pool %q: duplicated backend %q", p.Name, b.Address)
			}
			addrs[b.Address] = true
		}
		if err := p.HealthCheck.setDefaults(); err != nil {
			return fmt.Errorf("pool %q: %w", p.Name, err)
		}
		if p.TLS != nil {
			if p.TLS.InsecureSkipVerify && p.TLS.CAFile != "" {
				return fmt.Errorf("pool %q: tls: caFile and insecureSkipVerify cannot be used together", p.Name)
			}
			if _, err := p.TLS.ClientConfig(); err != nil {
				return fmt.Errorf("pool %q: tls: load ca: %w", p.Name, err)
			}
		}
	}

	names, addrs := map[string]bool{}, map[string]bool{}
	for i := range s.Listeners {
		l := &s.Listeners[i]
		if l.Name == "" {
			return fmt.Errorf("listeners[%d]: name is required", i)
		}
		if names[l.Name] {
			return fmt.Errorf("listener %q: duplicated name", l.Name)
		}
		names[l.Name] = true
		if _, _, err := net.SplitHostPort(l.Address); err != nil {
			return fmt.Errorf("listener %q: invalid address %q", l.Name, l.Address)
		}
		if addrs[l.Address] {
			return fmt.Errorf("listener %q: duplicated address %q", l.Name, l.Address)
		}
		addrs[l.Address] = true

		switch l.Mode {
		case ModeL4:
			if !pools[l.Pool] {
				return fmt.Errorf("listener %q: unknown pool %q", l.Name, l.Pool)
			}
			if l.TLS != nil || len(l.Routes) > 0 {
				return fmt.Errorf("listener %q: tls/routes are only for l7", l.Name)
			}
		case ModeL7:
			if len(l.Routes) == 0 {
				return fmt.Errorf("listener %q: at least one route is required", l.Name)
			}
			for j := range l.Routes {
				r := &l.Routes[j]
				if !pools[r.Pool] {
					return fmt.Errorf("listener %q: routes[%d]: unknown pool %q", l.Name, j, r.Pool)
				}
				if r.PathPrefix == "" {
					r.PathPrefix = "/"
				}
				if !strings.HasPrefix(r.PathPrefix, "/") {
					return fmt.Errorf("listener %q: routes[%d]: pathPrefix must start with /", l.Name, j)
				}
				r.Host = strings.ToLower(r.Host)
			}
			if l.TLS != nil {
				if _, err := tls.LoadX509KeyPair(l.TLS.CertFile, l.TLS.KeyFile); err != nil {
					return fmt.Errorf("listener %q: load tls cert: %w", l.Name, err)
				}
			}
		default:
			return fmt.Errorf("listener %q: mode must be %q or %q", l.Name, ModeL4, ModeL7)
		}
	}
	return nil
}

func (h *HealthCheckSpec) setDefaults() error {
	if h.Type == "" {
		h.Type = CheckTCP
	}
	if h.Type != CheckTCP && h.Type != CheckHTTP {
		return errors.New("healthCheck.type must be tcp or http")
	}
	if h.Type == CheckHTTP && h.Path == "" {
		h.Path = "/"
	}
	if h.IntervalMs <= 0 {
		h.IntervalMs = 2000
	}
	if h.TimeoutMs <= 0 {
		h.TimeoutMs = 1000
	}
	if h.Fall <= 0 {
		h.Fall = 3
	}
	if h.Rise <= 0 {
		h.Rise = 2
	}
	return nil
}
