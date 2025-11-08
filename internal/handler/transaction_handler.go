package handler

import (
	"github.com/gin-gonic/gin"
	"github.com/hashrace/bet-server/internal/app/constant"
	"github.com/hashrace/bet-server/internal/service/core"
	"github.com/hashrace/bet-server/pkg/request"
	"github.com/hashrace/bet-server/pkg/response"
	"go.uber.org/zap"
	"time"
)

// TransactionHandler 结构体
type TransactionHandler struct {
	logger  *zap.Logger
	service core.TransactionService
}

// NewTransactionHandler 的构造函数
func NewTransactionHandler(logger *zap.Logger, service core.TransactionService) *TransactionHandler {
	return &TransactionHandler{logger: logger, service: service}
}

// TransactionListReq 定义了列表请求的参数
type TransactionListReq struct {
	request.PageReq
	TypeIDs   []uint64 `json:"typeIds,omitempty" example:"1,3"`                    // 筛选账变类型ID数组，例如 [1, 3, 5]
	StartDate string   `json:"startDate,omitempty" example:"2025-09-15T00:00:00Z"` // 开始日期, ISO 8601 格式 "2025-09-15T00:00:00Z"
	EndDate   string   `json:"endDate,omitempty" example:"2025-09-15T23:59:59Z"`   // 结束日期, ISO 8601 格式
}

// List 返回当前用户的账变列表
// @Summary      获取账变列表 (需认证)
// @Description  根据筛选条件，分页获取当前用户的资金变动记录。
// @Tags         账变 (Transaction)
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        body body handler.TransactionListReq true "查询参数"
// @Success      200 {object} response.Response{data=response.PageResult{list=[]entity.Transaction}} "成功响应"
// @Failure      400 {object} response.Response "参数校验失败"
// @Failure      401 {object} response.Response "未授权"
// @Router       /api/transaction/list [post]
func (h *TransactionHandler) List(c *gin.Context) {
	var req TransactionListReq
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Error(c, response.ErrorCode, "参数校验失败: "+err.Error())
		return
	}
	req.Normalize()

	// 从 JWT 中间件注入的上下文中获取用户ID
	userID := c.GetUint64(constant.UserIDKey)

	// 解析时间字符串
	var startTime, endTime *time.Time
	if req.StartDate != "" {
		t, err := time.Parse(time.RFC3339, req.StartDate)
		if err != nil {
			response.Error(c, response.ErrorCode, "开始日期格式错误")
			return
		}
		startTime = &t
	}
	if req.EndDate != "" {
		t, err := time.Parse(time.RFC3339, req.EndDate)
		if err != nil {
			response.Error(c, response.ErrorCode, "结束日期格式错误")
			return
		}
		endTime = &t
	}

	// 构造 Service 层的 filter
	filter := &core.TransactionListFilter{
		Page:          req.Page,
		PageSize:      req.PageSize,
		TriggerUserID: userID,
		TypeIDs:       req.TypeIDs,
		StartTime:     startTime,
		EndTime:       endTime,
	}

	list, total, err := h.service.List(c.Request.Context(), filter)
	if err != nil {
		h.logger.Error("获取账变列表失败", zap.Error(err), zap.Uint64("userID", userID))
		response.Error(c, response.ErrorCode, "获取数据失败")
		return
	}

	response.SuccessWithPage(c, list, total, req.Page, req.PageSize)
}
