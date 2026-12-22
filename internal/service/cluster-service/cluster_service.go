package service

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"load-balancer/internal/config"
	"load-balancer/internal/service"

	"github.com/Jaeun-Choi98/modules/logger"
)

/**
 * 두 LB 노드의 관리 기능을 묶는다 (PEER_API 를 설정한 HA 구성에서만 동작).
 *
 *  - LB 설정 저장: 양쪽 검사 → 이 노드 적용 → 상대 노드 적용
 *    상대가 응답하지 않으면 이 노드만 적용하고 결과에 이유를 남긴다. 상대가 값 오류로 거부하면 아무 데도 적용하지 않는다.
 *  - 기동 시 동기화: 상대가 Active 이고 설정이 다르면 상대의 lb.json 을 받아 적용한다 (Active 가 기준).
 *  - 상태 확인: CHECK_INTERVAL 마다 상대의 설정 hash 를 받아 두 노드 설정이 같은지 표시한다.
 *  - env.ini 저장: 양쪽 검사 → 이 노드 저장 → 상대 노드 저장. 어느 쪽이든 검사에 실패하면 아무 데도 저장하지 않는다.
 *  - 상대 노드 env.ini 조회, 재시작: 상대의 /api/env, /api/restart 를 대신 호출한다.
 *
 * 상대 호출에는 config.ClusterKey 로 서명한 짧은 토큰을 Authorization: Bearer 로 보낸다.
 * 상대에게서 다시 상대를 부르는 일이 없도록 상대 쪽에서는 이 노드에만 적용하는 /api/node/* 를 호출한다.
 */

const (
	checkInterval    = 5 * time.Second
	infoTimeout      = 2 * time.Second
	initialSyncLimit = 3 * time.Second
	resultInvalid    = 5 // response.INVAILD_DATA
)

// peerError 는 상대 노드가 BaseResponse 로 실패를 돌려준 경우다. (연결 실패는 일반 error)
type peerError struct {
	result int
	msg    string
}

func (e *peerError) Error() string { return e.msg }

type ClusterService struct {
	cfg     *config.Configuration
	lb      service.LBServiceInterface
	ha      service.HAServiceInterface
	auth    service.AuthServiceInterface
	env     service.EnvServiceInterface
	enabled bool
	client  *http.Client
	timeout time.Duration // 상대에서 설정 적용(리스너 재시작, drain)이 끝날 때까지 기다리는 시간

	ctx    context.Context
	cancel context.CancelFunc

	saveMu sync.Mutex // 설정 저장/전송을 직렬화
	mu     sync.Mutex
	st     service.ClusterStatus
}

func NewClusterService(cfg *config.Configuration, lb service.LBServiceInterface, ha service.HAServiceInterface,
	auth service.AuthServiceInterface, env service.EnvServiceInterface) *ClusterService {

	ctx, cancel := context.WithCancel(context.Background())
	c := &ClusterService{
		cfg:     cfg,
		lb:      lb,
		ha:      ha,
		auth:    auth,
		env:     env,
		enabled: cfg.HAEnable && cfg.PeerAPI != "",
		timeout: cfg.DrainTimeout + 10*time.Second,
		ctx:     ctx,
		cancel:  cancel,
	}
	c.st = service.ClusterStatus{Enabled: c.enabled, PeerAPI: cfg.PeerAPI}

	tr := &http.Transport{MaxIdleConnsPerHost: 4, IdleConnTimeout: 30 * time.Second}
	if strings.HasPrefix(cfg.PeerAPI, "https://") {
		tr.TLSClientConfig = peerTLSConfig(cfg.CACERT)
	}
	c.client = &http.Client{Transport: tr}
	return c
}

// peerTLSConfig 는 상대 관리 API 가 https 일 때 시스템 CA 와 [REST] CACERT 로 인증서를 확인한다.
func peerTLSConfig(caFile string) *tls.Config {
	roots, _ := x509.SystemCertPool()
	if roots == nil {
		roots = x509.NewCertPool()
	}
	if caFile != "" {
		if pem, err := os.ReadFile(caFile); err != nil {
			logger.Warnf("[Cluster] failed to read CACERT %s: %v", caFile, err)
		} else if !roots.AppendCertsFromPEM(pem) {
			logger.Warnf("[Cluster] no PEM certificate in CACERT %s", caFile)
		}
	}
	return &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots}
}

