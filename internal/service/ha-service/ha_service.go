package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"regexp"
	"strings"
	"sync"
	"time"

	"load-balancer/internal/config"
	"load-balancer/internal/event"
	"load-balancer/internal/service"
	lbservice "load-balancer/internal/service/lb-service"

	"github.com/Jaeun-Choi98/modules/eventbus"
	"github.com/Jaeun-Choi98/modules/logger"
	"github.com/Jaeun-Choi98/modules/shell"
	"github.com/Jaeun-Choi98/modules/udpnet"
)

/**
 * LB 노드 이중화 (active-standby)
 *
 * 두 노드가 INTERVAL 마다 UDP 하트비트(자신의 역할, 우선순위, 노드ID)를 상대에게 보낸다.
 * 역할 결정 규칙:
 *  1. 상대 하트비트가 TIMEOUT 동안 없으면 Active (기동 직후 TIMEOUT 동안은 판단 보류)
 *  2. 둘 다 Active 면 (네트워크 단절 복구 후) 우선순위가 높은 쪽만 Active
 *  3. 상대가 Active 면 Standby (PREEMPT=true 이고 내 우선순위가 높으면 Active 를 가져온다)
 *  4. 둘 다 Standby 면 우선순위가 높은 쪽이 Active
 * 우선순위가 같으면 노드ID 가 사전순으로 앞선 쪽이 높다.
 *
 * 역할 전환은 transition() 한 곳에서 처리한다.
 * Active 전환: VIP 추가(+GARP) → 데이터 플레인 시작
 * Standby 전환: VIP 제거 → 상대에게 Standby 하트비트 → 데이터 플레인 중지(drain)
 *   VIP 를 먼저 내려놓아야 drain 중에 상대가 VIP 를 가져가도 두 노드가 동시에 VIP 를 갖지 않고,
 *   drain 전에 알려야 상대가 DRAIN_TIMEOUT 을 기다리지 않고 바로 Active 가 된다.
 * 정상 종료 시에는 우선순위 0 으로 알려 상대가 우선순위와 관계없이 즉시 Active 가 되게 한다.
 */

var (
	heartbeatMagic = []byte("LBHA")
	ifaceRegexp    = regexp.MustCompile(`^[A-Za-z0-9_.:@-]+$`)
)

const (
	heartbeatVersion = 1
	scriptTimeout    = 10 * time.Second
)

type peerInfo struct {
	nodeId   string
	role     service.Role
	priority int
	seen     time.Time
}

type HAService struct {
	cfg      *config.Configuration
	lb       *lbservice.LBService
	priority int
	peerAddr *net.UDPAddr
	vipIP    string
	exec     *shell.ScriptExecutor

	ctx    context.Context
	cancel context.CancelFunc
	done   chan struct{}
	// wake 는 상대의 역할/우선순위가 바뀐 하트비트를 받으면 다음 주기를 기다리지 않고 바로 판단하게 한다.
	// (상대가 종료하며 보낸 알림을 받고 즉시 이어받아, 상대가 빨리 다시 켜져도 Active 공백이 생기지 않게)
	wake chan struct{}

	ep     *udpnet.Endpoint
	prober *udpnet.Prober

	mu        sync.Mutex
	role      service.Role
	since     time.Time
	startedAt time.Time
	peer      peerInfo
}

// NewHAService 는 역할이 바뀔 때 lb 의 데이터 플레인을 켜고 끈다.
func NewHAService(cfg *config.Configuration, lb *lbservice.LBService) (*HAService, error) {
	ctx, cancel := context.WithCancel(context.Background())
	h := &HAService{
		cfg:      cfg,
		lb:       lb,
		priority: min(max(cfg.Priority, 1), 255),
		ctx:      ctx,
		cancel:   cancel,
		done:     make(chan struct{}),
		wake:     make(chan struct{}, 1),
		role:     service.RoleStandby,
		since:    time.Now(),
	}
	if !cfg.HAEnable {
		return h, nil
	}

	fail := func(err error) (*HAService, error) {
		cancel()
		return nil, err
	}
	if cfg.HAPeer == "" {
		return fail(errors.New("[HA] PEER is required when HA is enabled"))
	}
	peerAddr, err := net.ResolveUDPAddr("udp", cfg.HAPeer)
	if err != nil {
		return fail(fmt.Errorf("[HA] invalid PEER %q: %w", cfg.HAPeer, err))
	}
	h.peerAddr = peerAddr
	if len(cfg.NodeId) == 0 || len(cfg.NodeId) > 64 {
		return fail(errors.New("[HA] NODE_ID must be 1~64 characters"))
	}
	if cfg.HATimeout <= cfg.HAInterval {
		return fail(errors.New("[HA] TIMEOUT_MS must be greater than INTERVAL_MS"))
	}

	// VIP/INTERFACE 는 쉘 스크립트에 들어가므로 형식을 엄격히 검사한다
	if cfg.VIP != "" {
		ip, _, err := net.ParseCIDR(cfg.VIP)
		if err != nil {
			return fail(fmt.Errorf("[HA] VIP must be CIDR (e.g. 10.0.0.100/24): %w", err))
		}
		if !ifaceRegexp.MatchString(cfg.VIPIface) {
			return fail(fmt.Errorf("[HA] invalid INTERFACE %q", cfg.VIPIface))
		}
		h.vipIP = ip.String()
		h.exec = shell.NewScriptExecutor(cfg.ScriptDir)
	}
	return h, nil
}

