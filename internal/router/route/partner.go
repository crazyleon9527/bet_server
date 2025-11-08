package route

import (
	"github.com/gin-gonic/gin"
	"github.com/hashrace/bet-server/internal/handler"
)

// RegisterPartnerOrderRoutes 接入商用户买卖相关路由
func RegisterPartnerOrderRoutes(rg *gin.RouterGroup, partnerAuthHandler *handler.PartnerAuthHandler, partnerOrderHandler *handler.PartnerOrderHandler, partnerShareHandler *handler.PartnerShareHandler) {
	partnerGroup := rg.Group("/partner")
	{
		// 认证接口
		partnerGroup.POST("/auth", partnerAuthHandler.Authenticate)

		// 订单接口
		orderGroup := partnerGroup.Group("/order")
		{
			orderGroup.POST("/create", partnerOrderHandler.Create)
			orderGroup.POST("/cancel", partnerOrderHandler.Cancel)
		}

		// 份额操作接口
		shareGroup := partnerGroup.Group("/share")
		{
			shareGroup.POST("/split", partnerShareHandler.Split)
			shareGroup.POST("/merge", partnerShareHandler.Merge)
		}
	}
}