// InitialSync 는 기동 직후(HA 시작 전) 한 번 실행한다.
// 상대가 Active 이고 설정이 다르면 상대 설정을 받아 적용한다. 상대가 응답하지 않으면 이 노드 설정 그대로 시작한다.
func (c *ClusterService) InitialSync() {
	if !c.enabled {
		return
	}
	ctx, cancel := context.WithTimeout(c.ctx, initialSyncLimit)
	defer cancel()

	var info service.NodeInfo
	if err := c.call(ctx, http.MethodGet, "/api/node/info", nil, &info); err != nil {
		logger.Warnf("[Cluster] initial sync skipped, peer api not reachable: %v", err)
		return
	}
	local := c.lb.GetSpec().Hash()
	if info.Role != service.RoleActive || info.ConfigHash == local {
		logger.Infof("[Cluster] initial sync: no change (peer=%s role=%s same=%v)", info.NodeId, info.Role, info.ConfigHash == local)
		return
	}

	var spec config.LBSpec
	if err := c.call(ctx, http.MethodGet, "/api/config", nil, &spec); err != nil {
		logger.Errorf("[Cluster] initial sync: failed to get peer config: %v", err)
		return
	}
	if err := c.lb.UpdateSpec(&spec); err != nil {
		logger.Errorf("[Cluster] initial sync: failed to apply peer config: %v", err)
		return
	}
	logger.Warnf("[Cluster] initial sync: applied lb config from active peer %s", info.NodeId)
}