// Start 는 Shutdown 될 때까지 블로킹한다.
func (h *HAService) Start() {
	defer close(h.done)

	if !h.cfg.HAEnable {
		h.transition(service.RoleActive, "ha disabled (single node)")
		<-h.ctx.Done()
		return
	}

	// 비정상 종료 후 남아 있을 수 있는 VIP 를 정리하고 Standby 로 시작한다
	h.setVIP(false)

	ep, err := udpnet.NewEndpoint(h.ctx, udpnet.Config{LocalAddr: h.cfg.HABind})
	if err != nil {
		logger.Errorf("[HA] failed to create endpoint, stay standby: %v", err)
		<-h.ctx.Done()
		return
	}
	ep.SetHandler(h.handlePacket)
	if err := ep.Start(); err != nil {
		logger.Errorf("[HA] failed to listen %s, stay standby: %v", h.cfg.HABind, err)
		<-h.ctx.Done()
		return
	}
	h.ep = ep

	prober, err := ep.StartProbe(udpnet.Probe{
		Target:   h.cfg.HAPeer,
		Interval: h.cfg.HAInterval,
		Timeout:  h.cfg.HATimeout,
		OnChange: func(reachable bool) {
			logger.Infof("[HA] peer %s reachable: %v", h.cfg.HAPeer, reachable)
		},
	})
	if err != nil {
		logger.Errorf("[HA] failed to start probe, stay standby: %v", err)
		<-h.ctx.Done()
		return
	}
	h.mu.Lock()
	h.prober = prober // Status() 가 다른 고루틴에서 읽는다
	h.startedAt = time.Now()
	h.mu.Unlock()
	logger.Infof("[HA] started: node=%s priority=%d peer=%s preempt=%v vip=%q",
		h.cfg.NodeId, h.priority, h.cfg.HAPeer, h.cfg.Preempt, h.cfg.VIP)

	ticker := time.NewTicker(h.cfg.HAInterval)
	defer ticker.Stop()
	for {
		h.sendHeartbeat(h.currentRole(), h.priority)
		h.evaluate()
		select {
		case <-h.ctx.Done():
			return
		case <-ticker.C:
		case <-h.wake:
		}
	}
}

// Shutdown 은 HA 루프를 멈추고 Standby 로 내려간다. 상대에게는 transition 안에서 drain 전에 알린다.
func (h *HAService) Shutdown() {
	h.cancel()
	<-h.done

	if h.currentRole() == service.RoleActive {
		h.transition(service.RoleStandby, "shutdown")
	}
	if h.ep != nil {
		h.sendHeartbeat(service.RoleStandby, 0) // Standby 노드의 종료, 또는 앞선 알림이 유실된 경우 대비
		h.ep.Shutdown()
	}
	logger.Infoln("[HA] HA goroutine terminated")
}

func (h *HAService) currentRole() service.Role {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.role
}

func (h *HAService) evaluate() {
	alive := h.prober.Reachable()

	h.mu.Lock()
	role, peer, startedAt := h.role, h.peer, h.startedAt
	h.mu.Unlock()
	alive = alive && peer.nodeId != ""

	higher := h.priority > peer.priority ||
		(h.priority == peer.priority && h.cfg.NodeId < peer.nodeId)

	want, reason := role, ""
	switch {
	case !alive:
		if time.Since(startedAt) < h.cfg.HATimeout {
			return // 기동 직후에는 상대 하트비트를 기다린다
		}
		want, reason = service.RoleActive, "peer heartbeat timeout"
	case peer.role == service.RoleActive && role == service.RoleActive:
		if !higher {
			want, reason = service.RoleStandby, "both active, peer has higher priority"
		}
	case peer.role == service.RoleActive:
		if h.cfg.Preempt && higher {
			want, reason = service.RoleActive, "preempt"
		}
	default: // 상대 Standby
		if role != service.RoleActive && higher {
			want, reason = service.RoleActive, "peer is standby and has lower priority"
		}
	}
	if want != role {
		h.transition(want, reason)
	}
}

func (h *HAService) transition(to service.Role, reason string) {
	logger.Warnf("[HA] role change: %s -> %s (%s)", h.currentRole(), to, reason)
	now := time.Now()
	if to == service.RoleActive {
		h.setVIP(true)       // 1. VIP 를 가져오고
		h.lb.SetActive(true) // 2. L4/L7 리스너를 연다
		h.setRole(to, now)
	} else {
		h.setVIP(false) // 1. VIP 를 내려놓고
		h.setRole(to, now)
		if h.ep != nil { // 2. 상대가 바로 Active 가 되도록 알린 뒤
			prio := h.priority
			if h.ctx.Err() != nil { // Shutdown 중
				prio = 0
			}
			h.sendHeartbeat(service.RoleStandby, prio)
		}
		h.lb.SetActive(false) // 3. 리스너를 닫고 기존 연결을 DRAIN_TIMEOUT 까지 기다린다
	}

	eventbus.Publish(event.GetEventBus(), event.TopicSSE, event.NewSseEventHA(&event.HAState{
		NodeId: h.cfg.NodeId,
		Role:   string(to),
		Reason: reason,
		Time:   now.Format(time.DateTime),
	}))
}

