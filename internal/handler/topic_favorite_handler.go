package handler

import (
	"errors"
	"github.com/hashrace/bet-server/internal/service/query"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/hashrace/bet-server/internal/app/constant" // 引入常量包
	"github.com/hashrace/bet-server/pkg/response"
	"go.uber.org/zap"
)

// TopicFavoriteHandler handles HTTP requests related to favorites.
type TopicFavoriteHandler struct {
	logger     *zap.Logger
	favService query.FavoriteService
}

// NewTopicFavoriteHandler creates a new TopicFavoriteHandler instance.
func NewTopicFavoriteHandler(logger *zap.Logger, favService query.FavoriteService) *TopicFavoriteHandler {
	return &TopicFavoriteHandler{
		logger:     logger,
		favService: favService,
	}
}

// FavoriteActionReq 定义了收藏和取消收藏的请求体
type FavoriteActionReq struct {
	TopicID uint64 `json:"topicId" binding:"required,gt=0" example:"101"` // 目标话题的ID
}

// Favorite 添加一个新的收藏
// @Summary      收藏话题
// @Description  将指定的话题添加到当前用户的收藏列表中。如果话题已收藏，操作仍然会成功返回，不会重复添加。
// @Tags         话题收藏 (Topic Favorite)
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        body body handler.FavoriteActionReq true "请求参数"
// @Success      200  {object}  response.Response{data=string} "成功响应"
// @Failure      400  {object}  response.Response "参数校验失败"
// @Failure      401  {object}  response.Response "用户未授权"
// @Failure      500  {object}  response.Response "服务器内部错误"
// @Router       /api/topic/favorite/add [post]
func (h *TopicFavoriteHandler) Favorite(c *gin.Context) {
	var req FavoriteActionReq
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Error(c, response.ErrorCode, "参数校验失败: "+err.Error())
		return
	}

	userID, err := getCurrentUserID(c)
	if err != nil {
		response.Error(c, http.StatusUnauthorized, "用户未登录或用户信息无效")
		return
	}
	if err := h.favService.FavoriteTopic(c.Request.Context(), userID, req.TopicID); err != nil {
		h.logger.Error("收藏话题失败", zap.Error(err), zap.Uint64("userID", userID), zap.Uint64("topicID", req.TopicID))
		response.Error(c, response.ErrorCode, "操作失败")
		return
	}

	response.Success(c, "收藏成功")
}

// Unfavorite 取消一个收藏
// @Summary      取消收藏话题
// @Description  将指定的话题从当前用户的收藏列表中移除。
// @Tags         话题收藏 (Topic Favorite)
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        body body handler.FavoriteActionReq true "请求参数"
// @Success      200  {object}  response.Response{data=string} "成功响应"
// @Failure      400  {object}  response.Response "参数校验失败"
// @Failure      401  {object}  response.Response "用户未授权"
// @Failure      500  {object}  response.Response "服务器内部错误"
// @Router       /api/topic/favorite/remove [post]
func (h *TopicFavoriteHandler) Unfavorite(c *gin.Context) {
	var req FavoriteActionReq
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Error(c, response.ErrorCode, "参数校验失败: "+err.Error())
		return
	}

	userID, err := getCurrentUserID(c)
	if err != nil {
		response.Error(c, http.StatusUnauthorized, "用户未登录或用户信息无效")
		return
	}

	if err := h.favService.UnfavoriteTopic(c.Request.Context(), userID, req.TopicID); err != nil {
		h.logger.Error("取消收藏话题失败", zap.Error(err), zap.Uint64("userID", userID), zap.Uint64("topicID", req.TopicID))
		response.Error(c, response.ErrorCode, "操作失败")
		return
	}

	response.Success(c, "取消收藏成功")
}

// getCurrentUserID 从 Gin 上下文中安全地获取用户ID
func getCurrentUserID(c *gin.Context) (uint64, error) {
	// 从上下文中获取由 JWT 中间件设置的 userID
	userIDAny, exists := c.Get(constant.UserIDKey)
	if !exists {
		return 0, errors.New("user ID not found in context")
	}

	// 进行安全的类型断言
	userID, ok := userIDAny.(uint64)
	if !ok {
		return 0, errors.New("user ID in context is of invalid type")
	}

	return userID, nil
}

// getOptionalUserID 安全地从 context 中获取 userID。
// 如果用户已登录，返回其 userID。
// 如果用户未登录（context 中没有 userID），则返回 0，并且不返回错误。
func getOptionalUserID(c *gin.Context) uint64 {
	uid, exists := c.Get(constant.UserIDKey)
	if !exists {
		return 0 // 用户未登录
	}

	userID, ok := uid.(uint64)
	if !ok {
		return 0 // 类型不匹配，视为未登录
	}

	return userID
}
