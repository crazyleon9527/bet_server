package route

import (
	"github.com/gin-gonic/gin"
	"github.com/hashrace/bet-server/internal/handler"
)

// RegisterCategoryRoutes 注册分类相关的路由
func RegisterCategoryRoutes(rg *gin.RouterGroup, h *handler.CategoryHandler) {
	catGroup := rg.Group("/category")
	{
		catGroup.GET("/list", h.List)
	}
}
