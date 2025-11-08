package handler

import (
	"errors"
	"github.com/gin-gonic/gin"
	"github.com/hashrace/bet-server/internal/model/entity"
	"github.com/hashrace/bet-server/internal/service/query"
	"github.com/hashrace/bet-server/pkg/request"
	"github.com/hashrace/bet-server/pkg/response"
	"go.uber.org/zap"
	"gorm.io/gorm"
	"time"
)

// NewTopicHandler 创建一个新的 SystemHandler 实例
func NewTopicHandler(logger *zap.Logger, topicService query.TopicService, categoryService query.CategoryService, userShareService query.UserShareService) *TopicHandler {
	return &TopicHandler{
		logger:           logger,
		topicService:     topicService,
		categoryService:  categoryService,
		userShareService: userShareService,
	}
}

// TopicHandler (TopicHandler 结构体和构造函数)
type TopicHandler struct {
	logger           *zap.Logger
	topicService     query.TopicService     // 依赖话题服务
	categoryService  query.CategoryService  // 话题分类服务
	userShareService query.UserShareService // 用户持仓服务
}

// TopicListReq 定义了话题列表的请求参数
type TopicListReq struct {
	request.PageReq
	CategoryID  uint64 `json:"categoryId,omitempty" binding:"omitempty,gt=0" example:"1"` // 按分类ID筛选
	CategoryPID uint64 `json:"pid,omitempty" example:"10"`                                // 按父话题一级TAB ID筛选
	PTopicName  string `json:"pTopicName,omitempty" example:"美国国会"`                       // 按父话题标题模糊搜索
	SortBy      string `json:"sortBy,omitempty" example:"total_volume desc"`              // 排序字段, 例如: total_volume desc, end asc
	IsFavorite  *bool  `json:"isFavorite,omitempty" example:"true"`                       // 是否收藏
}

// ListParentsReq 定义了获取父话题列表的请求参数
type ListParentsReq struct {
	CategoryID uint64 `json:"categoryId,omitempty" binding:"omitempty,gt=0" example:"1"` // 按分类ID筛选
	Title      string `json:"title,omitempty" example:"赛事"`                              // 按父话题标题模糊搜索
}