// Start 는 Shutdown 될 때까지 주기적으로 상대 설정과 비교한다.
func (c *ClusterService) Start() {
	if !c.enabled {
		<-c.ctx.Done()
		return
	}
	logger.Infof("[Cluster] started: peer api=%s", c.cfg.PeerAPI)
	ticker := time.NewTicker(checkInterval)
	defer ticker.Stop()
	for {
		c.check()
		select {
		case <-c.ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (c *ClusterService) Shutdown() {
	c.cancel()
	c.client.CloseIdleConnections()
	logger.Infoln("[Cluster] cluster goroutine terminated")
}

// check 는 상대의 설정 hash 를 받아 이 노드와 같은지 기록한다.
func (c *ClusterService) check() {
	ctx, cancel := context.WithTimeout(c.ctx, infoTimeout)
	defer cancel()

	var info service.NodeInfo
	err := c.call(ctx, http.MethodGet, "/api/node/info", nil, &info)
	if c.ctx.Err() != nil {
		return // 종료 중
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	wasReachable, wasSync := c.st.Reachable, c.st.ConfigInSync
	c.st.CheckedAt = time.Now().Format(time.DateTime)
	if err != nil {
		c.st.Reachable, c.st.ConfigInSync, c.st.LastError = false, false, err.Error()
		if wasReachable {
			logger.Warnf("[Cluster] peer api not reachable: %v", err)
		}
		return
	}
	c.st.Reachable, c.st.LastError = true, ""
	c.st.ConfigInSync = info.ConfigHash == c.lb.GetSpec().Hash()
	if !wasReachable {
		logger.Infof("[Cluster] peer api reachable (peer=%s)", info.NodeId)
	}
	if wasSync && !c.st.ConfigInSync {
		logger.Warnf("[Cluster] lb config differs from peer %s", info.NodeId)
	}
}

func (c *ClusterService) Status() *service.ClusterStatus {
	c.mu.Lock()
	defer c.mu.Unlock()
	st := c.st
	return &st
}

func (c *ClusterService) NodeInfo() *service.NodeInfo {
	return &service.NodeInfo{
		NodeId:     c.cfg.NodeId,
		Role:       c.ha.Status().Role,
		ConfigHash: c.lb.GetSpec().Hash(),
	}
}

func (c *ClusterService) SaveConfig(spec *config.LBSpec) (*service.ConfigSaveResult, error) {
	if err := spec.Validate(); err != nil {
		return nil, &service.InvalidConfigError{Msg: err.Error()}
	}

	c.saveMu.Lock()
	defer c.saveMu.Unlock()

	res := &service.ConfigSaveResult{Peer: service.PeerSync{Enabled: c.enabled}}
	peerOK := false
	if c.enabled {
		ctx, cancel := context.WithTimeout(c.ctx, c.timeout)
		err := c.call(ctx, http.MethodPost, "/api/node/config/validate", spec, nil)
		cancel()
		var pe *peerError
		switch {
		case err == nil:
			peerOK = true
		case errors.As(err, &pe) && pe.result == resultInvalid:
			return nil, &service.InvalidConfigError{Msg: fmt.Sprintf("상대 노드(%s): %s", c.peerName(), pe.msg)}
		default:
			res.Peer.Error = err.Error()
		}
	}

	if err := c.lb.UpdateSpec(spec); err != nil {
		return nil, err
	}

	if peerOK {
		if err := c.pushLocked(spec); err != nil {
			res.Peer.Error = err.Error()
		} else {
			res.Peer.Synced = true
		}
	}
	if res.Peer.Error != "" {
		logger.Warnf("[Cluster] lb config applied to this node only: %s", res.Peer.Error)
	}
	go c.check()
	res.Spec = c.lb.GetSpec()
	return res, nil
}

func (c *ClusterService) PushConfig() error {
	if !c.enabled {
		return errNotEnabled
	}
	c.saveMu.Lock()
	defer c.saveMu.Unlock()
	err := c.pushLocked(c.lb.GetSpec())
	go c.check()
	return err
}

func (c *ClusterService) pushLocked(spec *config.LBSpec) error {
	ctx, cancel := context.WithTimeout(c.ctx, c.timeout)
	defer cancel()
	if err := c.call(ctx, http.MethodPut, "/api/node/config", spec, nil); err != nil {
		return asInvalid(err)
	}
	logger.Infof("[Cluster] lb config sent to peer %s", c.peerName())
	return nil
}

func (c *ClusterService) PeerEnv() (*service.EnvFile, error) {
	if !c.enabled {
		return nil, errNotEnabled
	}
	ctx, cancel := context.WithTimeout(c.ctx, infoTimeout)
	defer cancel()
	var env service.EnvFile
	if err := c.call(ctx, http.MethodGet, "/api/env", nil, &env); err != nil {
		return nil, err
	}
	return &env, nil
}

func (c *ClusterService) SaveEnv(self, peer []service.EnvSection) (*service.EnvSaveResult, error) {
	if peer != nil && !c.enabled {
		return nil, errNotEnabled
	}
	c.saveMu.Lock()
	defer c.saveMu.Unlock()

	// 1. 양쪽 검사. 상대가 응답하지 않으면 공통 값이 한쪽에만 들어가지 않도록 저장하지 않는다
	if self != nil {
		if err := c.env.Validate(self); err != nil {
			return nil, &service.InvalidConfigError{Msg: "이 노드: " + err.Error()}
		}
	}
	if peer != nil {
		ctx, cancel := context.WithTimeout(c.ctx, infoTimeout)
		err := c.call(ctx, http.MethodPost, "/api/node/env/validate", map[string]any{"sections": peer}, nil)
		cancel()
		if err != nil {
			if ice := asInvalid(err); ice != err {
				return nil, &service.InvalidConfigError{Msg: fmt.Sprintf("상대 노드(%s): %s", c.peerName(), ice.Error())}
			}
			return nil, err
		}
	}

	// 2. 이 노드 저장 → 상대 노드 저장
	res := &service.EnvSaveResult{}
	if self != nil {
		if err := c.env.Update(self); err != nil {
			return nil, err
		}
		env, err := c.env.Get()
		if err != nil {
			return nil, err
		}
		res.Self = env
	}
	if peer != nil {
		ctx, cancel := context.WithTimeout(c.ctx, infoTimeout)
		defer cancel()
		var env service.EnvFile
		if err := c.call(ctx, http.MethodPut, "/api/env", map[string]any{"sections": peer}, &env); err != nil {
			if res.Self == nil {
				return nil, asInvalid(err)
			}
			res.PeerError = err.Error()
			logger.Warnf("[Cluster] env.ini saved on this node only: %v", err)
		} else {
			res.Peer = &env
		}
	}
	return res, nil
}

func (c *ClusterService) RestartPeer() error {
	if !c.enabled {
		return errNotEnabled
	}
	ctx, cancel := context.WithTimeout(c.ctx, infoTimeout)
	defer cancel()
	return c.call(ctx, http.MethodPost, "/api/restart", nil, nil)
}

var errNotEnabled = &service.InvalidConfigError{Msg: "상대 노드 관리 API 가 설정되지 않았습니다. ([HA] ENABLE=1, PEER_API)"}

// asInvalid 는 상대가 값 오류(INVALID_DATA)로 거부한 경우를 InvalidConfigError 로 바꿔 400 으로 응답하게 한다.
func asInvalid(err error) error {
	var pe *peerError
	if errors.As(err, &pe) && pe.result == resultInvalid {
		return &service.InvalidConfigError{Msg: pe.msg}
	}
	return err
}

func (c *ClusterService) peerName() string {
	if id := c.ha.Status().Peer.NodeId; id != "" {
		return id
	}
	return c.cfg.PeerAPI
}

// call 은 상대 관리 API 를 호출하고 BaseResponse 의 data 를 out 에 담는다.
func (c *ClusterService) call(ctx context.Context, method, path string, body, out any) error {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.cfg.PeerAPI+path, rd)
	if err != nil {
		return err
	}
	token, err := c.auth.PeerToken(c.cfg.NodeId)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.client.Do(req)
	if err != nil {
		return fmt.Errorf("상대 노드에 연결할 수 없습니다: %w", err)
	}
	defer resp.Body.Close()

	var br struct {
		Result int             `json:"result"`
		Data   json.RawMessage `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&br); err != nil {
		return fmt.Errorf("상대 노드 응답을 읽지 못했습니다 (HTTP %d): %w", resp.StatusCode, err)
	}
	if br.Result != 0 {
		var msg string
		if json.Unmarshal(br.Data, &msg) != nil || msg == "" {
			msg = fmt.Sprintf("상대 노드가 요청을 거부했습니다 (HTTP %d, result %d)", resp.StatusCode, br.Result)
		}
		if br.Result == 6 { // INVALID_TOKEN: 두 노드의 ClusterKey 가 다름
			msg = "상대 노드 인증에 실패했습니다. 두 노드를 같은 ClusterKey 로 빌드했는지 확인해 주세요."
		}
		return &peerError{result: br.Result, msg: msg}
	}
	if out != nil {
		return json.Unmarshal(br.Data, out)
	}
	return nil
}
