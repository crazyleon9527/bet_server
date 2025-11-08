package handler

import (
	"github.com/gin-gonic/gin"
	"github.com/hashrace/bet-server/internal/dao"
	"github.com/hashrace/bet-server/internal/service/query"
	"github.com/hashrace/bet-server/pkg/response"
	"go.uber.org/zap"
	"net/http"
)

// TradeQueryHandler 负责处理交易查询相关的 HTTP 请求
type TradeQueryHandler struct {
	logger  *zap.Logger
	service query.TradeQueryService
}

// NewTradeQueryHandler 的构造函数
func NewTradeQueryHandler(logger *zap.Logger, service query.TradeQueryService) *TradeQueryHandler {
	return &TradeQueryHandler{logger: logger, service: service}
}

// List 获取指定期权的历史成交记录
// @Summary      获取历史成交
// @Description  根据期权ID分页获取历史成交记录，按时间倒序排列
// @Tags         交易 (Trade)
// @Accept       json
// @Produce      json
// @Param        body body dao.TradeFilter true "查询参数"
// @Success      200 {object} response.Response{data=response.PageResult{list=[]entity.Trade}} "成功响应"
// @Router       /api/trade/list [post]
func (h *TradeQueryHandler) List(c *gin.Context) {
	var filter dao.TradeFilter
	if err := c.ShouldBindJSON(&filter); err != nil {
		response.Error(c, response.ErrorCode, "参数校验失败: "+err.Error())
		return
	}

	// 3. 设置默认的分页参数
	if filter.Page == 0 {
		filter.Page = 1
	}
	if filter.PageSize == 0 {
		filter.PageSize = 20
	}

	list, total, err := h.service.ListByFilter(c.Request.Context(), &filter)
	if err != nil {
		response.Error(c, response.ErrorCode, err.Error())
		return
	}

	response.SuccessWithPage(c, list, total, filter.Page, filter.PageSize)
}

// History 获取当前用户的历史成交记录
// @Summary      获取我的历史成交
// @Description  根据筛选条件，分页获取当前登录用户的历史成交记录（包含作为买方和卖方的记录）
// @Tags         交易 (Trade)
// @Accept       json
// @Produce      json
// @Param        filter body dao.TradeFilter true "查询过滤器"
// @Security     BearerAuth
// @Success      200 {object} response.Response{data=response.PageResult{list=[]entity.Trade}} "成功"
// @Failure      400 {object} response.Response "请求参数错误"
// @Failure      401 {object} response.Response "认证失败"
// @Failure      500 {object} response.Response "服务器内部错误"
// @Router       /api/trade/history [post]
func (h *TradeQueryHandler) History(c *gin.Context) {
	var filter dao.TradeFilter
	if err := c.ShouldBindJSON(&filter); err != nil {
		response.Error(c, response.ErrorCode, "参数校验失败: "+err.Error())
		return
	}

	// 从 JWT Claims 中安全地获取用户ID
	userID, err := getCurrentUserID(c)
	if err != nil {
		response.Error(c, http.StatusUnauthorized, "用户未登录或用户信息无效")
		return
	}

	// 将用户ID安全地注入到过滤器中
	filter.UserID = userID

	// 设置默认的分页参数
	if filter.Page == 0 {
		filter.Page = 1
	}
	if filter.PageSize == 0 {
		filter.PageSize = 20
	}

	// 调用 Service 层
	trades, total, err := h.service.ListByFilter(c.Request.Context(), &filter)
	if err != nil {
		h.logger.Error("查询用户历史成交失败", zap.Error(err), zap.Uint64("userID", userID))
		response.Error(c, response.ErrorCode, "查询历史成交失败")
		return
	}

	response.SuccessWithPage(c, trades, total, filter.Page, filter.PageSize)
}
