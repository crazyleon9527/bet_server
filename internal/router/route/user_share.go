package route

import (
	"github.com/gin-gonic/gin"
	"github.com/hashrace/bet-server/internal/handler"
	"github.com/hashrace/bet-server/internal/middleware"
)

// RegisterUserShareRoutes 注册用户持仓相关的路由
func RegisterUserShareRoutes(rg *gin.RouterGroup, h *handler.UserShareHandler, mw *middleware.Middleware) {
	userGroup := rg.Group("/user")
	userGroup.Use(mw.JWT())
	{
		userGroup.POST("/share/list", h.ListHoldings)
		userGroup.POST("/share/view", h.GetHoldingDetail)
		userGroup.POST("/share/assets", h.TotalAssets)
	}
}
