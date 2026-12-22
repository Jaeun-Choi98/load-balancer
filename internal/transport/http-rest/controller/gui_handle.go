package controller

import (
	"net/http"

	"load-balancer/internal/config"
	"load-balancer/internal/service"
	"load-balancer/internal/transport/http-rest/http-utils/httperr"
	"load-balancer/internal/transport/http-rest/middleware"
	"load-balancer/internal/transport/http-rest/response"

	"github.com/Jaeun-Choi98/modules/logger"
	"github.com/gin-gonic/gin"
)

type loginRequest struct {
	Id       string `json:"id" binding:"required"`
	Password string `json:"password" binding:"required"`
}

// HandleLogin 은 관리자 계정을 확인하고 JWT 를 HttpOnly 쿠키로 내려준다.
func (c *Controller) HandleLogin(ctx *gin.Context) {
	var req loginRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		ctx.Error(httperr.BADREQUEST.Add(err, response.INVAILD_DATA.Add("아이디와 비밀번호를 입력해 주세요.")))
		return
	}
	token, err := c.AuthService.Login(req.Id, req.Password)
	if err != nil {
		logger.Warnf("[REST] login failed, id: %q, remote: %s", req.Id, ctx.ClientIP())
		ctx.Error(httperr.UNAUTHORIZED.Add(err, response.INVALID_LOGIN.Add("아이디 또는 비밀번호가 올바르지 않습니다.")))
		return
	}
	c.setSessionCookie(ctx, token, int(config.SessionTTL.Seconds()))
	logger.Infof("[REST] login, id: %s, remote: %s", req.Id, ctx.ClientIP())
	ctx.JSON(http.StatusOK, response.SUCCESS.Add(gin.H{"id": req.Id}))
}

func (c *Controller) HandleLogout(ctx *gin.Context) {
	c.setSessionCookie(ctx, "", -1)
	ctx.JSON(http.StatusOK, response.SUCCESS)
}

// HandleGetMe 는 GUI 가 처음 열릴 때 로그인 상태를 확인하는 용도다.
func (c *Controller) HandleGetMe(ctx *gin.Context) {
	ctx.JSON(http.StatusOK, response.SUCCESS.Add(gin.H{"id": ctx.GetString("adminId")}))
}

func (c *Controller) setSessionCookie(ctx *gin.Context, token string, maxAge int) {
	http.SetCookie(ctx.Writer, &http.Cookie{
		Name:     middleware.SessionCookie,
		Value:    token,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   c.Config.TLS == 1,
		SameSite: http.SameSiteStrictMode,
	})
}

// HandleGetTraffic 은 최근 요청과 최근 오류(최신 것부터)를 돌려준다. 이후 변화는 SSE "traffic" 이벤트로 받는다.
func (c *Controller) HandleGetTraffic(ctx *gin.Context) {
	requests, errors := c.LBService.RecentRequests()
	ctx.JSON(http.StatusOK, response.SUCCESS.Add(gin.H{"requests": requests, "errors": errors}))
}

func (c *Controller) HandleGetEnv(ctx *gin.Context) {
	env, err := c.EnvService.Get()
	if err != nil {
		ctx.Error(httperr.INNER_ERROR.Add(err, response.FAIL.Add(err.Error())))
		return
	}
	ctx.JSON(http.StatusOK, response.SUCCESS.Add(env))
}

type putEnvRequest struct {
	Sections []service.EnvSection `json:"sections"`
}

// HandlePutEnv 는 env.ini 를 저장한다. 적용은 재시작(POST /api/restart) 후에 된다.
func (c *Controller) HandlePutEnv(ctx *gin.Context) {
	var req putEnvRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		ctx.Error(httperr.BADREQUEST.Add(err, response.INVAILD_DATA.Add(err.Error())))
		return
	}
	if err := c.EnvService.Update(req.Sections); err != nil {
		ctx.Error(httperr.BADREQUEST.Add(err, response.INVAILD_DATA.Add(err.Error())))
		return
	}
	logger.Warnf("[REST] env.ini changed, remote: %s", ctx.ClientIP())
	env, err := c.EnvService.Get()
	if err != nil {
		ctx.Error(httperr.INNER_ERROR.Add(err, response.FAIL.Add(err.Error())))
		return
	}
	ctx.JSON(http.StatusOK, response.SUCCESS.Add(env))
}

// HandleRestart 는 응답을 보낸 뒤 앱을 다시 띄운다. (env.ini 를 다시 읽는다)
// Active 노드라면 재시작하는 동안 상대 노드가 Active 를 이어받는다.
func (c *Controller) HandleRestart(ctx *gin.Context) {
	logger.Warnf("[REST] restart requested, remote: %s", ctx.ClientIP())
	ctx.JSON(http.StatusOK, response.SUCCESS)
	c.EnvService.Restart()
}
