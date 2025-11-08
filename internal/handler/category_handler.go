package handler

import (
	"github.com/gin-gonic/gin"
	"github.com/hashrace/bet-server/internal/service/query"
	"github.com/hashrace/bet-server/pkg/response"
	"go.uber.org/zap"
)

// CategoryHandler 负责处理与话题分类相关的 HTTP 请求
type CategoryHandler struct {
	logger          *zap.Logger
	categoryService query.CategoryService
}

// NewCategoryHandler 是 CategoryHandler 的构造函数
func NewCategoryHandler(logger *zap.Logger, categoryService query.CategoryService) *CategoryHandler {
	return &CategoryHandler{
		logger:          logger,
		categoryService: categoryService,
	}
}

func (h *CategoryHandler) List(c *gin.Context) {

	// 调用 Service 层获取数据
	list, err := h.categoryService.ListActive(c.Request.Context())
	if err != nil {
		h.logger.Error("获取话题分类列表失败", zap.Error(err))
		response.Error(c, response.ErrorCode, "获取数据失败")
		return
	}

	// 成功返回分类列表
	response.Success(c, list)
}
