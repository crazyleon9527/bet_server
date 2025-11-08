package route

import (
	"github.com/gin-gonic/gin"
	"github.com/hashrace/bet-server/internal/handler"
)

// RegisterAdminRoutes 注册所有后台管理相关的路由
func RegisterAdminRoutes(rg *gin.RouterGroup, h *handler.PartnerAdminHandler, h2 *handler.AdminHandler) {
	adminGroup := rg.Group("/admin")
	triggerGroup := adminGroup.Group("/trigger")
	{
		triggerGroup.POST("/create-topics", h2.TriggerCreateTopics)
		triggerGroup.POST("/resolve-topics", h2.TriggerResolveTopics)
	}

	partnerGroup := adminGroup.Group("/partner")
	{
		partnerGroup.POST("/credit", h.Credit)
		partnerGroup.POST("/debit", h.Debit)
	}
}
