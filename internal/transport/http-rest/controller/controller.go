package controller

import (
	"errors"
	"net/http"
	"strconv"

	"load-balancer/internal/config"
	"load-balancer/internal/service"
	"load-balancer/internal/transport/http-rest/http-utils/httperr"
	"load-balancer/internal/transport/http-rest/middleware"
	"load-balancer/internal/transport/http-rest/response"

	"github.com/Jaeun-Choi98/modules/logger"
	"github.com/Jaeun-Choi98/modules/sse"
	"github.com/gin-gonic/gin"
)

type Controller struct {
	Router      *gin.Engine
	LBService   service.LBServiceInterface
	HAService   service.HAServiceInterface
	AuthService service.AuthServiceInterface
	EnvService  service.EnvServiceInterface
	// ClusterService 는 상대 노드와의 설정 동기화, 상대 노드 env.ini 를 담당한다
	ClusterService service.ClusterServiceInterface
	SseManager     *sse.SessionManager[uint32, uint32]
	Config         *config.Configuration
}

func NewController(router *gin.Engine, lbService service.LBServiceInterface, haService service.HAServiceInterface,
	authService service.AuthServiceInterface, envService service.EnvServiceInterface, clusterService service.ClusterServiceInterface,
	sseManager *sse.SessionManager[uint32, uint32], config *config.Configuration) *Controller {

	controller := &Controller{
		Router:         router,
		LBService:      lbService,
		HAService:      haService,
		AuthService:    authService,
		EnvService:     envService,
		ClusterService: clusterService,
		SseManager:     sseManager,
		Config:         config,
	}
	controller.RoutePath()
	return controller
}

func (c *Controller) RoutePath() {
	c.Router.Use(middleware.LogMiddleware())
	c.Router.Use(middleware.ErrorMiddleware())
	c.Router.Use(middleware.NewCORSMiddleware(c.Config.Cors, true))

	// 로그인 외의 관리 API 와 SSE 는 로그인(세션 쿠키)이 필요하다
	c.Router.POST("/api/login", c.HandleLogin)
	auth := middleware.AuthMiddleware(c.AuthService)

	// 로그 레벨 / 덤프 여부 조회 및 실행 중 변경 ( 재기동 시 env.ini 값으로 복귀 )
	// ex) curl -b 'lb_session=<토큰>' 'host/log-config?level=debug&dump=false'
	c.Router.GET("/log-config", auth, c.HandleGetLogConfig)

	api := c.Router.Group("/api", auth)
	api.POST("/logout", c.HandleLogout)
	api.GET("/me", c.HandleGetMe)
	api.GET("/status", c.HandleGetStatus)
	api.GET("/config", c.HandleGetConfig)
	api.PUT("/config", c.HandlePutConfig) // HA + PEER_API 구성이면 상대 노드에도 반영
	api.POST("/config/push", c.HandlePushConfig)
	api.GET("/traffic", c.HandleGetTraffic)
	api.GET("/env", c.HandleGetEnv)
	api.PUT("/env", c.HandlePutEnv) // 이 노드만 저장
	api.POST("/restart", c.HandleRestart)
	api.PUT("/cluster/env", c.HandlePutClusterEnv) // 두 노드 함께 저장 (양쪽 검사 후)

	// 상대 노드 env.ini 조회, 재시작 (이 노드가 상대 노드 API 를 대신 호출)
	api.GET("/peer/env", c.HandleGetPeerEnv)
	api.POST("/peer/restart", c.HandleRestartPeer)

	// 상대 노드가 호출하는 API. 이 노드에만 적용하고 다시 상대를 부르지 않는다
	api.GET("/node/info", c.HandleNodeInfo)
	api.POST("/node/config/validate", c.HandleNodeValidateConfig)
	api.POST("/node/env/validate", c.HandleNodeValidateEnv)
	api.PUT("/node/config", c.HandleNodePutConfig)

	// 실시간 상태 변경 (event: ha, backend, traffic)
	sseConnect := c.Router.Group("/sse", auth)
	sseConnect.Use(middleware.SSEMiddleware())
	sseConnect.GET("/connect", c.HandleSSEConnect)

	c.Router.Use(middleware.SpaHandlerRoot("build", "index.html"))
}

type statusResponse struct {
	HA      *service.HAStatus      `json:"ha"`
	LB      *service.LBStatus      `json:"lb"`
	Cluster *service.ClusterStatus `json:"cluster"`
}

// HandleGetStatus 는 HA 역할, 상대 노드, 풀/백엔드 헬스 상태를 돌려준다.
func (c *Controller) HandleGetStatus(ctx *gin.Context) {
	ctx.JSON(http.StatusOK, response.SUCCESS.Add(statusResponse{
		HA:      c.HAService.Status(),
		LB:      c.LBService.Status(),
		Cluster: c.ClusterService.Status(),
	}))
}

func (c *Controller) HandleGetConfig(ctx *gin.Context) {
	ctx.JSON(http.StatusOK, response.SUCCESS.Add(c.LBService.GetSpec()))
}

// HandleGetLogConfig 는 현재 로그 레벨/덤프 여부를 돌려준다.
// 쿼리를 주면 그 값만 바꾼 뒤 돌려준다 (curl 로 쓰기 쉽게 GET 으로 둔다).
//
//	GET /log-config                      조회
//	GET /log-config?level=debug          레벨 변경 (debug/info/warn/error)
//	GET /log-config?dump=false           덤프 끄기
//
// 잘못된 값이 하나라도 있으면 아무것도 바꾸지 않는다.
func (t *Controller) HandleGetLogConfig(c *gin.Context) {
	levelStr, hasLevel := c.GetQuery("level")
	dumpStr, hasDump := c.GetQuery("dump")

	var level logger.Level
	var dump bool
	var err error
	if hasLevel {
		if level, err = logger.ParseLevel(levelStr); err != nil {
			c.Error(httperr.BADREQUEST.Add(err, response.INVAILD_DATA))
			return
		}
	}
	if hasDump {
		if dump, err = strconv.ParseBool(dumpStr); err != nil {
			c.Error(httperr.BADREQUEST.Add(errors.New("invalid dump value: "+dumpStr), response.INVAILD_DATA))
			return
		}
	}

	if hasLevel {
		logger.SetLevel(level)
	}
	if hasDump {
		logger.SetDump(dump)
	}

	cur := gin.H{"level": logger.GetLevel().String(), "dump": logger.IsDumpEnabled()}
	if hasLevel || hasDump {
		logger.Warnf("[REST] log config changed: level=%v, dump=%v, remote: %s", cur["level"], cur["dump"], c.ClientIP())
	}
	c.JSON(http.StatusOK, response.SUCCESS.Add(cur))
}