// List 返回话题列表
// @Summary      获取话题列表
// @Description  根据提供的筛选条件，分页获取话题列表。
// @Description
// @Description  **返回示例:**
// @Description  ```json
// @Description  {
// @Description    "requestID": "cc8b9435-1be2-48ca-bb8a-b77825da60e9",
// @Description    "code": 200,
// @Description    "message": "success",
// @Description    "data": {
// @Description      "list": [
// @Description        {
// @Description          "id": 202,
// @Description          "pid": 0,
// @Description          "categoryId": 4,
// @Description          "categoryPID": 1,
// @Description          "categoryTree": "/1/4",
// @Description          "hot": 0,
// @Description          "title": "明天10月07日会吹台风吗？",
// @Description          "status": "OPEN",
// @Description          "type": "MULTIPLE",
// @Description          "isFavorite": false,
// @Description          "start": 1759825296,
// @Description          "end": 1759911696,
// @Description          "totalVolume": 0,
// @Description          "totalShares": 0,
// @Description          "options": [],
// @Description          "children": [
// @Description            {
// @Description              "id": 203,
// @Description              "pid": 202,
// @Description              "title": "明天10月07日中午12点前吹台风",
// @Description              "type": "NONE",
// @Description              "options": [
// @Description                { "id": 112, "type": 0, "text": "否", "latestPrice": "0.5" },
// @Description                { "id": 111, "type": 1, "text": "是", "latestPrice": "0.5" }
// @Description              ]
// @Description            }
// @Description          ]
// @Description        },
// @Description        {
// @Description          "id": 205,
// @Description          "pid": 0,
// @Description          "categoryId": 5,
// @Description          "categoryPID": 1,
// @Description          "categoryTree": "/1/5",
// @Description          "hot": 0,
// @Description          "title": "明天10月07日会下雨吗？",
// @Description          "type": "SINGLE",
// @Description          "isFavorite": false,
// @Description          "start": 1759825296,
// @Description          "end": 1759911696,
// @Description          "totalVolume": 0,
// @Description          "totalShares": 0,
// @Description          "options": [
// @Description            { "id": 116, "type": 0, "text": "否", "latestPrice": "0.5" },
// @Description            { "id": 115, "type": 1, "text": "是", "latestPrice": "0.5" }
// @Description          ]
// @Description        }
// @Description      ],
// @Description      "total": 2,
// @Description      "page": 1,
// @Description      "pageSize": 10,
// @Description      "totalPages": 1
// @Description    }
// @Description  }
// @Description  ```
// @Tags         话题 (Topic)
// @Accept       json
// @Produce      json
// @Param        body body  TopicListReq true "请求参数"
// @Success      200        {object}  response.Response{data=response.PageResult{list=[]entity.Topic}} "成功响应"
// @Failure      400        {object}  response.Response "参数校验失败"
// @Failure      500        {object}  response.Response "服务器内部错误"
// @Router       /api/topic/list [post]
func (h *TopicHandler) List(c *gin.Context) {
	var req TopicListReq
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Error(c, response.ErrorCode, "参数校验失败: "+err.Error())
		return
	}

	req.Normalize()
	userID := getOptionalUserID(c)
	filter := &entity.TopicListFilter{
		Page:       req.Page,
		PageSize:   req.PageSize,
		PTopicName: req.PTopicName,
		SortBy:     req.SortBy,
		IsFavorite: req.IsFavorite,
	}
	if req.CategoryID > 0 {
		filter.CategoryID = &req.CategoryID
	}
	if req.CategoryPID > 0 {
		filter.CategoryPID = &req.CategoryPID
	}
	list, total, err := h.topicService.List(c.Request.Context(), filter, userID)
	if err != nil {
		h.logger.Error("获取话题列表失败", zap.Error(err), zap.Any("request", req))
		response.Error(c, response.ErrorCode, "获取数据失败")
		return
	}

	response.SuccessWithPage(c, list, total, req.Page, req.PageSize)
}

