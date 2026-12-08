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
	SseManager  *sse.SessionManager[uint32, uint32]
	Config      *config.Configuration
}

func NewController(router *gin.Engine, lbService service.LBServiceInterface, haService service.HAServiceInterface,
	authService service.AuthServiceInterface, envService service.EnvServiceInterface,
	sseManager *sse.SessionManager[uint32, uint32], config *config.Configuration) *Controller {

	controller := &Controller{
		Router:      router,
		LBService:   lbService,
		HAService:   haService,
		AuthService: authService,
		EnvService:  envService,
		SseManager:  sseManager,
		Config:      config,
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
	api.PUT("/config", c.HandlePutConfig)
	api.GET("/traffic", c.HandleGetTraffic)
	api.GET("/env", c.HandleGetEnv)
	api.PUT("/env", c.HandlePutEnv)
	api.POST("/restart", c.HandleRestart)

	// 실시간 상태 변경 (event: ha, backend, traffic)
	sseConnect := c.Router.Group("/sse", auth)
	sseConnect.Use(middleware.SSEMiddleware())
	sseConnect.GET("/connect", c.HandleSSEConnect)

	c.Router.Use(middleware.SpaHandlerRoot("build", "index.html"))
}

type statusResponse struct {
	HA *service.HAStatus `json:"ha"`
	LB *service.LBStatus `json:"lb"`
}

// HandleGetStatus 는 HA 역할, 상대 노드, 풀/백엔드 헬스 상태를 돌려준다.
func (c *Controller) HandleGetStatus(ctx *gin.Context) {
	ctx.JSON(http.StatusOK, response.SUCCESS.Add(statusResponse{
		HA: c.HAService.Status(),
		LB: c.LBService.Status(),
	}))
}

func (c *Controller) HandleGetConfig(ctx *gin.Context) {
	ctx.JSON(http.StatusOK, response.SUCCESS.Add(c.LBService.GetSpec()))
}

// HandlePutConfig 는 lb.json 전체를 교체한다. 검증 → 적용 → 파일 저장 순서로 처리한다.
func (c *Controller) HandlePutConfig(ctx *gin.Context) {
	var spec config.LBSpec
	if err := ctx.ShouldBindJSON(&spec); err != nil {
		ctx.Error(httperr.BADREQUEST.Add(err, response.INVAILD_DATA.Add(err.Error())))
		return
	}
	if err := spec.Validate(); err != nil {
		ctx.Error(httperr.BADREQUEST.Add(err, response.INVAILD_DATA.Add(err.Error())))
		return
	}
	if err := c.LBService.UpdateSpec(&spec); err != nil {
		ctx.Error(httperr.INNER_ERROR.Add(err, response.FAIL.Add(err.Error())))
		return
	}
	logger.Warnf("[REST] lb config changed, remote: %s", ctx.ClientIP())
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
