package middleware

import (
	"fmt"
	"github.com/gin-gonic/gin"
	"github.com/hashrace/bet-server/internal/app/constant"
	"github.com/hashrace/bet-server/internal/service/core"
	"github.com/hashrace/bet-server/pkg/jwt"
	"github.com/hashrace/bet-server/pkg/response"
	"net/http"
	"strings"
)

// Middleware 结构体，作为所有中间件方法的容器
type Middleware struct {
	jwt         *jwt.JWT
	userService core.UserService
}

// NewMiddleware 是 Middleware 的构造函数
func NewMiddleware(jwt *jwt.JWT, userService core.UserService) *Middleware {
	return &Middleware{
		jwt:         jwt,
		userService: userService,
	}
}

// JWT 是一个 JWT 认证的中间件方法
func (m *Middleware) JWT() gin.HandlerFunc {
	return func(c *gin.Context) {
		authHeader := c.GetHeader("Authorization")
		if authHeader == "" {
			response.Error(c, http.StatusUnauthorized, "请求未携带 token，无权限访问")
			c.Abort()
			return
		}

		parts := strings.SplitN(authHeader, " ", 2)
		if !(len(parts) == 2 && parts[0] == "Bearer") {
			response.Error(c, http.StatusUnauthorized, "Token 格式不正确")
			c.Abort()
			return
		}

		tokenString := parts[1]
		claims, err := m.jwt.ParseToken(tokenString)
		if err != nil || claims == nil {
			response.Error(c, http.StatusUnauthorized, "Token 无效或已过期")
			c.Abort()
			return
		}

		// --- 将所有重要的用户信息存入上下文 ---
		c.Set(constant.ClaimsKey, claims)
		c.Set(constant.UserIDKey, claims.UserID)
		c.Set(constant.UsernameKey, claims.Username)
		c.Set(constant.NicknameKey, claims.Nickname)
		c.Set(constant.UserTypeKey, claims.UserType)
		c.Set(constant.PartnerIDKey, claims.PartnerID)

		fmt.Printf("--------------------------%v", claims.UserID)
		fmt.Printf("--------------------------%v", claims.Username)
		fmt.Printf("--------------------------%v", claims.Nickname)
		fmt.Printf("--------------------------%v", claims.UserType)
		fmt.Printf("--------------------------%v", claims.PartnerID)

		// --- 用户同步逻辑 ---
		_, err = m.userService.FindOrCreateByClaims(c.Request.Context(), claims)
		if err != nil {
			response.Error(c, http.StatusInternalServerError, "同步用户信息失败")
			c.Abort()
			return
		}

		c.Next()
	}
}

// JWTAuthOptional 是一个 JWT 认证的中间件方法，兼容无需认证
func (m *Middleware) JWTAuthOptional() gin.HandlerFunc {
	return func(c *gin.Context) {
		authHeader := c.GetHeader("Authorization")
		// 1. 如果没有 Authorization 头，直接视为匿名用户并继续
		if authHeader == "" {
			c.Next()
			return
		}

		parts := strings.SplitN(authHeader, " ", 2)
		// 2. 如果 Authorization 头格式不正确，同样视为匿名用户
		if !(len(parts) == 2 && parts[0] == "Bearer") {
			c.Next()
			return
		}

		tokenString := parts[1]
		claims, err := m.jwt.ParseToken(tokenString)
		// 3. 如果 Token 解析失败（例如过期、签名错误），也视为匿名用户
		if err != nil || claims == nil {
			c.Next()
			return
		}

		// --- Token有效，执行与强制JWT中间件相同的用户信息注入和同步逻辑 ---

		// 4. 将所有重要的用户信息存入上下文
		c.Set(constant.ClaimsKey, claims)
		c.Set(constant.UserIDKey, claims.UserID)
		c.Set(constant.UsernameKey, claims.Username)
		c.Set(constant.NicknameKey, claims.Nickname)
		c.Set(constant.UserTypeKey, claims.UserType)
		c.Set(constant.PartnerIDKey, claims.PartnerID)

		// 5. 执行用户同步逻辑
		_, err = m.userService.FindOrCreateByClaims(c.Request.Context(), claims)
		if err != nil {
			// 在可选认证中，如果同步失败，我们只记录日志而不中断请求，以保证接口可用性
			// 实际项目中可以根据业务需求决定是否中断
			fmt.Printf("Optional auth: sync user info failed, user will be treated as anonymous. Error: %v\n", err)
			c.Next()
			return
		}

		// 6. 所有操作成功，继续处理请求
		c.Next()
	}
}
