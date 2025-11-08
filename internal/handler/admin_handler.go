package handler

import (
	"github.com/gin-gonic/gin"
	"github.com/hashrace/bet-server/internal/service/task"
	"github.com/hashrace/bet-server/pkg/response"
	"go.uber.org/zap"
)

// AdminHandler 负责处理后台管理、调试和手动触发任务等相关的API请求
type AdminHandler struct {
	logger              *zap.Logger
	topicJanitorService task.TopicJanitorService
}

// NewAdminHandler 构造函数
func NewAdminHandler(
	logger *zap.Logger,
	topicJanitorService task.TopicJanitorService,
) *AdminHandler {
	return &AdminHandler{
		logger:              logger,
		topicJanitorService: topicJanitorService,
	}
}

// TriggerCreateTopics 手动触发“从模板创建话题”
// @Summary      [手动触发] 从模板创建话题
// @Description  立即执行一次“从模板创建新话题”的业务逻辑，用于调试或手动上新。
// @Tags         后台管理 (Admin)
// @Produce      json
// @Security     BearerAuth
// @Success      200 {object} response.Response{data=string} "成功触发"
// @Failure      500 {object} response.Response "执行失败"
// @Router       /api/admin/trigger/create-topics [post]
func (h *AdminHandler) TriggerCreateTopics(c *gin.Context) {
	h.logger.Info("收到手动触发请求：从模板创建话题")

	// 直接调用底层的 Service 方法
	err := h.topicJanitorService.CreateTopicFromTemplate(c.Request.Context())
	if err != nil {
		h.logger.Error("手动执行 CreateTopicFromTemplate 失败", zap.Error(err))
		response.Error(c, response.ErrorCode, "任务执行失败: "+err.Error())
		return
	}

	response.Success(c, "“从模板创建话题”任务已成功执行。")
}

// TriggerResolveTopics 手动触发“结算已关闭的话题”
// @Summary      [手动触发] 结算已关闭的话题
// @Description  立即执行一次“结算已关闭话题”的业务逻辑，用于手动结算或重试失败的结算。
// @Tags         后台管理 (Admin)
// @Produce      json
// @Security     BearerAuth
// @Success      200 {object} response.Response{data=string} "成功触发"
// @Failure      500 {object} response.Response "执行失败"
// @Router       /api/admin/trigger/resolve-topics [post]
func (h *AdminHandler) TriggerResolveTopics(c *gin.Context) {
	h.logger.Info("收到手动触发请求：结算已关闭的话题")

	// 直接调用底层的 Service 方法
	err := h.topicJanitorService.ResolveClosedTopics(c.Request.Context())
	if err != nil {
		h.logger.Error("手动执行 ResolveClosedTopics 失败", zap.Error(err))
		response.Error(c, response.ErrorCode, "任务执行失败: "+err.Error())
		return
	}

	response.Success(c, "“结算已关闭的话题”任务已成功触发，结算过程将在后台异步执行。")
}
