package handler

import (
	"github.com/gin-gonic/gin"
	"github.com/hashrace/bet-server/internal/service/s2s"
	"github.com/hashrace/bet-server/pkg/response"
	"github.com/shopspring/decimal"
	"go.uber.org/zap"
)

// PartnerAdminHandler 负责处理接入商相关的后台管理HTTP请求
type PartnerAdminHandler struct {
	logger  *zap.Logger
	service s2s.PartnerAdminService
}

// NewPartnerAdminHandler 的构造函数
func NewPartnerAdminHandler(logger *zap.Logger, service s2s.PartnerAdminService) *PartnerAdminHandler {
	return &PartnerAdminHandler{logger: logger, service: service}
}

// PartnerBalanceReq 定义了上下分操作的统一请求体
type PartnerBalanceReq struct {
	PartnerID uint64 `json:"partnerId" binding:"required,gt=0" example:"1"`         // 目标接入商的ID
	Amount    string `json:"amount" binding:"required" example:"1000.50"`           // 操作金额，使用字符串保证精度
	RequestID string `json:"requestId" binding:"required" example:"REQ-20250902-1"` // 调用方生成的唯一请求ID，用于幂等性控制
	Notes     string `json:"notes" binding:"required" example:"运营活动奖励"`             // 操作备注，将记录在流水中
}

// Credit 为接入商上分
// @Summary      后台上分 (Admin Credit)
// @Description  为指定的接入商账户增加余额。此为高权限接口，需由管理员调用。
// @Description  接口通过 `requestId` 支持幂等性，重复的请求不会造成重复上分。
// @Tags         后台管理 (Admin)
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        body body handler.PartnerBalanceReq true "上分请求参数"
// @Success      200 {object} response.Response{data=object{transactionId=uint64}} "成功响应，返回该笔账变流水的ID"
// @Failure      400 {object} response.Response "参数校验失败或金额无效"
// @Failure      401 {object} response.Response "未授权"
// @Failure      500 {object} response.Response "服务器内部错误（例如数据库操作失败）"
// @Router       /api/admin/partner/credit [post]
func (h *PartnerAdminHandler) Credit(c *gin.Context) {
	var req PartnerBalanceReq
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Error(c, response.ErrorCode, "参数校验失败: "+err.Error())
		return
	}

	amount, err := decimal.NewFromString(req.Amount)
	if err != nil || amount.IsNegative() || amount.IsZero() {
		response.Error(c, response.ErrorCode, "金额格式错误或必须为正数")
		return
	}

	serviceReq := &s2s.PartnerBalanceRequest{
		PartnerID: req.PartnerID,
		Amount:    amount,
		RequestID: req.RequestID,
		Notes:     req.Notes,
	}

	tx, err := h.service.Credit(c.Request.Context(), serviceReq)
	if err != nil {
		h.logger.Error("后台上分失败", zap.Error(err), zap.Any("req", req))
		response.Error(c, response.ErrorCode, "上分失败: "+err.Error())
		return
	}

	response.Success(c, gin.H{"transactionId": tx.ID})
}

// Debit 为接入商下分
// @Summary      后台下分 (Admin Debit)
// @Description  为指定的接入商账户扣除余额。会检查余额是否充足。此为高权限接口，需由管理员调用。
// @Description  接口通过 `requestId` 支持幂等性。
// @Tags         后台管理 (Admin)
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        body body handler.PartnerBalanceReq true "下分请求参数"
// @Success      200 {object} response.Response{data=object{transactionId=uint64}} "成功响应，返回该笔账变流水的ID"
// @Failure      400 {object} response.Response "参数校验失败、金额无效或余额不足"
// @Failure      401 {object} response.Response "未授权"
// @Failure      500 {object} response.Response "服务器内部错误（例如数据库操作失败）"
// @Router       /api/admin/partner/debit [post]
func (h *PartnerAdminHandler) Debit(c *gin.Context) {
	var req PartnerBalanceReq
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Error(c, response.ErrorCode, "参数校验失败: "+err.Error())
		return
	}

	amount, err := decimal.NewFromString(req.Amount)
	if err != nil || amount.IsNegative() || amount.IsZero() {
		response.Error(c, response.ErrorCode, "金额格式错误或必须为正数")
		return
	}

	serviceReq := &s2s.PartnerBalanceRequest{
		PartnerID: req.PartnerID,
		Amount:    amount,
		RequestID: req.RequestID,
		Notes:     req.Notes,
	}

	tx, err := h.service.Debit(c.Request.Context(), serviceReq)
	if err != nil {
		h.logger.Error("后台下分失败", zap.Error(err), zap.Any("req", req))
		response.Error(c, response.ErrorCode, "下分失败: "+err.Error())
		return
	}

	response.Success(c, gin.H{"transactionId": tx.ID})
}
