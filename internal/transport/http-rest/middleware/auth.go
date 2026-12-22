package middleware

import (
	"errors"
	"strings"

	"load-balancer/internal/service"
	"load-balancer/internal/transport/http-rest/http-utils/httperr"
	"load-balancer/internal/transport/http-rest/response"

	"github.com/gin-gonic/gin"
)

// SessionCookie 는 로그인 JWT 를 담는 쿠키 이름이다. (HttpOnly, 스크립트에서 읽을 수 없다)
const SessionCookie = "lb_session"

// AuthMiddleware 는 세션 쿠키(GUI) 또는 Authorization: Bearer 헤더(상대 노드)의 JWT 를 검증한다.
// 실패하면 result INVALID_TOKEN 으로 응답한다.
func AuthMiddleware(auth service.AuthServiceInterface) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		token, err := ctx.Cookie(SessionCookie)
		if bearer, ok := strings.CutPrefix(ctx.GetHeader("Authorization"), "Bearer "); ok {
			token, err = bearer, nil
		}
		if err == nil {
			var id string
			if id, err = auth.Verify(token); err == nil {
				ctx.Set("adminId", id)
				ctx.Next()
				return
			}
		} else {
			err = errors.New("no session cookie")
		}
		ctx.Error(httperr.UNAUTHORIZED.Add(err, response.INVALID_TOKEN))
		ctx.Abort()
	}
}