func (h *HAService) setRole(role service.Role, since time.Time) {
	h.mu.Lock()
	h.role, h.since = role, since
	h.mu.Unlock()
}

// 하트비트: [magic 4B "LBHA"][ver 1B][role 1B (0:standby 1:active)][priority 1B][idLen 1B][nodeId]
func (h *HAService) sendHeartbeat(role service.Role, priority int) {
	buf := make([]byte, 0, 8+len(h.cfg.NodeId))
	buf = append(buf, heartbeatMagic...)
	r := byte(0)
	if role == service.RoleActive {
		r = 1
	}
	buf = append(buf, heartbeatVersion, r, byte(priority), byte(len(h.cfg.NodeId)))
	buf = append(buf, h.cfg.NodeId...)
	if err := h.ep.SendTo(buf, h.peerAddr); err != nil {
		logger.Debugf("[HA] failed to send heartbeat: %v", err)
	}
}

func (h *HAService) handlePacket(data []byte, src *net.UDPAddr) {
	if len(data) < 8 || !bytes.Equal(data[:4], heartbeatMagic) || data[4] != heartbeatVersion {
		logger.Debugf("[HA] invalid heartbeat from %s", src)
		return
	}
	idLen := int(data[7])
	if len(data) != 8+idLen || idLen == 0 {
		logger.Debugf("[HA] invalid heartbeat length from %s", src)
		return
	}
	p := peerInfo{
		nodeId:   string(data[8:]),
		role:     service.RoleStandby,
		priority: int(data[6]),
		seen:     time.Now(),
	}
	if data[5] == 1 {
		p.role = service.RoleActive
	}
	if p.nodeId == h.cfg.NodeId {
		logger.Warnf("[HA] peer %s has the same NODE_ID %q", src, p.nodeId)
	}

	h.mu.Lock()
	prev := h.peer
	h.peer = p
	h.mu.Unlock()

	if prev.role != p.role || prev.priority != p.priority || prev.nodeId != p.nodeId {
		select {
		case h.wake <- struct{}{}:
		default:
		}
	}
}

// setVIP 는 VIP 를 인터페이스에 추가(up=true, 이어서 GARP 전송)하거나 제거한다.
// VIP 설정이 없으면 아무것도 하지 않는다.
func (h *HAService) setVIP(up bool) {
	if h.exec == nil {
		return
	}

	name, script := "vip_down.sh", fmt.Sprintf(`if ip -o addr show dev %s | grep -q " %s "; then
  ip addr del %s dev %s || exit 1
fi
`, h.cfg.VIPIface, h.cfg.VIP, h.cfg.VIP, h.cfg.VIPIface)
	if up {
		// arping 이 없으면 GARP 는 생략한다 (스위치 ARP 캐시 갱신이 늦어질 수 있음)
		name, script = "vip_up.sh", fmt.Sprintf(`ip addr replace %s dev %s || exit 1
if command -v arping >/dev/null 2>&1; then
  arping -q -U -c 3 -I %s %s || true
fi
`, h.cfg.VIP, h.cfg.VIPIface, h.cfg.VIPIface, h.vipIP)
	}

	ctx, cancel := context.WithTimeout(context.Background(), scriptTimeout)
	defer cancel()
	res, err := h.exec.Execute(ctx, h.cfg.ScriptShell, name, script, true)
	switch {
	case err != nil:
		logger.Errorf("[HA] %s failed: %v", name, err)
	case res.ExitCode != 0:
		logger.Errorf("[HA] %s exit %d: %s", name, res.ExitCode, strings.Join(res.Stderr, " "))
	default:
		logger.Infof("[HA] %s done (vip=%s dev=%s)", name, h.cfg.VIP, h.cfg.VIPIface)
	}
}

func (h *HAService) Status() *service.HAStatus {
	h.mu.Lock()
	defer h.mu.Unlock()
	st := &service.HAStatus{
		Enabled:  h.cfg.HAEnable,
		NodeId:   h.cfg.NodeId,
		Role:     h.role,
		Priority: h.priority,
		Preempt:  h.cfg.Preempt,
		VIP:      h.cfg.VIP,
		Since:    h.since.Format(time.DateTime),
	}
	if !h.cfg.HAEnable {
		return st
	}
	st.Peer = service.PeerStatus{
		Address:   h.cfg.HAPeer,
		Reachable: h.prober != nil && h.prober.Reachable() && h.peer.nodeId != "",
		NodeId:    h.peer.nodeId,
		Role:      h.peer.role,
		Priority:  h.peer.priority,
	}
	if !h.peer.seen.IsZero() {
		st.Peer.LastSeen = h.peer.seen.Format(time.DateTime)
	}
	return st
}
