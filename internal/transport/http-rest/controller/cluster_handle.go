package controller

import (
	"errors"
	"net/http"

	"load-balancer/internal/config"
	"load-balancer/internal/service"
	"load-balancer/internal/transport/http-rest/http-utils/httperr"
	"load-balancer/internal/transport/http-rest/response"

	"github.com/Jaeun-Choi98/modules/logger"
	"github.com/gin-gonic/gin"
)

// clusterError 는 검사 실패(이 노드/상대 노드)는 400, 그 밖의 실패(적용, 상대 연결)는 500 으로 응답한다.
func clusterError(ctx *gin.Context, err error) {
	var ice *service.InvalidConfigError
	if errors.As(err, &ice) {
		ctx.Error(httperr.BADREQUEST.Add(err, response.INVAILD_DATA.Add(err.Error())))
		return
	}
	ctx.Error(httperr.INNER_ERROR.Add(err, response.FAIL.Add(err.Error())))
}

// HandlePutConfig 는 lb.json 전체를 교체한다. HA + PEER_API 구성이면 상대 노드에도 반영한다.
// 양쪽 검사 → 이 노드 적용 → 상대 노드 적용 순서이며, 상대에 반영하지 못한 이유는 data.peer.error 에 담는다.
func (c *Controller) HandlePutConfig(ctx *gin.Context) {
	var spec config.LBSpec
	if err := ctx.ShouldBindJSON(&spec); err != nil {
		ctx.Error(httperr.BADREQUEST.Add(err, response.INVAILD_DATA.Add(err.Error())))
		return
	}
	res, err := c.ClusterService.SaveConfig(&spec)
	if err != nil {
		clusterError(ctx, err)
		return
	}
	logger.Warnf("[REST] lb config changed (peer synced: %v), remote: %s", res.Peer.Synced, ctx.ClientIP())
	ctx.JSON(http.StatusOK, response.SUCCESS.Add(res))
}

// HandlePushConfig 는 이 노드의 현재 lb.json 을 상대 노드에 보낸다. (두 노드 설정이 다를 때 GUI 에서 사용)
func (c *Controller) HandlePushConfig(ctx *gin.Context) {
	if err := c.ClusterService.PushConfig(); err != nil {
		clusterError(ctx, err)
		return
	}
	logger.Warnf("[REST] lb config pushed to peer, remote: %s", ctx.ClientIP())
	ctx.JSON(http.StatusOK, response.SUCCESS)
}

// ---- 상대 노드가 호출하는 API (이 노드에만 적용, 다시 상대를 부르지 않는다) ----

func (c *Controller) HandleNodeInfo(ctx *gin.Context) {
	ctx.JSON(http.StatusOK, response.SUCCESS.Add(c.ClusterService.NodeInfo()))
}

func (c *Controller) HandleNodeValidateConfig(ctx *gin.Context) {
	var spec config.LBSpec
	if err := ctx.ShouldBindJSON(&spec); err != nil {
		ctx.Error(httperr.BADREQUEST.Add(err, response.INVAILD_DATA.Add(err.Error())))
		return
	}
	if err := spec.Validate(); err != nil {
		ctx.Error(httperr.BADREQUEST.Add(err, response.INVAILD_DATA.Add(err.Error())))
		return
	}
	ctx.JSON(http.StatusOK, response.SUCCESS)
}

func (c *Controller) HandleNodeValidateEnv(ctx *gin.Context) {
	var req putEnvRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		ctx.Error(httperr.BADREQUEST.Add(err, response.INVAILD_DATA.Add(err.Error())))
		return
	}
	if err := c.EnvService.Validate(req.Sections); err != nil {
		ctx.Error(httperr.BADREQUEST.Add(err, response.INVAILD_DATA.Add(err.Error())))
		return
	}
	ctx.JSON(http.StatusOK, response.SUCCESS)
}

func (c *Controller) HandleNodePutConfig(ctx *gin.Context) {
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
	logger.Warnf("[REST] lb config changed by %s, remote: %s", ctx.GetString("adminId"), ctx.ClientIP())
	ctx.JSON(http.StatusOK, response.SUCCESS)
}

// ---- env.ini (브라우저 → 이 노드 → 상대 노드) ----

func (c *Controller) HandleGetPeerEnv(ctx *gin.Context) {
	env, err := c.ClusterService.PeerEnv()
	if err != nil {
		clusterError(ctx, err)
		return
	}
	ctx.JSON(http.StatusOK, response.SUCCESS.Add(env))
}

type putClusterEnvRequest struct {
	Self []service.EnvSection `json:"self"` // null 이면 이 노드는 저장하지 않는다
	Peer []service.EnvSection `json:"peer"` // null 이면 상대 노드는 저장하지 않는다
}

// HandlePutClusterEnv 는 이 노드와 상대 노드의 env.ini 를 함께 저장한다. (양쪽 검사 → 이 노드 → 상대 노드)
// 공통 키를 한쪽에만 저장하는 일이 없도록 어느 쪽이든 검사에 실패하면 아무 데도 저장하지 않는다.
func (c *Controller) HandlePutClusterEnv(ctx *gin.Context) {
	var req putClusterEnvRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		ctx.Error(httperr.BADREQUEST.Add(err, response.INVAILD_DATA.Add(err.Error())))
		return
	}
	res, err := c.ClusterService.SaveEnv(req.Self, req.Peer)
	if err != nil {
		clusterError(ctx, err)
		return
	}
	logger.Warnf("[REST] env.ini changed (self: %v, peer: %v), remote: %s", res.Self != nil, res.Peer != nil, ctx.ClientIP())
	ctx.JSON(http.StatusOK, response.SUCCESS.Add(res))
}

func (c *Controller) HandleRestartPeer(ctx *gin.Context) {
	if err := c.ClusterService.RestartPeer(); err != nil {
		clusterError(ctx, err)
		return
	}
	logger.Warnf("[REST] peer restart requested, remote: %s", ctx.ClientIP())
	ctx.JSON(http.StatusOK, response.SUCCESS)
}
