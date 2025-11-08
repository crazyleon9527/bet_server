package handler

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/hashrace/bet-server/pkg/build"
	"github.com/hashrace/bet-server/pkg/logger"
	"go.uber.org/zap"
)

// SystemHandler 负责处理系统级的接口，如健康检查和版本信息
type SystemHandler struct {
	logger *zap.Logger
}

// NewSystemHandler 创建一个新的 SystemHandler 实例
func NewSystemHandler(logger *zap.Logger) *SystemHandler {
	return &SystemHandler{
		logger: logger,
	}
}

// HealthCheck 健康检查
// @Summary 根路径健康检查
// @Description 返回200状态码，用于基本的健康检查
// @Tags 系统监控 (System)
// @Produce json
// @Success 200 {string} string "OK"
// @Router / [get]
// @Router /health [get]
func (h *SystemHandler) HealthCheck(c *gin.Context) {
	ctx := logger.ToContext(c.Request.Context(), h.logger)
	logger.Info(ctx, "这是一条来自 HealthCheck 的安全日志")
	c.JSON(http.StatusOK, gin.H{
		"status": "ok",
	})
}

// Version 获取版本信息
// @Summary 获取版本信息
// @Description 返回当前应用的版本信息
// @Tags 系统监控 (System)
// @Produce json
// @Success 200 {object} map[string]string "版本信息"
// @Router /version [get]
func (h *SystemHandler) Version(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"version": build.UserVersion(),
	})
}
