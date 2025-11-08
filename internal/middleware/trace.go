package middleware

import (
	"context"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/hashrace/bet-server/internal/app/constant"
	"github.com/hashrace/bet-server/pkg/logger"
	"go.uber.org/zap"
	"time"
)

// TraceMiddleware 用于注入 trace_id 并记录请求元数据
func TraceMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {

		traceID := c.GetHeader("X-Request-ID")
		if traceID == "" {
			traceID = uuid.New().String()
		}

		// 1. 存入 Gin 的 key-value, 方便在当前请求的任何地方获取
		c.Set(constant.RequestIdKey, traceID)

		// 2. 存入标准的 context.Context, 方便传递给后续的 service 和 dao 层
		ctx := context.WithValue(c.Request.Context(), logger.TraceIDKey, traceID)
		c.Request = c.Request.WithContext(ctx)

		// 设置到响应头，方便前端或客户端追踪
		c.Header("X-Request-ID", traceID)

		// 记录请求开始时间
		startTime := time.Now()

		// 执行后续的处理程序
		c.Next()

		// 请求处理耗时
		latency := time.Since(startTime)

		// 从上下文中获取可能存在的用户信息（例如，在登录验证中间件中注入的）
		var userID interface{}
		if uid, exists := c.Get("user_id"); exists {
			userID = uid
		}

		// --- 新增：从上下文中获取脱敏后的请求体 ---
		var requestBody interface{}
		if body, exists := c.Get(constant.PostBodyKey); exists {
			requestBody = body
		}

		// 使用我们封装好的、支持上下文的 logger
		logger.Info(c.Request.Context(), "HTTP Access Log",
			zap.String("method", c.Request.Method),
			zap.String("path", c.Request.URL.Path),
			zap.Int("status_code", c.Writer.Status()),
			zap.Duration("latency", latency),
			zap.String("client_ip", c.ClientIP()),
			zap.Any("user_id", userID),
			zap.String("user_agent", c.Request.UserAgent()),
			zap.Int("response_size", c.Writer.Size()),
			zap.Any("request_body", requestBody),
		)
	}
}
