package route

import (
	"github.com/gin-gonic/gin"
	"github.com/hashrace/bet-server/internal/handler"
	"github.com/hashrace/bet-server/internal/middleware"
)

// RegisterTransactionRoutes 注册账变相关的路由
func RegisterTransactionRoutes(rg *gin.RouterGroup, h *handler.TransactionHandler, m *middleware.Middleware) {
	group := rg.Group("/transaction").Use(m.JWT())
	{
		group.POST("/list", h.List)
	}
}
