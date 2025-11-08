package handler

import (
	"github.com/gin-gonic/gin"
	"github.com/hashrace/bet-server/internal/service/s2s"
)

type PartnerOrderHandler struct {
	service s2s.PartnerOrderService
}

func NewPartnerOrderHandler(service s2s.PartnerOrderService) *PartnerOrderHandler {
	return &PartnerOrderHandler{service: service}
}

// Create S2S 创建订单
// @Summary      S2S 创建订单接口 (S2S Create Order)
// @Description  提供给接入商进行服务端到服务端的安全下单。交互方式同 /v1/partner/auth。
// @Description
// @Description  **加密Data荷载内部JSON结构:**
// @Description  `{`
// @Description  `  "uid": 12345678,`
// @Description  `  "topicId": 104,`
// @Description  `  "optionId": 1,`
// @Description  `  "orderType": "BUY",`
// @Description  `  "category": "LIMIT",         // 新增: "LIMIT" 或 "MARKET"`
// @Description  `  "quantity": "200",           // 原 amount, 表示股数`
// @Description  `  "price": "0.6",              // 限价单需要`
// @Description  `  "total": "120",              // 市价买入时可选`
// @Description  `  "requestId": "partner-order-id-001",`
// @Description  `  "timestamp": 1672531200,`
// @Description  `  "nonce": "unique-string-fghij"`
// @Description  `}`
// @Description
// @Description  **成功响应解密后JSON结构:**
// @Description  `{`
// @Description  `  "orderId": 123,`
// @Description  `  "status": "PENDING",         // 初始状态为 PENDING`
// @Description  `  "createdAt": "2025-09-02T22:53:20Z"`
// @Description  `}`
// @Tags         S2S - 接入商接口 (Partner)
// @Accept       json
// @Produce      json
// @Param        body body service.S2SRequest true "S2S 创建订单请求体"
// @Success      200 {object} response.Response{data=string} "成功响应，data字段为加密后的订单创建结果"
// @Failure      400 {object} response.Response "请求格式错误、解密失败、重放攻击或业务逻辑错误"
// @Router       /api/partner/order/create [post]
func (h *PartnerOrderHandler) Create(c *gin.Context) {
	HandleS2SRequest(c, h.service.CreateOrder)
}

// Cancel S2S 取消订单
// @Summary      S2S 取消订单接口 (S2S Cancel Order)
// @Description  提供给接入商进行服务端到服务端的安全消单。交互方式同 /v1/partner/auth。
// @Description
// @Description  **加密Data荷载内部JSON结构:**
// @Description  `{`
// @Description  `  "uid": 12345678,`
// @Description  `  "orderId": 123,`
// @Description  `  "timestamp": 1672531200,`
// @Description  `  "nonce": "unique-string-klmno"`
// @Description  `}`
// @Description
// @Description  **成功响应解密后JSON结构:**
// @Description  `{`
// @Description  `  "success": true,`
// @Description  `  "message": "订单取消成功"`
// @Description  `}`
// @Tags         S2S - 接入商接口 (Partner)
// @Accept       json
// @Produce      json
// @Param        body body service.S2SRequest true "S2S 取消订单请求体"
// @Success      200 {object} response.Response{data=string} "成功响应，data字段为加密后的取消结果"
// @Failure      400 {object} response.Response "请求格式错误、解密失败、重放攻击或业务逻辑错误"
// @Router       /api/partner/order/cancel [post]
func (h *PartnerOrderHandler) Cancel(c *gin.Context) {
	HandleS2SRequest(c, h.service.CancelOrder)
}
