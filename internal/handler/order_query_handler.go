package handler

import (
	"github.com/gin-gonic/gin"
	"github.com/hashrace/bet-server/internal/app/constant"
	"github.com/hashrace/bet-server/internal/dao"
	"github.com/hashrace/bet-server/internal/model/entity"
	"github.com/hashrace/bet-server/internal/service/query"
	"github.com/hashrace/bet-server/pkg/request"
	"github.com/hashrace/bet-server/pkg/response"
	"go.uber.org/zap"
	"time"
)

// OrderQueryHandler 负责处理订单查询相关的 HTTP 请求
type OrderQueryHandler struct {
	logger  *zap.Logger
	service query.OrderQueryService
}

// NewOrderQueryHandler 的构造函数
func NewOrderQueryHandler(logger *zap.Logger, service query.OrderQueryService) *OrderQueryHandler {
	return &OrderQueryHandler{logger: logger, service: service}
}

// ListOpenOrdersReq 定义了查询当前委托的请求参数
type ListOpenOrdersReq struct {
	request.PageReq
	TopicId   uint64           `json:"topicID,omitempty" form:"topicId" example:"1"`                           // 按话题ID筛选
	OptionID  uint64           `json:"optionID,omitempty" form:"topicId" example:"1"`                          // 按照选项ID筛选
	OrderType entity.OrderSide `json:"orderType,omitempty" form:"orderType" example:"BUY"`                     // 筛选订单方向: 'BUY' 或 'SELL'
	StartTime *time.Time       `json:"startTime,omitempty" form:"startTime" time_format:"2006-01-02 15:04:05"` // 筛选时间范围的开始 (按创建时间)
	EndTime   *time.Time       `json:"endTime,omitempty" form:"endTime" time_format:"2006-01-02 15:04:05"`     // 筛选时间范围的结束 (按创建时间)
}

// ListOpenOrders 获取当前用户的有效委托列表
// @Summary      获取当前委托 (需认证)
// @Description  分页获取当前用户处于“开放中”或“部分成交”状态的订单，支持按类型和时间筛选。
// @Tags         订单 (Order)
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        body body handler.ListOpenOrdersReq true "分页及筛选参数"
// @Success      200 {object} response.Response{data=response.PageResult{list=[]entity.Order}} "成功响应"
// @Router       /api/order/list/open [post]
func (h *OrderQueryHandler) ListOpenOrders(c *gin.Context) {
	var req ListOpenOrdersReq
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Error(c, response.ErrorCode, "参数校验失败: "+err.Error())
		return
	}
	req.Normalize()
	userID := c.GetUint64(constant.UserIDKey)

	filter := &dao.OpenOrderFilter{
		Page:      req.Page,
		PageSize:  req.PageSize,
		UserID:    userID,
		OrderType: req.OrderType,
		StartTime: req.StartTime,
		EndTime:   req.EndTime,
		TopicID:   req.TopicId,
		OptionID:  req.OptionID,
	}

	list, total, err := h.service.ListOpenOrders(c.Request.Context(), filter)
	if err != nil {
		h.logger.Error("获取当前委托列表失败", zap.Error(err), zap.Uint64("userID", userID))
		response.Error(c, response.ErrorCode, "获取数据失败")
		return
	}

	response.SuccessWithPage(c, list, total, req.Page, req.PageSize)
}

// ListHistoryOrdersReq 定义了查询历史订单的请求参数
type ListHistoryOrdersReq struct {
	request.PageReq
	// 筛选订单方向: 'BUY' 或 'SELL'
	OrderType entity.OrderSide `json:"orderType,omitempty" form:"orderType" example:"BUY"`
	// 筛选时间范围的开始 (按创建时间)
	StartTime *time.Time `json:"startTime,omitempty" form:"startTime" time_format:"2006-01-02 15:04:05" example:"2025-01-01 00:00:00"`
	// 筛选时间范围的结束 (按创建时间)
	EndTime *time.Time `json:"endTime,omitempty" form:"endTime" time_format:"2006-01-02 15:04:05" example:"2025-01-02 23:59:59"`
}

// ListHistoryOrders 获取当前用户的历史订单列表
// @Summary      获取历史订单 (需认证)
// @Description  分页获取当前用户已完成（成交、取消）的订单记录，支持按类型和时间筛选。
// @Tags         订单 (Order)
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        body body handler.ListHistoryOrdersReq true "分页及筛选参数"
// @Success      200 {object} response.Response{data=response.PageResult{list=[]entity.OrderHistory}} "成功响应"
// @Router       /api/order/list/history [post]
func (h *OrderQueryHandler) ListHistoryOrders(c *gin.Context) {
	var req ListHistoryOrdersReq
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Error(c, response.ErrorCode, "参数校验失败: "+err.Error())
		return
	}
	req.Normalize()
	userID := c.GetUint64(constant.UserIDKey)

	filter := &dao.OrderHistoryFilter{
		Page:      req.Page,
		PageSize:  req.PageSize,
		UserID:    userID,
		OrderType: req.OrderType,
		StartTime: req.StartTime,
		EndTime:   req.EndTime,
	}

	list, total, err := h.service.ListHistoryOrders(c.Request.Context(), filter)
	if err != nil {
		h.logger.Error("获取历史订单列表失败", zap.Error(err), zap.Any("filter", filter))
		response.Error(c, response.ErrorCode, "获取数据失败")
		return
	}

	response.SuccessWithPage(c, list, total, req.Page, req.PageSize)
}
