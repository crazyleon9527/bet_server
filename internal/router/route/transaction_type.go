package route

import (
	"github.com/gin-gonic/gin"
	"github.com/hashrace/bet-server/internal/handler"
)

// RegisterTransactionTypeRoutes 注册账变类型相关的路由
func RegisterTransactionTypeRoutes(rg *gin.RouterGroup, h *handler.TransactionTypeHandler) {
	group := rg.Group("/transaction")
	{
		group.POST("/types", h.List)
	}
}
