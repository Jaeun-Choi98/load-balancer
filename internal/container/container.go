package container

import (
	"context"

	"load-balancer/internal/config"
	"load-balancer/internal/event"
	authservice "load-balancer/internal/service/auth-service"
	clusterservice "load-balancer/internal/service/cluster-service"
	envservice "load-balancer/internal/service/env-service"
	haservice "load-balancer/internal/service/ha-service"
	lbservice "load-balancer/internal/service/lb-service"
	rest "load-balancer/internal/transport/http-rest"
	"load-balancer/internal/transport/http-rest/controller"
	"load-balancer/internal/transport/proxy"

	"github.com/Jaeun-Choi98/modules/eventbus"
	"github.com/Jaeun-Choi98/modules/sse"
	"github.com/gin-gonic/gin"
)

var container *Container

type Container struct {
	Config     *config.Configuration
	EventBus   *eventbus.EventBus
	DataPlane  *proxy.Manager
	LBService  *lbservice.LBService
	HAService  *haservice.HAService
	Cluster    *clusterservice.ClusterService
	SseManager *sse.SessionManager[uint32, uint32]
	Controller *controller.Controller
	RESTServer *rest.RESTServer
}

func NewContainer(config *config.Configuration) error {

	if container != nil {
		return nil
	}

	eb := eventbus.NewEventBus(context.Background())
	event.SetEventBus(eb)

	dataPlane := proxy.NewManager(config)
	lbService, err := lbservice.NewLBService(config, dataPlane)
	if err != nil {
		eb.Close()
		return err
	}

	haService, err := haservice.NewHAService(config, lbService)
	if err != nil {
		eb.Close()
		return err
	}

	authService := authservice.NewAuthService()
	envService := envservice.NewEnvService()
	clusterService := clusterservice.NewClusterService(config, lbService, haService, authService, envService)

	gin.SetMode(gin.ReleaseMode)
	sseManager := sse.NewSessionManager[uint32, uint32]()
	controller := controller.NewController(gin.New(), lbService, haService,
		authService, envService, clusterService, sseManager, config)
	rest := rest.NewRESTServer(*controller, config)

	container = &Container{
		Config:     config,
		EventBus:   eb,
		DataPlane:  dataPlane,
		LBService:  lbService,
		HAService:  haService,
		Cluster:    clusterService,
		SseManager: sseManager,
		Controller: controller,
		RESTServer: rest,
	}

	return nil
}

func GetConfig() *config.Configuration {
	return container.Config
}

func GetLBService() *lbservice.LBService {
	return container.LBService
}

func GetHAService() *haservice.HAService {
	return container.HAService
}

func GetClusterService() *clusterservice.ClusterService {
	return container.Cluster
}

func GetSseManager() *sse.SessionManager[uint32, uint32] {
	return container.SseManager
}

func GetRESTServer() *rest.RESTServer {
	return container.RESTServer
}

func DelContainer() {
	container = nil
}
