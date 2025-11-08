package handler

import (
	"github.com/gin-gonic/gin"
	"github.com/hashrace/bet-server/internal/service/s2s"
	"github.com/hashrace/bet-server/pkg/response"
)

type PartnerAuthHandler struct {
	service s2s.PartnerAuthService
}

func NewPartnerAuthHandler(service s2s.PartnerAuthService) *PartnerAuthHandler {
	return &PartnerAuthHandler{service: service}
}

// Authenticate S2S 认证并获取JWT
// @Summary      S2S 认证接口 (S2S Auth)
// @Description  提供给接入商进行服务端到服务端的安全认证。接入商需上送 apiKey 和 AES-GCM 加密的 data 荷载。认证成功后，返回加密的荷载，解密后可获得 JWT Token。
// @Description
// @Description  **加密Data荷载内部JSON结构:**
// @Description  `{`
// @Description  `  "uid": "12345678",              // 接入商侧的用户ID`
// @Description  `  "username": "partner_user_001", // 接入商侧的用户名`
// @Description  `  "nickname": "测试用户",           // (可选) 用户昵称`
// @Description  `  "avatar": "http://...",         // (可选) 用户头像`
// @Description  `  "timestamp": 1672531200,        // Unix时间戳`
// @Description  `  "nonce": "unique-string-abcde"  // 唯一随机字符串`
// @Description  `}`
// @Description
// @Description  **成功响应解密后JSON结构:**
// @Description  `{`
// @Description  `  "token": "eyJ...",`
// @Description  `  "expiresAt": 1672617600,`
// @Description  `  "userId": 1001`
// @Description  `}`
// @Tags         S2S - 接入商接口 (Partner)
// @Accept       json
// @Produce      json
// @Param        body body service.S2SRequest true "S2S请求体"
// @Success      200 {object} response.Response{data=string} "成功响应，data字段为加密后的响应内容"
// @Failure      400 {object} response.Response "请求格式错误、解密失败、重放攻击或业务逻辑错误"
// @Router       /api/partner/auth [post]
func (h *PartnerAuthHandler) Authenticate(c *gin.Context) {
	var req s2s.S2SRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Error(c, response.ErrorCode, "无效的请求格式")
		return
	}

	resp, err := h.service.Authenticate(c.Request.Context(), &req)
	if err != nil {
		response.Error(c, response.ErrorCode, err.Error())
		return
	}

	response.Success(c, resp.EncryptedData)
}
