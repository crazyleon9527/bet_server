package route

import (
	"github.com/gin-gonic/gin"
	"github.com/hashrace/bet-server/internal/handler"
	"github.com/hashrace/bet-server/internal/middleware"
)

// RegisterTradeQueryRoutes 注册成交数据
func RegisterTradeQueryRoutes(rg *gin.RouterGroup, h *handler.TradeQueryHandler, mw *middleware.Middleware) {
	group := rg.Group("/trade")
	{
		group.POST("/list", h.List)
		group.POST("/history", mw.JWT(), h.History)
	}
}