// New 返回最新话题列表
// @Summary      获取新的话题列表
// @Description  根据提供的筛选条件，分页获取话题列表。
// @Description
// @Description  **返回示例:**
// @Description  ```json
// @Description  {
// @Description    "requestID": "cc8b9435-1be2-48ca-bb8a-b77825da60e9",
// @Description    "code": 200,
// @Description    "message": "success",
// @Description    "data": {
// @Description      "list": [
// @Description        {
// @Description          "id": 202,
// @Description          "pid": 0,
// @Description          "categoryId": 4,
// @Description          "categoryPID": 1,
// @Description          "categoryTree": "/1/4",
// @Description          "hot": 0,
// @Description          "title": "明天10月07日会吹台风吗？",
// @Description          "status": "OPEN",
// @Description          "type": "MULTIPLE",
// @Description          "isFavorite": false,
// @Description          "start": 1759825296,
// @Description          "end": 1759911696,
// @Description          "totalVolume": 0,
// @Description          "totalShares": 0,
// @Description          "options": [],
// @Description          "children": [
// @Description            {
// @Description              "id": 203,
// @Description              "pid": 202,
// @Description              "title": "明天10月07日中午12点前吹台风",
// @Description              "type": "NONE",
// @Description              "options": [
// @Description                { "id": 112, "type": 0, "text": "否", "latestPrice": "0.5" },
// @Description                { "id": 111, "type": 1, "text": "是", "latestPrice": "0.5" }
// @Description              ]
// @Description            }
// @Description          ]
// @Description        },
// @Description        {
// @Description          "id": 205,
// @Description          "pid": 0,
// @Description          "categoryId": 5,
// @Description          "categoryPID": 1,
// @Description          "categoryTree": "/1/5",
// @Description          "hot": 0,
// @Description          "title": "明天10月07日会下雨吗？",
// @Description          "type": "SINGLE",
// @Description          "isFavorite": false,
// @Description          "start": 1759825296,
// @Description          "end": 1759911696,
// @Description          "totalVolume": 0,
// @Description          "totalShares": 0,
// @Description          "options": [
// @Description            { "id": 116, "type": 0, "text": "否", "latestPrice": "0.5" },
// @Description            { "id": 115, "type": 1, "text": "是", "latestPrice": "0.5" }
// @Description          ]
// @Description        }
// @Description      ],
// @Description      "total": 2,
// @Description      "page": 1,
// @Description      "pageSize": 10,
// @Description      "totalPages": 1
// @Description    }
// @Description  }
// @Description  ```
// @Tags         话题 (Topic)
// @Accept       json
// @Produce      json
// @Param        body body  TopicListReq true "请求参数"
// @Success      200        {object}  response.Response{data=response.PageResult{list=[]entity.Topic}} "成功响应"
// @Failure      400        {object}  response.Response "参数校验失败"
// @Failure      500        {object}  response.Response "服务器内部错误"
// @Router       /api/topic/list-new [post]
func (h *TopicHandler) New(c *gin.Context) {
	var req TopicListReq
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Error(c, response.ErrorCode, "参数校验失败: "+err.Error())
		return
	}

	req.Normalize()
	userID := getOptionalUserID(c)
	req.SortBy = "start DESC"
	filter := &entity.TopicListFilter{
		Page:       req.Page,
		PageSize:   req.PageSize,
		PTopicName: req.PTopicName,
		SortBy:     req.SortBy,
		IsFavorite: req.IsFavorite,
	}
	if req.CategoryID > 0 {
		filter.CategoryID = &req.CategoryID
	}
	if req.CategoryPID > 0 {
		filter.CategoryPID = &req.CategoryPID
	}

	list, total, err := h.topicService.List(c.Request.Context(), filter, userID)
	if err != nil {
		h.logger.Error("获取话题列表失败", zap.Error(err), zap.Any("request", req))
		response.Error(c, response.ErrorCode, "获取数据失败")
		return
	}

	response.SuccessWithPage(c, list, total, req.Page, req.PageSize)
}

