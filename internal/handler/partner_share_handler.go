package handler

import (
	"github.com/gin-gonic/gin"
	"github.com/hashrace/bet-server/internal/service/s2s"
)

// PartnerShareHandler 负责处理 S2S 份额操作
type PartnerShareHandler struct {
	service s2s.PartnerShareService
}

// NewPartnerShareHandler 构造函数
func NewPartnerShareHandler(service s2s.PartnerShareService) *PartnerShareHandler {
	return &PartnerShareHandler{service: service}
}

// Split S2S 拆分份额
// @Summary      S2S 拆分份额接口 (S2S Split Shares)
// @Description  提供给接入商进行服务端到服务端的安全份额拆分 (1 Token -> 1 YES + 1 NO)。
// @Description
// @Description  **加密Data荷载内部JSON结构:**
// @Description  `{`
// @Description  `  "uid": 12345678,`
// @Description  `  "topicId": 104,`
// @Description  `  "quantity": "500",           // 拆分数量`
// @Description  `  "requestId": "partner-split-id-001",`
// @Description  `  "timestamp": 1672531200,`
// @Description  `  "nonce": "unique-string-abcde"`
// @Description  `}`
// @Description
// @Description  **成功响应解密后JSON结构:**
// @Description  `{`
// @Description  `  "success": true,`
// @Description  `  "shareEventId": 45,`
// @Description  `  "quantity": 500,`
// @Description  `  "message": "拆分成功"`
// @Description  `}`
// @Tags         S2S - 接入商接口 (Partner)
// @Accept       json
// @Produce      json
// @Param        body body service.S2SRequest true "S2S 拆分份额请求体"
// @Success      200 {object} response.Response{data=string} "成功响应，data字段为加密后的拆分结果"
// @Failure      400 {object} response.Response "请求格式错误、解密失败、重放攻击或业务逻辑错误"
// @Router       /api/partner/share/split [post]
func (h *PartnerShareHandler) Split(c *gin.Context) {
	HandleS2SRequest(c, h.service.SplitShares)
}

// Merge S2S 合并份额
// @Summary      S2S 合并份额接口 (S2S Merge Shares)
// @Description  提供给接入商进行服务端到服务端的安全份额合并 (1 YES + 1 NO -> 1 Token)。
// @Description
// @Description  **加密Data荷载内部JSON结构:**
// @Description  `{`
// @Description  `  "uid": 12345678,`
// @Description  `  "topicId": 104,`
// @Description  `  "quantity": "300",           // 合并数量`
// @Description  `  "requestId": "partner-merge-id-001",`
// @Description  `  "timestamp": 1672531200,`
// @Description  `  "nonce": "unique-string-vwxyz"`
// @Description  `}`
// @Description
// @Description  **成功响应解密后JSON结构:**
// @Description  `{`
// @Description  `  "success": true,`
// @Description  `  "shareEventId": 46,`
// @Description  `  "quantity": 300,`
// @Description  `  "amount": "300",`
// @Description  `  "message": "合并成功"`
// @Description  `}`
// @Tags         S2S - 接入商接口 (Partner)
// @Accept       json
// @Produce      json
// @Param        body body service.S2SRequest true "S2S 合并份额请求体"
// @Success      200 {object} response.Response{data=string} "成功响应，data字段为加密后的合并结果"
// @Failure      400 {object} response.Response "请求格式错误、解密失败、重放攻击或业务逻辑错误"
// @Router       /api/partner/share/merge [post]
func (h *PartnerShareHandler) Merge(c *gin.Context) {
	HandleS2SRequest(c, h.service.MergeShares)
}
