package handler

import (
	"context"
	"github.com/gin-gonic/gin"
	"github.com/hashrace/bet-server/internal/service/s2s"
	"github.com/hashrace/bet-server/pkg/response"
)

// S2SRequestHandler 是一个 S2S 服务调用的函数签名
// 它定义了 S2S handler 调用的 service 方法所必须匹配的接口
type S2SRequestHandler func(ctx context.Context, req *s2s.S2SRequest) (*s2s.S2SResponse, error)

// HandleS2SRequest 是一个通用的 S2S 请求处理器
// 它统一处理了 S2SRequest 的 JSON 绑定、服务调用、错误处理和成功响应封装
func HandleS2SRequest(c *gin.Context, serviceCall S2SRequestHandler) {
	var req s2s.S2SRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Error(c, response.ErrorCode, "无效的请求格式")
		return
	}

	// 执行传入的特定 service 调用
	resp, err := serviceCall(c.Request.Context(), &req)
	if err != nil {
		response.Error(c, response.ErrorCode, err.Error())
		return
	}

	// 统一成功响应
	response.Success(c, resp.EncryptedData)
}