// Hot 返回热点话题列表
// @Summary      获取热点话题列表
// @Description  根据提供的筛选条件，分页获取话题列表。
// @Description
// @Description  **返回示例:**
// @Description  ```json
// @Description  {
// @Description    "requestID": "cc8b9435-1be2-48ca-bb8a-b77825da60e9",
// @Description    "code": 200,
// @Description    "message": "success",
// @Description    "data": {
// @Description      "list": [
// @Description        {
// @Description          "id": 202,
// @Description          "pid": 0,
// @Description          "categoryId": 4,
// @Description          "categoryPID": 1,
// @Description          "categoryTree": "/1/4",
// @Description          "hot": 0,
// @Description          "title": "明天10月07日会吹台风吗？",
// @Description          "status": "OPEN",
// @Description          "type": "MULTIPLE",
// @Description          "isFavorite": false,
// @Description          "start": 1759825296,
// @Description          "end": 1759911696,
// @Description          "totalVolume": 0,
// @Description          "totalShares": 0,
// @Description          "options": [],
// @Description          "children": [
// @Description            {
// @Description              "id": 203,
// @Description              "pid": 202,
// @Description              "title": "明天10月07日中午12点前吹台风",
// @Description              "type": "NONE",
// @Description              "options": [
// @Description                { "id": 112, "type": 0, "text": "否", "latestPrice": "0.5" },
// @Description                { "id": 111, "type": 1, "text": "是", "latestPrice": "0.5" }
// @Description              ]
// @Description            }
// @Description          ]
// @Description        },
// @Description        {
// @Description          "id": 205,
// @Description          "pid": 0,
// @Description          "categoryId": 5,
// @Description          "categoryPID": 1,
// @Description          "categoryTree": "/1/5",
// @Description          "hot": 0,
// @Description          "title": "明天10月07日会下雨吗？",
// @Description          "type": "SINGLE",
// @Description          "isFavorite": false,
// @Description          "start": 1759825296,
// @Description          "end": 1759911696,
// @Description          "totalVolume": 0,
// @Description          "totalShares": 0,
// @Description          "options": [
// @Description            { "id": 116, "type": 0, "text": "否", "latestPrice": "0.5" },
// @Description            { "id": 115, "type": 1, "text": "是", "latestPrice": "0.5" }
// @Description          ]
// @Description        }
// @Description      ],
// @Description      "total": 2,
// @Description      "page": 1,
// @Description      "pageSize": 10,
// @Description      "totalPages": 1
// @Description    }
// @Description  }
// @Description  ```
// @Tags         话题 (Topic)
// @Accept       json
// @Produce      json
// @Param        body body  TopicListReq true "请求参数"
// @Success      200        {object}  response.Response{data=response.PageResult{list=[]entity.Topic}} "成功响应"
// @Failure      400        {object}  response.Response "参数校验失败"
// @Failure      500        {object}  response.Response "服务器内部错误"
// @Router       /api/topic/list-hot [post]
func (h *TopicHandler) Hot(c *gin.Context) {
	var req TopicListReq
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Error(c, response.ErrorCode, "参数校验失败: "+err.Error())
		return
	}

	req.Normalize()
	userID := getOptionalUserID(c)
	var isHot uint64 = 1
	filter := &entity.TopicListFilter{
		Page:       req.Page,
		PageSize:   req.PageSize,
		PTopicName: req.PTopicName,
		SortBy:     req.SortBy,
		Hot:        &isHot,
		IsFavorite: req.IsFavorite,
	}

	if req.CategoryID > 0 {
		filter.CategoryID = &req.CategoryID
	}
	if req.CategoryPID > 0 {
		filter.CategoryPID = &req.CategoryPID
	}
	list, total, err := h.topicService.List(c.Request.Context(), filter, userID)
	if err != nil {
		h.logger.Error("获取话题列表失败", zap.Error(err), zap.Any("request", req))
		response.Error(c, response.ErrorCode, "获取数据失败")
		return
	}

	response.SuccessWithPage(c, list, total, req.Page, req.PageSize)
}

// ListParents 返回指定分类下的父话题列表（已弃用）
// @Summary      获取父话题筛选列表（已弃用）
// @Description  获取指定主分类下的所有父话题，用于前端二级筛选菜单。
// @Tags         话题 (Topic)
// @Produce      json
// @Param        body body  ListParentsReq true "请求参数"
// @Success      200        {object}  response.Response{data=[]service.ParentTopicDTO} "成功响应"
// @Failure      400        {object}  response.Response "参数校验失败"
// @Failure      500        {object}  response.Response "服务器内部错误"
// @Router       /api/topic/parents [post]
func (h *TopicHandler) ListParents(c *gin.Context) {
	var req ListParentsReq
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Error(c, response.ErrorCode, "参数校验失败: "+err.Error())
		return
	}

	// 调用 Service 层获取数据
	list, err := h.topicService.ListParentsByCategoryID(c.Request.Context(), req.CategoryID, req.Title)
	if err != nil {
		h.logger.Error("获取父话题列表失败", zap.Error(err), zap.Any("request", req))
		response.Error(c, response.ErrorCode, "获取数据失败")
		return
	}

	response.Success(c, list)
}

