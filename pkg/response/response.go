package response

import (
	"github.com/gin-gonic/gin"
	"github.com/hashrace/bet-server/internal/app/constant"
	"math"
	"net/http"
)

// Response 是返回给前端的统一 JSON 结构体
type Response struct {
	RequestID string      `json:"requestID,omitempty"` // 如果为空则不显示
	Code      int64       `json:"code"`                // 自定义业务码 (0表示成功)
	Message   string      `json:"message"`             // 提示信息
	Data      interface{} `json:"data"`                // 数据负载
}

// PageResult 是用于分页列表的统一数据结构
type PageResult struct {
	List       interface{} `json:"list"`       // 列表数据
	Total      int64       `json:"total"`      // 总记录数
	Page       uint64      `json:"page"`       // 当前页码
	PageSize   uint64      `json:"pageSize"`   // 每页数量
	TotalPages uint64      `json:"totalPages"` // 总页数
}

// 定义常用的业务码
const (
	SuccessCode = 200
	ErrorCode   = -1 // 通用错误码
)

// 定义常用的提示信息
const (
	SuccessMessage = "success"
	ErrorMessage   = "error"
)

// getTraceID 从 gin.Context 中安全地获取 trace_id
func getTraceID(c *gin.Context) string {
	value, exists := c.Get(constant.RequestIdKey)
	if !exists {
		return ""
	}

	traceID, ok := value.(string)
	if !ok {
		return ""
	}
	return traceID
}

// Success 成功响应的封装
// data 可以是单个对象、PageResult、列表或 nil
func Success(c *gin.Context, data interface{}) {
	c.JSON(http.StatusOK, Response{
		Code:      SuccessCode,
		Message:   SuccessMessage,
		Data:      data,
		RequestID: getTraceID(c),
	})
}

// SuccessWithPage 专门用于返回分页成功的响应
func SuccessWithPage(c *gin.Context, list interface{}, total int64, page, pageSize uint64) {
	// 计算总页数
	var totalPages uint64 = 0
	if total > 0 {
		totalPages = uint64(math.Ceil(float64(total) / float64(pageSize)))
	}

	c.JSON(http.StatusOK, Response{
		Code:      SuccessCode,
		Message:   SuccessMessage,
		RequestID: getTraceID(c),
		Data: PageResult{
			List:       list,
			Total:      total,
			Page:       page,
			PageSize:   pageSize,
			TotalPages: totalPages,
		},
	})
}

// Error 错误响应的封装
// message 可以是自定义的错误信息
func Error(c *gin.Context, code int64, message string) {
	c.JSON(http.StatusOK, Response{
		Code:      code,
		Message:   message,
		Data:      nil,
		RequestID: getTraceID(c),
	})
}

// Fail 通用的失败响应 (使用默认错误码和信息)
func Fail(c *gin.Context) {
	Error(c, ErrorCode, ErrorMessage)
}
