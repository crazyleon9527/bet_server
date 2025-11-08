package handler

import (
	"github.com/gin-gonic/gin"
	"github.com/hashrace/bet-server/internal/app/constant"
	"github.com/hashrace/bet-server/internal/dao"
	"github.com/hashrace/bet-server/internal/service/query"
	"github.com/hashrace/bet-server/pkg/request"
	"github.com/hashrace/bet-server/pkg/response"
	"go.uber.org/zap"
)

// UserShareHandler 负责处理用户持仓相关的 HTTP 请求
type UserShareHandler struct {
	logger  *zap.Logger
	service query.UserShareService
}

// NewUserShareHandler 的构造函数
func NewUserShareHandler(logger *zap.Logger, service query.UserShareService) *UserShareHandler {
	return &UserShareHandler{logger: logger, service: service}
}

// getHoldingReq 定义了获取单项持仓的请求体
type getHoldingReq struct {
	OptionID uint64 `json:"optionId" binding:"required" example:"201"` // 话题选项的唯一ID
}

// GetHoldingDetail 获取用户单项持仓
// @Summary      获取用户单项持仓
// @Description  根据话题选项ID，获取当前用户的持仓详情（可用股数、冻结股数等）。如果用户对该选项无持仓，会返回初始化的空持仓记录。
// @Tags         用户持仓 (UserShare)
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        body body handler.getHoldingReq true "请求参数"
// @Success      200 {object} response.Response{data=entity.UserShare} "成功响应"
// @Router       /api/user/share/view [post]
func (h *UserShareHandler) GetHoldingDetail(c *gin.Context) {
	var req getHoldingReq
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Error(c, response.ErrorCode, "参数校验失败: "+err.Error())
		return
	}
	userID := c.GetUint64(constant.UserIDKey)

	share, err := h.service.GetHolding(c.Request.Context(), userID, req.OptionID)
	if err != nil {
		h.logger.Error("获取用户单项持仓失败", zap.Error(err), zap.Uint64("userID", userID), zap.Uint64("optionID", req.OptionID))
		response.Error(c, response.ErrorCode, "获取持仓失败")
		return
	}
	response.Success(c, share)
}

// listHoldingsReq 定义了查询持仓列表的请求参数
type listHoldingsReq struct {
	request.PageReq
	OptionID *uint64 `json:"optionId,omitempty" example:"201"` // [可选] 按话题选项ID进行筛选
}

// ListHoldings  获取用户全部持仓列表
// @Summary      获取用户持仓列表（支持筛选）
// @Description  分页获取当前用户的所有持仓详情，可选择传入 `optionId` 进行筛选。
// @Tags         用户持仓 (UserShare)
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        body body handler.listHoldingsReq true "分页和筛选参数"
// @Success      200 {object} response.Response{data=response.PageResult{list=[]service.HoldingDetailDTO}} "成功响应"
// @Router       /api/user/share/list [post]
func (h *UserShareHandler) ListHoldings(c *gin.Context) {
	var req listHoldingsReq
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Error(c, response.ErrorCode, "参数校验失败: "+err.Error())
		return
	}
	req.Normalize()
	userID := c.GetUint64(constant.UserIDKey)

	filter := &dao.UserShareFilter{
		UserID:   userID,
		OptionID: req.OptionID,
		Page:     req.Page,
		PageSize: req.PageSize,
	}

	list, total, err := h.service.ListHoldings(c.Request.Context(), filter)
	if err != nil {
		h.logger.Error("获取用户持仓列表失败", zap.Error(err), zap.Uint64("userID", userID))
		response.Error(c, response.ErrorCode, "获取列表失败")
		return
	}
	response.SuccessWithPage(c, list, total, req.Page, req.PageSize)
}

// TotalAssetsResponse 定义了总资产接口的返回结构
type TotalAssetsResponse struct {
	TotalAssets string `json:"totalAssets"` // 格式化为字符串的总资产
}

// TotalAssets 获取当前用户所有持仓的总资产
// @Summary      获取用户总持仓资产
// @Description  计算用户所有持仓的当前总价值（持仓股数 * 最新成交价），并返回格式化的字符串。
// @Tags         用户持仓 (UserShare)
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Success      200 {object} response.Response{data=TotalAssetsResponse} "成功响应"
// @Failure      401 {object} response.Response "未授权"
// @Failure      500 {object} response.Response "服务器内部错误"
// @Router       /api/user/share/assets [post]
func (h *UserShareHandler) TotalAssets(c *gin.Context) {
	userID := c.GetUint64(constant.UserIDKey)
	if userID == 0 {
		response.Error(c, response.ErrorCode, "无法获取用户信息")
		return
	}

	total, err := h.service.GetUserTotalAssets(c.Request.Context(), userID)
	if err != nil {
		h.logger.Error("获取用户总资产失败", zap.Error(err), zap.Uint64("userID", userID))
		response.Error(c, response.ErrorCode, "获取总资产失败")
		return
	}

	resp := TotalAssetsResponse{
		TotalAssets: total.StringFixed(2),
	}

	response.Success(c, resp)
}
