package route

import (
	"github.com/gin-gonic/gin"
	"github.com/hashrace/bet-server/internal/handler"
)

// RegisterSystemRoutes 注册系统相关的路由
func RegisterSystemRoutes(rg *gin.RouterGroup, h *handler.SystemHandler) {

	rg.GET("/", h.HealthCheck)
	rg.GET("/health", h.HealthCheck)
	rg.GET("/version", h.Version)

}
