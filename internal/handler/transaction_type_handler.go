package handler

import (
	"github.com/gin-gonic/gin"
	"github.com/hashrace/bet-server/internal/service/query"
	"github.com/hashrace/bet-server/pkg/response"
	"go.uber.org/zap"
)

// TransactionTypeHandler 结构体
type TransactionTypeHandler struct {
	logger  *zap.Logger
	service query.TransactionTypeService
}

// NewTransactionTypeHandler 的构造函数
func NewTransactionTypeHandler(logger *zap.Logger, service query.TransactionTypeService) *TransactionTypeHandler {
	return &TransactionTypeHandler{logger: logger, service: service}
}

// List 返回所有账变类型的列表
// @Summary      获取账变类型列表
// @Description  返回系统中定义的所有账变类型，可用于前端筛选菜单或数据映射。
// @Tags         账变 (Transaction)
// @Produce      json
// @Success      200 {object} response.Response{data=[]entity.TransactionType} "成功响应"
// @Failure      500 {object} response.Response "服务器内部错误"
// @Router       /api/transaction/types [post]
func (h *TransactionTypeHandler) List(c *gin.Context) {
	list, err := h.service.List(c.Request.Context())
	if err != nil {
		h.logger.Error("获取账变类型列表失败", zap.Error(err))
		response.Error(c, response.ErrorCode, "获取数据失败")
		return
	}
	response.Success(c, list)
}