// TopicCategories 获取所有启用的话题分类
// @Summary      获取话题分类列表
// @Description  获取所有状态为启用的话题分类。数据以树状结构返回，子分类会被置于其父分类的 `children` 字段中。
// @Description
// @Description  **返回范例:**
// @Description  ```json
// @Description  {
// @Description    "requestID": "d4846ab4-b595-4e96-8993-1a5b7dc5679d",
// @Description    "code": 200,
// @Description    "message": "success",
// @Description    "data": [
// @Description      {
// @Description        "id": 1,
// @Description        "parentId": 0,
// @Description        "name": "政治",
// @Description        "description": "<p>是否是凤飞飞俄方</p>",
// @Description        "sort": 8,
// @Description        "status": 1,
// @Description        "style": "DEFAULT",
// @Description        "children": [
// @Description          {
// @Description            "id": 4,
// @Description            "parentId": 1,
// @Description            "name": "关税战",
// @Description            "description": "<p>是否是凤飞飞俄方</p>",
// @Description            "sort": 8,
// @Description            "status": 1,
// @Description            "style": "DEFAULT"
// @Description          },
// @Description          {
// @Description            "id": 5,
// @Description            "parentId": 1,
// @Description            "name": "俄乌冲突",
// @Description            "description": "<p>是否是凤飞飞俄方</p>",
// @Description            "sort": 9,
// @Description            "status": 1,
// @Description            "style": "DEFAULT"
// @Description          }
// @Description        ]
// @Description      },
// @Description      {
// @Description        "id": 2,
// @Description        "parentId": 0,
// @Description        "name": "科技",
// @Description        "sort": 20,
// @Description        "status": 1,
// @Description        "style": "HIGHLIGHT"
// @Description      },
// @Description      {
// @Description        "id": 3,
// @Description        "parentId": 0,
// @Description        "name": "体育",
// @Description        "sort": 30,
// @Description        "status": 1,
// @Description        "style": "CARD"
// @Description      }
// @Description    ]
// @Description  }
// @Description  ```
// @Tags         话题 (Topic)
// @Accept       json
// @Produce      json
// @Success      200 {object} response.Response{data=[]entity.TopicCategory} "成功响应，返回树状结构的分类列表"
// @Failure      500 {object} response.Response "服务器内部错误"
// @Router       /api/topic/categories [post]
func (h *TopicHandler) TopicCategories(c *gin.Context) {
	// 调用 Service 层获取数据
	list, err := h.categoryService.ListActive(c.Request.Context())
	if err != nil {
		h.logger.Error("获取话题分类列表失败", zap.Error(err))
		response.Error(c, response.ErrorCode, "获取数据失败")
		return
	}

	// 成功返回分类列表
	response.Success(c, list)
}

// TopicViewReq 定义了话题详情的请求参数
type TopicViewReq struct {
	TopicID uint64 `json:"topicId" binding:"required,gt=0" example:"101"` // 话题的唯一ID
}

