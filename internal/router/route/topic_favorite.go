package route

import (
	"github.com/gin-gonic/gin"
	"github.com/hashrace/bet-server/internal/handler"
	"github.com/hashrace/bet-server/internal/middleware"
)

// RegisterFavoriteRoutes 注册收藏相关的路由
// 这些路由与话题(topic)相关联，并需要用户认证
func RegisterFavoriteRoutes(rg *gin.RouterGroup, h *handler.TopicFavoriteHandler, mw *middleware.Middleware) {
	favGroup := rg.Group("/topic/favorite")
	favGroup.Use(mw.JWT())
	{
		favGroup.POST("/add", h.Favorite)
		favGroup.POST("/remove", h.Unfavorite)
	}
}
