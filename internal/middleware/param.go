package middleware

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/hashrace/bet-server/pkg/logger"
	"github.com/microcosm-cc/bluemonday"
	"go.uber.org/zap"
)

// PostBodyKey 是用于在 Gin 上下文中存储请求体的键
const PostBodyKey = "post_body"

var (
	// 用于 XSS 防护的策略，StrictPolicy 会剥离所有 HTML 标签
	xssPolicy = bluemonday.StrictPolicy()

	// 用于检测潜在 SQL 注入的正则表达式
	// 匹配常见的 SQL 命令和注释符
	sqlPattern = `(?i)\b(select|insert|delete|drop|update|truncate|exec|union|declare|cast|convert|or|and|like)\b|(--|#)`
	sqlRegex   = regexp.MustCompile(sqlPattern)

	// 需要脱敏的敏感字段列表
	sensitiveFields = []string{
		"password", "token", "new_password", "old_password", "password_confirmation",
	}
)

// RequestBodyMiddleware 安全地读取、校验、脱敏并暂存请求体。
// 它融合了安全过滤（防SQL注入、防XSS）和敏感信息屏蔽的功能。
func RequestBodyMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		// 1. 只处理特定方法的 JSON 请求
		method := c.Request.Method
		contentType := c.GetHeader("Content-Type")
		if method != http.MethodPost && method != http.MethodPut && method != http.MethodPatch ||
			!strings.HasPrefix(contentType, "application/json") {
			c.Next()
			return
		}

		// 2. 读取、缓存并恢复请求体
		bodyBytes, err := io.ReadAll(c.Request.Body)
		if err != nil {
			logger.Warn(c.Request.Context(), "读取请求体失败", zap.Error(err))
			c.Next()
			return
		}

		// 必须将读取过的内容重新放回 c.Request.Body，供后续 Handler 使用
		c.Request.Body = io.NopCloser(bytes.NewBuffer(bodyBytes))

		// 3. 解析并执行安全检查
		if len(bodyBytes) > 0 {
			var params map[string]interface{}
			if err := json.Unmarshal(bodyBytes, &params); err != nil {
				// JSON 解析失败，可能是格式錯誤，直接拦截
				c.AbortWithStatusJSON(http.StatusBadRequest, gin.H{"code": http.StatusBadRequest, "message": "无效的请求体格式"})
				return
			}

			// 遍历所有字段进行安全检查
			for key, val := range params {
				strVal, ok := val.(string)
				if !ok {
					continue // 只检查字符串类型的值
				}

				// 3.1 SQL注入检查
				if sqlRegex.MatchString(strVal) {
					logger.Warn(c.Request.Context(), "检测到潜在的SQL注入攻击",
						zap.String("field", key),
						zap.String("value", strVal),
					)
					c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"code": http.StatusForbidden, "message": "非法请求参数"})
					return
				}

				// 3.2 XSS检查
				sanitizedVal := xssPolicy.Sanitize(strVal)
				if sanitizedVal != strVal {
					logger.Warn(c.Request.Context(), "检测到潜在的XSS攻击",
						zap.String("field", key),
						zap.String("original_value", strVal),
					)
					c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"code": http.StatusForbidden, "message": "非法请求参数"})
					return
				}
			}

			// 4. 安全检查通过后，进行脱敏处理并暂存，用于日志记录
			sanitizedForLog := sanitizeFieldsForLog(params, sensitiveFields)
			c.Set(PostBodyKey, sanitizedForLog)
		}

		c.Next()
	}
}

// sanitizeFieldsForLog 屏蔽指定字段，用于日志记录
func sanitizeFieldsForLog(input map[string]interface{}, blacklist []string) map[string]interface{} {
	out := make(map[string]interface{}, len(input))
	for k, v := range input {
		isSensitive := false
		for _, field := range blacklist {
			if k == field {
				isSensitive = true
				break
			}
		}
		if isSensitive {
			out[k] = "***" // 将敏感字段替换为星号
		} else {
			out[k] = v
		}
	}
	return out
}
