package middleware

import (
	"github.com/gin-gonic/gin"
	"github.com/hashrace/bet-server/pkg/logger"
	"go.uber.org/zap"
)

// LoggerMiddleware 接收一个 logger 实例，并返回一个 Gin 中间件。
// 这个中间件会将 logger 注入到请求的上下文中。
func LoggerMiddleware(log *zap.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {

		// 将 logger 实例存入 context
		ctx := logger.ToContext(c.Request.Context(), log)

		// 使用带有 logger 的新 context 替换原有的 context
		c.Request = c.Request.WithContext(ctx)

		// 继续处理请求
		c.Next()
	}
}
