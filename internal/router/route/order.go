package route

import (
	"github.com/gin-gonic/gin"
	"github.com/hashrace/bet-server/internal/handler"
	"github.com/hashrace/bet-server/internal/middleware"
)

// RegisterOrderQueryRoutes 注册订单查询相关的路由
func RegisterOrderQueryRoutes(rg *gin.RouterGroup, h *handler.OrderQueryHandler, m *middleware.Middleware) {
	group := rg.Group("/order").Use(m.JWT())
	{
		group.POST("/list/open", h.ListOpenOrders)
		group.POST("/list/history", h.ListHistoryOrders)
	}
}
