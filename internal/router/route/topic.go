package route

import (
	"github.com/gin-gonic/gin"
	"github.com/hashrace/bet-server/internal/handler"
	"github.com/hashrace/bet-server/internal/middleware"
)

// RegisterTopicRoutes 注册话题路由分组
func RegisterTopicRoutes(rg *gin.RouterGroup, h *handler.TopicHandler, mw *middleware.Middleware) {

	topicGroup := rg.Group("/topic")
	{
		topicGroup.POST("/list-hot", mw.JWTAuthOptional(), h.Hot)
		topicGroup.POST("/list-new", mw.JWTAuthOptional(), h.New)
		topicGroup.POST("/list", mw.JWTAuthOptional(), h.List)
		topicGroup.POST("/view", mw.JWTAuthOptional(), h.View)
		topicGroup.POST("/parents", h.ListParents)
		topicGroup.POST("/categories", h.TopicCategories)
		topicGroup.POST("/kline", h.Kline)
		topicGroup.POST("/holders", h.ListHolders)
		topicGroup.POST("/open-orders", h.ListOpenOrders)
	}
}