// View 返回单一的话题详细资讯
// @Summary      获取话题详情
// @Description  根据话题ID返回其详细信息。
// @Description  - 如果是 **MULTIPLE** 类型的话题，会返回父话题的完整结构，并在 `children` 字段中包含其下所有的子话题列表。
// @Description  - 如果是 **SINGLE** 类型的话题，则直接返回该话题信息，并包含其自身的 `options` 字段。
// @Description  ---
// @Description  **返回范例 (多话题 MULTIPLE):**
// @Description  ```json
// @Description  {
// @Description    "requestID": "3ba538e4-2b0b-42b5-8e1d-b4e3230d69d6",
// @Description    "code": 200,
// @Description    "message": "success",
// @Description    "data": {
// @Description      "id": 202,
// @Description      "pid": 0,
// @Description      "type": "MULTIPLE",
// @Description      "title": "明天10月07日会吹台风吗？",
// @Description      "options": null,
// @Description      "children": [
// @Description        {
// @Description          "id": 203,
// @Description          "pid": 202,
// @Description          "parentType": "MULTIPLE",
// @Description          "title": "明天10月07日中午12点前吹台风",
// @Description          "type": "NONE",
// @Description          "options": [
// @Description            { "id": 112, "topicId": 203, "type": 0, "text": "否", "latestPrice": "0.5" },
// @Description            { "id": 111, "topicId": 203, "type": 1, "text": "是", "latestPrice": "0.5" }
// @Description          ]
// @Description        },
// @Description        {
// @Description          "id": 204,
// @Description          "pid": 202,
// @Description          "parentType": "MULTIPLE",
// @Description          "title": "明天10月07日傍晚18点后吹台风",
// @Description          "type": "NONE",
// @Description          "options": [
// @Description            { "id": 114, "topicId": 204, "type": 0, "text": "否", "latestPrice": "0.5" },
// @Description            { "id": 113, "topicId": 204, "type": 1, "text": "是", "latestPrice": "0.5" }
// @Description          ]
// @Description        }
// @Description      ]
// @Description    }
// @Description  }
// @Description  ```
// @Description  ---
// @Description  **返回范例 (单话题 SINGLE):**
// @Description  ```json
// @Description  {
// @Description    "requestID": "cc954c8a-28bc-4d9f-8828-6442f6a304e3",
// @Description    "code": 200,
// @Description    "message": "success",
// @Description    "data": {
// @Description      "id": 205,
// @Description      "pid": 0,
// @Description      "title": "明天10月07日会下雨吗？",
// @Description      "type": "SINGLE",
// @Description      "options": [
// @Description        {
// @Description          "id": 116,
// @Description          "topicId": 205,
// @Description          "type": 0,
// @Description          "text": "否",
// @Description          "latestPrice": "0.5"
// @Description        },
// @Description        {
// @Description          "id": 115,
// @Description          "topicId": 205,
// @Description          "type": 1,
// @Description          "text": "是",
// @Description          "latestPrice": "0.5"
// @Description        }
// @Description      ]
// @Description    }
// @Description  }
// @Description  ```
// @Tags         话题 (Topic)
// @Accept       json
// @Produce      json
// @Param        body body  TopicViewReq true "请求参数"
// @Success      200 {object} response.Response{data=entity.Topic} "成功响应"
// @Failure      404 {object} response.Response "话题不存在"
// @Failure      500 {object} response.Response "服务器内部错误"
// @Router       /api/topic/view [post]
func (h *TopicHandler) View(c *gin.Context) {
	var req TopicViewReq
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Error(c, response.ErrorCode, "参数校验失败: "+err.Error())
		return
	}

	userID := getOptionalUserID(c)
	topic, err := h.topicService.GetByID(c.Request.Context(), req.TopicID, userID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			response.Error(c, response.ErrorCode, "话题不存在")
			return
		}
		h.logger.Error("获取话题详情失败", zap.Error(err), zap.Uint64("topicId", req.TopicID))
		response.Error(c, response.ErrorCode, "获取数据失败")
		return
	}

	response.Success(c, topic)
}

// KlineReq 定义了获取K线数据的请求参数
type KlineReq struct {
	TopicID        uint64   `json:"topicId,omitempty" example:"101"`                                       // 话题ID (与topicOptionIds二选一)
	TopicOptionIDs []uint64 `json:"topicOptionIds,omitempty" example:"201,202"`                            // 话题选项ID数组 (与topicId二选一)
	Period         string   `json:"period" binding:"required,oneof=1m 5m 15m 1h 2h 4h 6h 1d" example:"1h"` // K线周期
	StartTime      *int64   `json:"startTime,omitempty" example:"1662109800"`                              // 开始时间戳 (秒)
	EndTime        *int64   `json:"endTime,omitempty" example:"1662196200"`                                // 结束时间戳 (秒)
	Limit          int      `json:"limit,omitempty" example:"500"`                                         // 数量限制，默认500
}

