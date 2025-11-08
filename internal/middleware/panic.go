package middleware

import (
	"fmt"
	"github.com/gin-gonic/gin"
	"github.com/hashrace/bet-server/internal/app/constant"
	"github.com/hashrace/bet-server/pkg/logger"
	"go.uber.org/zap"
	"net/http"
	"runtime/debug"
)

// RecoverMiddleware 捕获 panic 并输出日志，同时返回统一的错误响应
func RecoverMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		defer func() {
			if r := recover(); r != nil {
				ctx := c.Request.Context()

				// 構造錯誤信息
				var errMsg string
				switch val := r.(type) {
				case string:
					errMsg = val
				case error:
					errMsg = val.Error()
				default:
					errMsg = fmt.Sprintf("%v", val)
				}

				stack := string(debug.Stack())
				logger.Error(ctx, "Recover from panic",
					zap.String("error", errMsg),
					zap.String("path", c.Request.URL.Path),
					zap.String("method", c.Request.Method),
					zap.String("client_ip", c.ClientIP()),
					zap.String("stack", stack),
				)

				respDetail := "服务器内部错误，请联系管理员"
				if gin.Mode() == gin.DebugMode {
					respDetail = errMsg
				}

				// 獲取 request_id 用於返回給客戶端
				requestID, _ := c.Get(constant.RequestIdKey)
				c.AbortWithStatusJSON(http.StatusInternalServerError, gin.H{
					"code":       http.StatusInternalServerError,
					"message":    "Internal Server Error",
					"request_id": requestID,
					"detail":     respDetail,
				})
			}
		}()

		c.Next()
	}
}
