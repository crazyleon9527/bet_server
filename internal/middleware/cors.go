package middleware

import (
	"time"

	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
)

// CORSMiddleware 创建一个CORS中间件，采用更安全的白名单策略。
// allowOrigins: 一个包含所有允许的域名的字符串切片。
func CORSMiddleware(allowOrigins []string) gin.HandlerFunc {
	config := cors.Config{

		// AllowOrigins 是允许访问的域名列表。
		// AllowOrigins: allowOrigins,

		// AllowMethods 是允许的 HTTP 方法。
		AllowMethods: []string{"GET", "POST", "PUT", "DELETE", "PATCH", "OPTIONS"},

		// AllowHeaders 是允许的请求头。
		// Authorization 用于传递认证 token。
		// X-Request-ID 用于传递我们的 trace_id。
		AllowHeaders: []string{"Origin", "Content-Type", "Accept", "Authorization", "X-Request-ID"},

		// ExposeHeaders 是允许前端访问的响应头。
		ExposeHeaders: []string{"Content-Length", "X-Request-ID"},

		// AllowCredentials 允许前端请求携带凭证（如 Cookies）。
		AllowCredentials: true,

		// MaxAge 指定了 preflight 请求的结果可以被缓存多久。
		MaxAge: 12 * time.Hour,
	}

	// 在开发模式下，为了方便调试，可以临时允许所有来源。
	// config.AllowAllOrigins = true //开放跨域
	if gin.Mode() == gin.DebugMode {
		config.AllowAllOrigins = true
	}

	return cors.New(config)
}