// Kline 获取K线数据
// @Summary      获取K线数据 (OHLCV)
// @Description  高效获取一个或多个话题选项在指定周期内的K线（蜡烛图）数据。
// @Description
// @Description  **请求说明:**
// @Description  - `topicId` 和 `topicOptionIds` 至少需要提供一个。如果提供了 `topicId`，则会返回该话题下所有选项的K线数据。
// @Description  - 支持的K线周期 `period` 包括: `1m`, `5m`, `15m`, `1h`, `2h`, `4h`, `6h`, `1d`。
// @Description
// @Description  **响应结构:**
// @Description  - 响应体 `data` 是一个 Map，其中 `key` 为话题选项ID (`topicOptionId`) 的字符串，`value` 为对应的K线数据数组。
// @Description  - 每条K线数据是一个包含6个元素的数组: `[Unix时间戳 (秒), "开盘价", "最高价", "最低价", "收盘价", "成交量"]`。
// @Description  - **注意**：为保证精度，所有价格和成交量均以**字符串**形式返回。
// @Description
// @Description  **返回示例:**
// @Description  ```json
// @Description  {
// @Description    "requestID": "f1b2c3d4...",
// @Description    "code": 200,
// @Description    "message": "success",
// @Description    "data": {
// @Description      "201": [
// @Description        [1662109800, "0.55", "0.58", "0.54", "0.57", "1200.50"],
// @Description        [1662113400, "0.57", "0.60", "0.56", "0.59", "1500.00"]
// @Description      ],
// @Description      "202": [
// @Description        [1662109800, "0.45", "0.46", "0.42", "0.43", "1150.75"],
// @Description        [1662113400, "0.43", "0.44", "0.40", "0.41", "1450.25"]
// @Description      ]
// @Description    }
// @Description  }
// @Description  ```
// @Tags         话题 (Topic)
// @Accept       json
// @Produce      json
// @Param        body body  KlineReq true "请求参数"
// @Success      200 {object} response.Response{data=map[string][][]interface{}} "成功响应，详细结构请参考接口描述中的示例"
// @Failure      400 {object} response.Response "请求参数错误"
// @Failure      500 {object} response.Response "服务器内部错误"
// @Router       /api/topic/kline [post]
func (h *TopicHandler) Kline(c *gin.Context) {
	var req KlineReq
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Error(c, response.ErrorCode, "参数校验失败: "+err.Error())
		return
	}

	// 参数逻辑校验
	if req.TopicID == 0 && len(req.TopicOptionIDs) == 0 {
		response.Error(c, response.ErrorCode, "topicId 和 topicOptionIds 必须至少提供一个")
		return
	}

	filter := &query.KLineFilter{
		TopicID:        req.TopicID,
		TopicOptionIDs: req.TopicOptionIDs,
		Period:         req.Period,
		Limit:          req.Limit,
	}

	if req.StartTime != nil {
		st := time.Unix(*req.StartTime, 0)
		filter.StartTime = &st
	}
	if req.EndTime != nil {
		et := time.Unix(*req.EndTime, 0)
		filter.EndTime = &et
	}

	// 调用 Service 层
	klineData, err := h.topicService.GetKLines(c.Request.Context(), filter)
	if err != nil {
		h.logger.Error("获取K线数据失败", zap.Error(err))
		response.Error(c, response.ErrorCode, "获取K线数据失败")
		return
	}

	response.Success(c, klineData)
}

// ListHoldersReq 定义了获取持有者列表的请求参数
type ListHoldersReq struct {
	request.PageReq
	OptionID uint64 `json:"optionId" binding:"required,gt=0" example:"201"` // 话题选项ID
}

// ListHolders 获取话题选项的持有者列表
// @Summary      获取话题选项的持有者列表
// @Description  根据话题选项ID，分页获取其所有持有者信息及持股比例。
// @Tags         话题 (Topic)
// @Accept       json
// @Produce      json
// @Param        body body  ListHoldersReq true "请求参数"
// @Success      200 {object} response.Response{data=response.PageResult{list=[]service.HolderDetailDTO}} "成功响应"
// @Failure      400 {object} response.Response "参数校验失败"
// @Failure      500 {object} response.Response "服务器内部错误"
// @Router       /api/topic/holders [post]
func (h *TopicHandler) ListHolders(c *gin.Context) {
	var req ListHoldersReq
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Error(c, response.ErrorCode, "参数校验失败: "+err.Error())
		return
	}
	req.Normalize()

	list, total, err := h.userShareService.ListOptionHolders(c.Request.Context(), req.OptionID, req.Page, req.PageSize)
	if err != nil {
		h.logger.Error("获取持有者列表失败", zap.Error(err), zap.Uint64("optionId", req.OptionID))
		response.Error(c, response.ErrorCode, "获取数据失败")
		return
	}

	response.SuccessWithPage(c, list, total, req.Page, req.PageSize)
}

