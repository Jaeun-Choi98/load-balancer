package service

import (
	"errors"
	"fmt"
	"io/fs"
	"sync"
	"sync/atomic"

	"load-balancer/internal/config"
	"load-balancer/internal/event"
	"load-balancer/internal/service"

	"github.com/Jaeun-Choi98/modules/logger"
)

// LBService 는 백엔드 풀(헬스체크, 분산)과 데이터 플레인의 기동/중지를 관리한다.
// 헬스체크는 Standby 에서도 계속 돌려서 Active 전환 즉시 정확한 상태로 분산한다.
type LBService struct {
	cfg *config.Configuration
	dp  service.DataPlane

	mu     sync.Mutex // spec 변경, 역할 변경을 직렬화
	spec   *config.LBSpec
	active bool
	dpErr  string

	pools atomic.Pointer[map[string]*pool]

	traffic     *traffic
	stopTraffic chan struct{}
}

func NewLBService(cfg *config.Configuration, dp service.DataPlane) (*LBService, error) {
	spec, err := config.LoadLBSpec(cfg.LBConfigFile)
	if errors.Is(err, fs.ErrNotExist) {
		logger.Warnf("[LB] %s not found, start with empty config", cfg.LBConfigFile)
		spec, err = &config.LBSpec{}, nil
	}
	if err != nil {
		return nil, err
	}

	s := &LBService{cfg: cfg, dp: dp, spec: spec, traffic: newTraffic(), stopTraffic: make(chan struct{})}
	pools := buildPools(spec, nil)
	s.pools.Store(&pools)
	return s, nil
}

// Start 는 헬스체크와 트래픽 집계를 시작한다. 데이터 플레인은 SetActive(true) 에서 시작한다.
func (s *LBService) Start() {
	for _, p := range *s.pools.Load() {
		p.startHealthCheck()
	}
	go s.runTraffic(s.stopTraffic)
}

func buildPools(spec *config.LBSpec, old map[string]*pool) map[string]*pool {
	m := make(map[string]*pool, len(spec.Pools))
	for _, ps := range spec.Pools {
		m[ps.Name] = newPool(ps, old[ps.Name])
	}
	return m
}

// SetActive 는 HA 역할에 따라 데이터 플레인을 시작/중지한다.
func (s *LBService) SetActive(active bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.active == active {
		return
	}
	s.active = active
	if !active {
		s.dp.Stop()
		s.dpErr = ""
		logger.Infoln("[LB] data plane stopped")
		return
	}
	if err := s.dp.Start(s.spec, s); err != nil {
		s.dpErr = err.Error()
		logger.Errorf("[LB] failed to start data plane: %v", err)
		return
	}
	s.dpErr = ""
	logger.Infof("[LB] data plane started (listeners: %d)", len(s.spec.Listeners))
}

func (s *LBService) Pick(poolName string) (string, func(), bool) {
	p, ok := (*s.pools.Load())[poolName]
	if !ok {
		return "", nil, false
	}
	b, ok := p.pick()
	if !ok {
		return "", nil, false
	}
	b.active.Add(1)
	b.total.Add(1)
	return b.addr, func() { b.active.Add(-1) }, true
}

// Record 는 데이터 플레인이 요청(L7)/연결(L4) 하나를 처리할 때마다 호출한다.
func (s *LBService) Record(r service.TrafficRecord) {
	s.traffic.record(r)
}

func (s *LBService) RecentRequests() (requests, errors []event.TrafficRequest) {
	return s.traffic.recentRequests()
}

func (s *LBService) GetSpec() *config.LBSpec {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.spec
}

// UpdateSpec 은 새 설정을 적용한 뒤 파일에 저장한다.
// Active 상태에서 새 리스너 기동에 실패하면 이전 설정으로 되돌린다.
func (s *LBService) UpdateSpec(spec *config.LBSpec) error {
	if err := spec.Validate(); err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	oldSpec := s.spec
	oldPools := *s.pools.Load()
	newPools := buildPools(spec, oldPools)
	for _, p := range newPools {
		p.startHealthCheck()
	}
	s.pools.Store(&newPools)

	if s.active {
		s.dp.Stop()
		if err := s.dp.Start(spec, s); err != nil {
			logger.Errorf("[LB] failed to apply new config, rollback: %v", err)
			s.pools.Store(&oldPools)
			for _, p := range newPools {
				p.stopHealthCheck()
			}
			if rbErr := s.dp.Start(oldSpec, s); rbErr != nil {
				s.dpErr = rbErr.Error()
				logger.Errorf("[LB] failed to restart previous data plane: %v", rbErr)
			}
			return fmt.Errorf("apply listeners: %w", err)
		}
		s.dpErr = ""
	}

	for _, p := range oldPools {
		p.stopHealthCheck()
	}
	s.spec = spec
	logger.Infof("[LB] config applied (pools: %d, listeners: %d)", len(spec.Pools), len(spec.Listeners))

	if err := config.SaveLBSpec(s.cfg.LBConfigFile, spec); err != nil {
		return fmt.Errorf("config applied but failed to save %s: %w", s.cfg.LBConfigFile, err)
	}
	return nil
}

func (s *LBService) Status() *service.LBStatus {
	s.mu.Lock()
	st := &service.LBStatus{Active: s.active, DataPlaneError: s.dpErr, Pools: []service.PoolStatus{}}
	spec := s.spec
	s.mu.Unlock()

	pools := *s.pools.Load()
	for _, ps := range spec.Pools {
		if p, ok := pools[ps.Name]; ok {
			st.Pools = append(st.Pools, p.status())
		}
	}
	return st
}

// Close 는 데이터 플레인, 헬스체크, 트래픽 집계를 멈춘다.
func (s *LBService) Close() error {
	s.SetActive(false)
	close(s.stopTraffic)
	for _, p := range *s.pools.Load() {
		p.stopHealthCheck()
	}
	return nil
}
