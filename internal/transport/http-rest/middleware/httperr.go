package middleware

import (
	"load-balancer/internal/transport/http-rest/http-utils/httperr"

	"github.com/Jaeun-Choi98/modules/logger"
	"github.com/gin-gonic/gin"
)

func ErrorMiddleware() gin.HandlerFunc {
	return func(ctx *gin.Context) {
		ctx.Next()
		for _, ctxErr := range ctx.Errors {
			if err, ok := ctxErr.Err.(*httperr.HttpError); ok {
				// if err.Code == http.StatusInternalServerError {
				// 	logger.Infoln(err.ErrMsg)
				// }
				if err.ErrMsg != "" {
					logger.Infof("[REST] error message: %s", err.ErrMsg)
				}
				if err.BaseResponse != nil {
					logger.Infof("[REST] result code: %d", err.BaseResponse.Result)
				}
				ctx.JSON(err.Code, err.BaseResponse)
			}
		}
	}
}