// TopicOpenOrdersReq 定义了查询公开委托列表的请求参数
type TopicOpenOrdersReq struct {
	request.PageReq
	TopicID   uint64           `json:"topicId,omitempty" binding:"omitempty,gt=0"`             // [可选] 按话题ID筛选
	OptionID  uint64           `json:"optionId,omitempty" binding:"omitempty,gt=0"`            // [可选] 按选项ID筛选
	OrderType entity.OrderSide `json:"orderType,omitempty" binding:"omitempty,oneof=BUY SELL"` // [可选] 按订单方向筛选
}

// ListOpenOrders 获取话题的公开委托列表
// @Summary      获取话题的公开委托列表
// @Description  根据筛选条件，分页获取市场上所有未完成的订单（挂单），并返回当前条件下的最优买卖价格。此接口为公开数据，无需认证。
// @Description
// @Description  **返回示例:**
// @Description  ```json
// @Description  {
// @Description    "requestID": "11b96685-a814-4f19-95d2-06d1cd4ab943",
// @Description    "code": 200,
// @Description    "message": "success",
// @Description    "data": {
// @Description      "list": [
// @Description        {
// @Description          "id": 1002,
// @Description          "userId": 8002,
// @Description          "topicId": 148,
// @Description          "optionId": 37,
// @Description          "orderType": "SELL",
// @Description          "category": "LIMIT",
// @Description          "price": 0.68,
// @Description          "totalQuantity": 100,
// @Description          "filledQuantity": 0,
// @Description          "unfilledQuantity": 100,
// @Description          "status": "OPEN"
// @Description        },
// @Description        {
// @Description          "id": 1001,
// @Description          "userId": 8001,
// @Description          "topicId": 148,
// @Description          "optionId": 37,
// @Description          "orderType": "BUY",
// @Description          "category": "LIMIT",
// @Description          "price": 0.65,
// @Description          "totalQuantity": 50,
// @Description          "filledQuantity": 0,
// @Description          "unfilledQuantity": 50,
// @Description          "status": "OPEN"
// @Description        }
// @Description      ],
// @Description      "total": 20,
// @Description      "page": 1,
// @Description      "pageSize": 10,
// @Description      "totalPages": 2,
// @Description      "bestBuyPrice": "0.65",
// @Description      "bestSellPrice": "0.68"
// @Description      "latestPrice": "0.46"
// @Description    }
// @Description  }
// @Description  ```
// @Tags         话题 (Topic)
// @Accept       json
// @Produce      json
// @Param        body body  TopicOpenOrdersReq true "请求参数"
// @Success      200 {object} response.Response{data=service.TopicOpenOrdersResp} "成功响应"
// @Failure      400 {object} response.Response "参数校验失败"
// @Failure      500 {object} response.Response "服务器内部错误"
// @Router       /api/topic/open-orders [post]
func (h *TopicHandler) ListOpenOrders(c *gin.Context) {
	var req TopicOpenOrdersReq
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Error(c, response.ErrorCode, "参数校验失败: "+err.Error())
		return
	}
	req.Normalize()

	filter := &query.PublicOpenOrdersFilter{
		Page:      req.Page,
		PageSize:  req.PageSize,
		TopicID:   req.TopicID,
		OptionID:  req.OptionID,
		OrderType: req.OrderType,
	}

	data, err := h.topicService.ListPublicOpenOrders(c.Request.Context(), filter)
	if err != nil {
		h.logger.Error("获取公开委托列表失败", zap.Error(err), zap.Any("request", req))
		response.Error(c, response.ErrorCode, "获取数据失败")
		return
	}

	response.Success(c, data)
}
