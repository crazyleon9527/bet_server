package dao

import (
	"context"
	"time"

	"github.com/hashrace/bet-server/internal/model/entity"
	"github.com/hashrace/bet-server/internal/trader/engine"
	"github.com/hashrace/bet-server/pkg/logger"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

// TopicRepository 定义了话题仓库的接口
type TopicRepository interface {
	IBaseRepository[entity.Topic]

	// FindAllByStatus 分页查询特定状态的所有话题
	FindAllByStatus(ctx context.Context, status entity.TopicStatus, page, pageSize uint64) ([]*entity.Topic, int64, error)
	// FindAllByCategoryID 分页查询特定分类下的所有话题
	FindAllByCategoryID(ctx context.Context, categoryID uint64, page, pageSize uint64) ([]*entity.Topic, int64, error)
	// FindAllParentsByCategoryID 获取指定分类下的所有父话题 (pid=0)
	FindAllParentsByCategoryID(ctx context.Context, categoryID uint64, title string) ([]*entity.Topic, error)
	// FindAllByTopicName 获取所有记录根据主话题
	FindAllByTopicName(ctx context.Context, filter *entity.TopicListFilter, userID uint64) ([]*entity.Topic, int64, error)
	// FindByIDWithDetails 根据ID获取详细资讯
	FindByIDWithDetails(ctx context.Context, id uint64) (*entity.Topic, error)
	// UpdateStatusInTx 在事务中更新话题状态
	UpdateStatusInTx(ctx context.Context, tx *gorm.DB, topicID uint64, status entity.TopicStatus) error
	// UpdateSettlementResultInTx 在事务中更新结算情况
	UpdateSettlementResultInTx(ctx context.Context, tx *gorm.DB, topicID uint64, winOptionID uint64, status entity.TopicStatus) error
	// FindResolvedTopicsInPeriod 根据范围获取已经结算的话题
	FindResolvedTopicsInPeriod(ctx context.Context, startTime time.Time, endTime time.Time) ([]*entity.Topic, error)
	// FindChildrenWithOptionsByPID 根据父ID查找所有子话题，并预加载它们的选项
	FindChildrenWithOptionsByPID(ctx context.Context, pid uint64) ([]*entity.Topic, error)
}

// topicRepository 是 TopicRepository 的实现
type topicRepository struct {
	*baseRepository[entity.Topic]
	db           *gorm.DB
	tradeRepo    TradeRepository
	traderEngine *engine.Engine
}

// NewTopicRepository 的构造函数
func NewTopicRepository(
	db *gorm.DB,
	tradeRepo TradeRepository,
	traderEngine *engine.Engine,
) TopicRepository {
	return &topicRepository{
		baseRepository: &baseRepository[entity.Topic]{db: db},
		db:             db,
		tradeRepo:      tradeRepo,
		traderEngine:   traderEngine,
	}
}

// FindAllByStatus 的具体实现
func (r *topicRepository) FindAllByStatus(ctx context.Context, status entity.TopicStatus, page, pageSize uint64) ([]*entity.Topic, int64, error) {
	var topics []*entity.Topic
	var total int64

	query := r.db.WithContext(ctx).Model(&entity.Topic{}).Where("status = ?", status)

	err := query.Count(&total).Error
	if err != nil {
		return nil, 0, err
	}

	err = query.Scopes(Paginate(page, pageSize)).Order("id DESC").Find(&topics).Error
	if err != nil {
		return nil, 0, err
	}
	return topics, total, nil
}

// FindAllByCategoryID 的具体实现
func (r *topicRepository) FindAllByCategoryID(ctx context.Context, categoryID uint64, page, pageSize uint64) ([]*entity.Topic, int64, error) {
	var topics []*entity.Topic
	var total int64

	query := r.db.WithContext(ctx).Model(&entity.Topic{}).Where("category_id = ?", categoryID)

	err := query.Count(&total).Error
	if err != nil {
		return nil, 0, err
	}

	err = query.Scopes(Paginate(page, pageSize)).Order("id DESC").Find(&topics).Error
	if err != nil {
		return nil, 0, err
	}
	return topics, total, nil
}

// FindAllParentsByCategoryID 的具体实现
func (r *topicRepository) FindAllParentsByCategoryID(ctx context.Context, categoryID uint64, title string) ([]*entity.Topic, error) {
	var topics []*entity.Topic

	model := r.db.WithContext(ctx).Model(&entity.Topic{}).Where("pid = ?", 0)
	model = model.Where("? BETWEEN start AND end", time.Now())
	if categoryID > 0 {
		model.Where("category_id = ?", categoryID)
	}

	if len(title) > 0 {
		model.Where("title LIKE ?", "%"+title+"%")
	}

	err := model.Order("id DESC").Find(&topics).Error
	if err != nil {
		return nil, err
	}
	return topics, nil
}

// FindAllByTopicName 实现查找所有记录（带分页），并为 MULTIPLE 类型的话题附加子话题
func (r *topicRepository) FindAllByTopicName(ctx context.Context, filter *entity.TopicListFilter, userID uint64) ([]*entity.Topic, int64, error) {
	return r.findParentsAndAttachChildren(ctx, filter, userID)
}

// findParentsAndAttachChildren 查找父话题并附加子话题
func (r *topicRepository) findParentsAndAttachChildren(ctx context.Context, filter *entity.TopicListFilter, userID uint64) ([]*entity.Topic, int64, error) {
	var parentTopics []*entity.Topic
	var total int64

	// 1. 构建一个包含所有 JOIN 和 WHERE 条件的基础查询模型
	baseModel := r.db.Model(&entity.Topic{}).WithContext(ctx)

	if userID > 0 {
		// 用户已登录，我们总是 JOIN 收藏表以用于排序和过滤
		baseModel = baseModel.
			Joins("LEFT JOIN topics AS children ON topics.id = children.pid").
			Joins(
				"LEFT JOIN user_topic_favorites AS fav_parent ON topics.id = fav_parent.topic_id AND fav_parent.user_id = ? AND fav_parent.status = 1",
				userID, //
			).
			Joins(
				"LEFT JOIN user_topic_favorites AS fav_child ON children.id = fav_child.topic_id AND fav_child.user_id = ? AND fav_child.status = 1",
				userID, //
			).
			Select( // 选出 topics 表所有字段，并附加用于排序的别名
				"topics.*",
				"CASE WHEN (fav_parent.id IS NOT NULL OR fav_child.id IS NOT NULL) THEN 1 ELSE 0 END AS is_favorite_status",
				// 使用 GREATEST 获取父话题或子话题中最新的收藏时间
				"GREATEST(COALESCE(UNIX_TIMESTAMP(fav_parent.updated_at), 0), COALESCE(UNIX_TIMESTAMP(fav_child.updated_at), 0)) AS favorite_time",
			)

		if filter.IsFavorite != nil && *filter.IsFavorite {
			baseModel = baseModel.Where("fav_parent.id IS NOT NULL OR fav_child.id IS NOT NULL") //
		}
	}

	// 2. 附加基础 WHERE 条件
	baseModel = baseModel.Where("topics.pid = ?", 0).
		Where("topics.type IN (?)", []entity.TopicType{entity.TopicTypeMultiple, entity.TopicTypeSingle}).
		Where("? BETWEEN topics.start AND topics.end", time.Now())

	if filter.CategoryID != nil {
		baseModel = baseModel.Where("topics.category_id = ?", *filter.CategoryID)
	}
	if filter.CategoryPID != nil {
		baseModel = baseModel.Where("topics.category_pid = ?", *filter.CategoryPID)
	}
	if filter.Hot != nil {
		baseModel = baseModel.Where("topics.hot = ?", *filter.Hot)
	}
	if len(filter.PTopicName) > 0 {
		baseModel = baseModel.Where("topics.title LIKE ?", "%"+filter.PTopicName+"%")
	}

	// 2. 在一个独立的会话中执行 Count 操作
	// 这样，对 countDB 添加的 .Distinct() 不会影响到 baseModel
	countDB := baseModel.Session(&gorm.Session{})
	if err := countDB.Distinct("topics.id").Count(&total).Error; err != nil {
		return nil, 0, err
	}

	if total == 0 {
		return parentTopics, 0, nil
	}

	// 3. 在基础模型上添加排序、分页和用于 Find 操作的 Distinct 子句
	findModel := baseModel
	// 检查是否为“仅看收藏”的特殊排序情况
	isViewingFavoritesOnly := userID > 0 && filter.IsFavorite != nil && *filter.IsFavorite
	if isViewingFavoritesOnly {
		// 用户已登录，且只看收藏, 按收藏时间倒序
		var prioritySort = "favorite_time DESC"
		if len(filter.SortBy) > 0 {
			// 允许用户自定义排序（例如按收藏时间升序）
			findModel = findModel.Order(filter.SortBy)
		} else {
			// 默认按收藏时间倒序
			findModel = findModel.Order(prioritySort)
		}
	} else {

		// 排序: 按话题创建时间倒序 (或用户指定的其他排序方式)
		if len(filter.SortBy) > 0 {
			findModel = findModel.Order(filter.SortBy)
		} else {
			// 默认按话题创建时间倒序
			findModel = findModel.Order("topics.created_at DESC")
		}
	}

	if userID > 0 {
		findModel = findModel.Distinct()
	} else if filter.IsFavorite != nil && *filter.IsFavorite {
		findModel = findModel.Distinct("topics.*")
	}

	if err := findModel.Scopes(Paginate(filter.Page, filter.PageSize)).Preload("Options").Find(&parentTopics).Error; err != nil {
		return nil, 0, err
	}

	if len(parentTopics) == 0 {
		return parentTopics, total, nil
	}

	// 针对 MULTIPLE 类型的子话题处理
	multipleParentIDs := make([]uint64, 0)
	for _, topic := range parentTopics {
		if topic.Type == entity.TopicTypeMultiple {
			multipleParentIDs = append(multipleParentIDs, topic.ID)
		}
	}

	var allChildren []*entity.Topic
	if len(multipleParentIDs) > 0 {
		err := r.db.WithContext(ctx).
			Where("pid IN ?", multipleParentIDs).
			Preload("Options").
			Find(&allChildren).Error
		if err != nil {
			logger.Error(ctx, "查询子话题失败", zap.Error(err))
		}
	}

	// 收集所有需要查询价格的 optionID (包括 SINGLE 话题自身的选项和 MULTIPLE 话题的子话题选项)
	optionIDs := make([]uint64, 0)
	for _, child := range allChildren { // 收集 MULTIPLE 话题的子话题的 optionID
		for _, option := range child.Options {
			optionIDs = append(optionIDs, option.ID)
		}
	}
	for _, parent := range parentTopics { // 收集 SINGLE 话题自身的 optionID
		if parent.Type == entity.TopicTypeSingle {
			for _, option := range parent.Options {
				optionIDs = append(optionIDs, option.ID)
			}
		}
	}

	// 为 MULTIPLE 话题的子话题填充价格并分组
	childrenMap := make(map[uint64][]*entity.Topic)
	for _, child := range allChildren {
		for _, option := range child.Options {
			lastTradePrice := r.traderEngine.GetLastTradePrice(ctx, option.MarketSymbol)
			option.LatestPrice = &lastTradePrice
		}
		childrenMap[child.Pid] = append(childrenMap[child.Pid], child)
	}

	// 遍历父话题，附加子话题，并为 SINGLE 话题填充价格
	for _, parent := range parentTopics {
		if parent.Type == entity.TopicTypeMultiple {
			if children, ok := childrenMap[parent.ID]; ok {
				parent.Children = children
			}
		} else if parent.Type == entity.TopicTypeSingle {
			// 为 SINGLE 类型的父话题填充选项价格
			for _, option := range parent.Options {
				lastTradePrice := r.traderEngine.GetLastTradePrice(ctx, option.MarketSymbol)
				option.LatestPrice = &lastTradePrice
			}
		}
	}

	return parentTopics, total, nil
}

// findChildrenAndAttachParentInfo 仅在 filter.Pid 被指定时调用
func (r *topicRepository) findChildrenAndAttachParentInfo(ctx context.Context, filter *entity.TopicListFilter, userID uint64) ([]*entity.Topic, int64, error) {
	var models []*entity.Topic
	var total int64

	model := r.db.Model(&entity.Topic{}).WithContext(ctx)

	if filter.IsFavorite != nil && *filter.IsFavorite {
		model = model.Joins("JOIN user_topic_favorites ON topics.id = user_topic_favorites.topic_id").
			Where("user_topic_favorites.user_id = ? AND user_topic_favorites.status = 1", userID)
	}

	now := time.Now()
	model = model.Where("? BETWEEN start AND end", now)
	if filter.CategoryID != nil {
		model = model.Where("category_id = ?", *filter.CategoryID)
	}
	if filter.CategoryPID != nil {
		model = model.Where("pid = ?", *filter.CategoryPID)
	} else {
		if len(filter.PTopicName) > 0 {
			subquery := r.db.Model(&entity.Topic{}).Select("id").Where("title LIKE ?", "%"+filter.PTopicName+"%")
			model = model.Where("pid IN (?)", subquery)
		} else {
			model = model.Where("pid != ?", 0)
		}
	}
	if filter.Hot != nil {
		model = model.Where("hot = ?", *filter.Hot)
	}
	if len(filter.SortBy) > 0 {
		model = model.Order(filter.SortBy)
	} else {
		model = model.Order("start DESC")
	}

	err := model.Count(&total).Error
	if err != nil {
		return nil, 0, err
	}

	err = model.Scopes(Paginate(filter.Page, filter.PageSize)).Preload("Options").Find(&models).Error
	if err != nil {
		return nil, 0, err
	}

	optionIDs := make([]uint64, 0)
	for _, topic := range models {
		for _, option := range topic.Options {
			optionIDs = append(optionIDs, option.ID)
		}
	}

	for _, topic := range models {
		for _, option := range topic.Options {
			lastTradePrice := r.traderEngine.GetLastTradePrice(ctx, option.MarketSymbol)
			option.LatestPrice = &lastTradePrice
		}
	}

	r.attachParentInfoToChildren(ctx, models)
	return models, total, nil
}

// attachParentInfoToChildren 提取出的附加父信息逻辑
func (r *topicRepository) attachParentInfoToChildren(ctx context.Context, children []*entity.Topic) {
	parentIDs := make(map[uint64]struct{})
	for _, topic := range children {
		if topic.Pid > 0 {
			parentIDs[topic.Pid] = struct{}{}
		}
	}
	if len(parentIDs) == 0 {
		return
	}

	pidList := make([]uint64, 0, len(parentIDs))
	for id := range parentIDs {
		pidList = append(pidList, id)
	}

	var parentTopics []entity.Topic
	r.db.WithContext(ctx).Model(&entity.Topic{}).Select("id", "title", "type").Where("id IN ?", pidList).Find(&parentTopics)

	parentInfoMap := make(map[uint64]struct {
		Title string
		Type  entity.TopicType
	})
	for _, pt := range parentTopics {
		parentInfoMap[pt.ID] = struct {
			Title string
			Type  entity.TopicType
		}{Title: pt.Title, Type: pt.Type}
	}

	for _, topic := range children {
		if info, ok := parentInfoMap[topic.Pid]; ok {
			topic.ParentTitle = &info.Title
			topic.ParentType = &info.Type
		}
	}
}

// FindByIDWithDetails 根据ID获取话题详情，并根据话题类型（SINGLE/MULTIPLE）决定是否附加子话题
func (r *topicRepository) FindByIDWithDetails(ctx context.Context, id uint64) (*entity.Topic, error) {
	var initialTopic entity.Topic
	// 在初次查询时就预加载 Options
	if err := r.db.WithContext(ctx).Debug().Preload("Options").First(&initialTopic, id).Error; err != nil {
		return nil, err
	}

	var parentTopic *entity.Topic
	var err error

	// 确定操作的主体是父话题
	if initialTopic.Pid == 0 {
		parentTopic = &initialTopic
	} else {
		var p entity.Topic
		// 如果请求的是子话题，则查找其父话题，并同样预加载 Options
		if err = r.db.WithContext(ctx).Debug().Preload("Options").First(&p, initialTopic.Pid).Error; err != nil {
			return nil, err
		}
		parentTopic = &p
	}

	// A. 如果是 MULTIPLE 类型，则查找并附加 children
	if parentTopic.Type == entity.TopicTypeMultiple {
		var children []*entity.Topic
		err = r.db.WithContext(ctx).
			Where("pid = ?", parentTopic.ID).
			Preload("Options").
			Find(&children).Error
		if err != nil {
			return nil, err
		}

		// 调用辅助函数来为所有子话题填充价格
		err = r.fillLatestPricesForTopics(ctx, children...)
		if err != nil {
			return nil, err
		}

		// 为子话题设置 ParentType
		for _, child := range children {
			child.ParentType = &parentTopic.Type
		}
		parentTopic.Children = children
	}

	// B. 如果是 SINGLE 类型，则处理自身的 options
	if parentTopic.Type == entity.TopicTypeSingle {
		// SINGLE 类型没有 children，确保该字段为空
		parentTopic.Children = nil

		err = r.fillLatestPricesForTopics(ctx, parentTopic)
		if err != nil {
			return nil, err
		}
	}

	return parentTopic, nil
}

// UpdateStatusInTx 在事务中更新话题状态
func (r *topicRepository) UpdateStatusInTx(ctx context.Context, tx *gorm.DB, topicID uint64, status entity.TopicStatus) error {
	return tx.WithContext(ctx).Model(&entity.Topic{}).Where("id = ?", topicID).Update("status", status).Error
}

// UpdateSettlementResultInTx 在事务中更新结算情况
func (r *topicRepository) UpdateSettlementResultInTx(ctx context.Context, tx *gorm.DB, topicID uint64, winOptionID uint64, status entity.TopicStatus) error {
	return tx.WithContext(ctx).Model(&entity.Topic{}).Where("id = ?", topicID).Updates(map[string]interface{}{
		"win_option_id": winOptionID,
		"status":        status,
	}).Error
}

// FindResolvedTopicsInPeriod 根据范围获取已经结算的话题
func (r *topicRepository) FindResolvedTopicsInPeriod(ctx context.Context, startTime time.Time, endTime time.Time) ([]*entity.Topic, error) {
	var topics []*entity.Topic
	err := r.db.WithContext(ctx).
		Preload("Options").
		Where("status = ? AND updated_at BETWEEN ? AND ?", entity.TopicStatusResolved, startTime, endTime).
		Find(&topics).Error
	return topics, err
}

// FindChildrenWithOptionsByPID 根据父ID查找所有子话题，并预加载它们的选项
func (r *topicRepository) FindChildrenWithOptionsByPID(ctx context.Context, pid uint64) ([]*entity.Topic, error) {
	var children []*entity.Topic
	err := r.db.WithContext(ctx).
		Where("pid = ?", pid).
		Preload("Options").
		Find(&children).Error
	if err != nil {
		return nil, err
	}
	return children, nil
}

// fillLatestPricesForTopics 是一个辅助函数，用于批量为一组话题的选项填充最新价格
func (r *topicRepository) fillLatestPricesForTopics(ctx context.Context, topics ...*entity.Topic) error {
	optionIDs := make([]uint64, 0)
	for _, topic := range topics {
		for _, option := range topic.Options {
			optionIDs = append(optionIDs, option.ID)
		}
	}

	if len(optionIDs) == 0 {
		return nil
	}

	for _, topic := range topics {
		for _, option := range topic.Options {
			lastTradePrice := r.traderEngine.GetLastTradePrice(ctx, option.MarketSymbol)
			option.LatestPrice = &lastTradePrice
		}
	}
	return nil
}
