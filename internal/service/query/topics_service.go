package query

import (
	"context"
	"fmt"
	"github.com/hashrace/bet-server/internal/dao"
	"github.com/hashrace/bet-server/internal/model/entity"
	"github.com/hashrace/bet-server/internal/service/task"
	"github.com/hashrace/bet-server/pkg/logger"
	"github.com/hashrace/bet-server/pkg/response"
	"github.com/shopspring/decimal"
	"go.uber.org/zap"
	"gorm.io/gorm"
	"math"
	"time"
)

// TopicOpenOrdersResp 定义了公开委托列表的响应体
type TopicOpenOrdersResp struct {
	response.PageResult
	BestBuyPrice     *decimal.Decimal `json:"bestBuyPrice,omitempty"`               // 最优买价 (买单最高价)
	BestSellPrice    *decimal.Decimal `json:"bestSellPrice,omitempty"`              // 最优卖价 (卖单最低价)
	LatestTradePrice *decimal.Decimal `json:"latestPrice,omitempty" example:"0.66"` // 最新成交价
	TotalQuantity    uint             `json:"totalQuantity" example:"10"`           // 市面最大交易总股数
}

// TopicService 定义了话题服务的接口
type TopicService interface {
	List(ctx context.Context, filter *entity.TopicListFilter, userID uint64) (list []*entity.Topic, total int64, err error)
	GetByID(ctx context.Context, id uint64, userID uint64) (topic *entity.Topic, err error)
	ListParentsByCategoryID(ctx context.Context, categoryID uint64, title string) ([]*ParentTopicDTO, error)
	GetKLines(ctx context.Context, filter *KLineFilter) (map[uint64][][]interface{}, error)
	ListPublicOpenOrders(ctx context.Context, filter *PublicOpenOrdersFilter) (*TopicOpenOrdersResp, error)
}

// ParentTopicDTO 是一个数据传输对象，只包含父话题列表所需的最少信息
type ParentTopicDTO struct {
	ID    uint64 `json:"id"`
	Title string `json:"title"`
}

// topicService 是 TopicService 的实现
type topicService struct {
	logger          *zap.Logger
	topicRepo       dao.TopicRepository
	topicOptionRepo dao.TopicOptionRepository
	orderRepo       dao.OrderRepository
	tradeRepo       dao.TradeRepository
	klineInfluxRepo dao.TopicOptionKlineInfluxRepository
	klineCacheRepo  dao.TopicOptionKlineCacheRepository
	favRepo         dao.UserTopicFavoriteRepository
}

// NewTopicService 的构造函数
func NewTopicService(
	logger *zap.Logger,
	topicRepo dao.TopicRepository,
	topicOptionRepo dao.TopicOptionRepository,
	orderRepo dao.OrderRepository,
	tradeRepo dao.TradeRepository,
	klineInfluxRepo dao.TopicOptionKlineInfluxRepository,
	klineCacheRepo dao.TopicOptionKlineCacheRepository,
	favRepo dao.UserTopicFavoriteRepository,
) TopicService {
	return &topicService{
		logger:          logger,
		topicRepo:       topicRepo,
		topicOptionRepo: topicOptionRepo,
		orderRepo:       orderRepo,
		tradeRepo:       tradeRepo,
		klineInfluxRepo: klineInfluxRepo,
		klineCacheRepo:  klineCacheRepo,
		favRepo:         favRepo,
	}
}

// List 实现了获取话题列表的业务逻辑
func (s *topicService) List(ctx context.Context, filter *entity.TopicListFilter, userID uint64) (list []*entity.Topic, total int64, err error) {
	list, total, err = s.topicRepo.FindAllByTopicName(ctx, filter, userID)
	if err != nil {
		return nil, 0, err
	}

	// 如果用户已登录，则处理收藏状态
	if userID > 0 && len(list) > 0 {
		s.fillFavoriteStatus(ctx, userID, list)
	}

	return list, total, nil
}

// fillFavoriteStatus 这是一个私有辅助方法，用于填充收藏状态
func (s *topicService) fillFavoriteStatus(ctx context.Context, userID uint64, topics []*entity.Topic) {
	topicIDs := make([]uint64, 0, len(topics))
	for _, t := range topics {
		topicIDs = append(topicIDs, t.ID)
	}

	favMap, err := s.favRepo.FindFavoriteTopicIDsByUser(ctx, userID, topicIDs)
	if err != nil {
		// 即使查询收藏失败，也不应该中断主流程，只记录日志
		logger.Warn(ctx, "查询话题收藏状态失败", zap.Error(err), zap.Uint64("userID", userID))
		return
	}

	for _, t := range topics {
		if _, ok := favMap[t.ID]; ok {
			t.IsFavorite = true
		}
	}
}

// ListParentsByCategoryID 实现了获取父话题列表的业务逻辑
func (s *topicService) ListParentsByCategoryID(ctx context.Context, categoryID uint64, title string) ([]*ParentTopicDTO, error) {
	// 1. 调用 DAO 层获取原始的 Topic 实体列表
	topics, err := s.topicRepo.FindAllParentsByCategoryID(ctx, categoryID, title)
	if err != nil {
		return nil, err
	}

	// 2. 将 []*entity.Topic 转换为 []*ParentTopicDTO
	dtoS := make([]*ParentTopicDTO, 0, len(topics))
	for _, topic := range topics {
		dtoS = append(dtoS, &ParentTopicDTO{
			ID:    topic.ID,
			Title: topic.Title,
		})
	}

	return dtoS, nil
}

// GetByID 获取话题的详细资讯
func (s *topicService) GetByID(ctx context.Context, id uint64, userID uint64) (*entity.Topic, error) {
	// 返回的是完整的父话题+子话题结构
	topic, err := s.topicRepo.FindByIDWithDetails(ctx, id)
	if err != nil {
		return nil, err
	}

	// 如果用户已登录，则处理收藏状态
	if userID > 0 && topic != nil {
		// 收藏状态填充逻辑需要处理父话题和所有子话题
		topicsToCheck := make([]*entity.Topic, 0, len(topic.Children)+1)
		topicsToCheck = append(topicsToCheck, topic)             // 添加父话题
		topicsToCheck = append(topicsToCheck, topic.Children...) // 添加所有子话题
		s.fillFavoriteStatus(ctx, userID, topicsToCheck)
	}

	return topic, nil
}

// KLineFilter 结构体，用于传递K线查询条件
type KLineFilter struct {
	TopicID        uint64
	TopicOptionIDs []uint64
	Period         string
	StartTime      *time.Time
	EndTime        *time.Time
	Limit          int
}

// GetKLines 实现了获取K线数据的业务逻辑，并集成了Redis缓存
func (s *topicService) GetKLines(ctx context.Context, filter *KLineFilter) (map[uint64][][]interface{}, error) {
	if s.klineInfluxRepo == nil {
		return nil, fmt.Errorf("K线服务暂时不可用")
	}

	// 处理来自请求的时间戳
	var startTime, endTime *time.Time
	if filter.StartTime != nil {
		st := time.Unix(filter.StartTime.Unix(), 0)
		startTime = &st
	}
	if filter.EndTime != nil {
		et := time.Unix(filter.EndTime.Unix(), 0)
		endTime = &et
	}

	// 如果用户未提供时间范围，则设置一个默认值（例如过去24小时）
	if startTime == nil || endTime == nil {
		now := time.Now()
		defaultStartTime := now.Add(-24 * time.Hour)
		startTime = &defaultStartTime
		endTime = &now
	}

	// 1. 确定需要查询的 option IDs
	optionIDsToQuery := filter.TopicOptionIDs
	// 仅当用户传入 topicId 且没有传入 topicOptionIds 时，我们才执行新的逻辑
	if filter.TopicID > 0 && len(optionIDsToQuery) == 0 {

		// 首先获取话题本身的信息，判断其类型
		topic, err := s.topicRepo.FindByID(ctx, filter.TopicID)
		if err != nil {
			// 如果话题不存在，直接返回空数据，行为保持一致
			if err == gorm.ErrRecordNotFound {
				return make(map[uint64][][]interface{}), nil
			}
			return nil, fmt.Errorf("查找话题失败: %w", err)
		}

		// 判断话题类型
		if topic.Type == entity.TopicTypeMultiple {
			// 如果是 MULTIPLE 类型，获取其所有子话题及其选项
			children, err := s.topicRepo.FindChildrenWithOptionsByPID(ctx, topic.ID)
			if err != nil {
				return nil, fmt.Errorf("查找子话题失败: %w", err)
			}
			// 从子话题中收集所有 option IDs
			for _, child := range children {
				for _, opt := range child.Options {
					optionIDsToQuery = append(optionIDsToQuery, opt.ID)
				}
			}
		} else {
			// 如果是 SINGLE 或 NONE 类型，直接查找其下的选项
			options, err := s.topicOptionRepo.FindAllByTopicID(ctx, filter.TopicID)
			if err != nil {
				return nil, fmt.Errorf("根据TopicID查找选项失败: %w", err)
			}
			for _, opt := range options {
				optionIDsToQuery = append(optionIDsToQuery, opt.ID)
			}
		}
	}

	if len(optionIDsToQuery) == 0 {
		return make(map[uint64][][]interface{}), nil
	}

	cacheKey := s.klineCacheRepo.GenerateCacheKey(optionIDsToQuery, filter.Period, filter.Limit)
	cachedData, err := s.klineCacheRepo.Get(ctx, cacheKey)
	if err == nil && cachedData != nil {
		return cachedData, nil
	}
	if err != nil {
		logger.Warn(ctx, "从 Redis 获取 K线缓存失败", zap.String("key", cacheKey), zap.Error(err))
	}
	logger.Warn(ctx, "K线数据缓存未命中", zap.String("key", cacheKey))

	// 2. 从 InfluxDB 查询稀疏的 K 线数据 (现在总是有时间范围)
	kLines, err := s.klineInfluxRepo.Query(ctx, optionIDsToQuery, filter.Period, filter.StartTime, filter.EndTime, filter.Limit)
	if err != nil {
		return nil, fmt.Errorf("从 InfluxDB 查询K线数据失败: %w", err)
	}

	// 3. 填充 K 线数据中的时间间隙
	filledKLines := s.fillKlineGaps(kLines, optionIDsToQuery, filter.Period, startTime, endTime, filter.TopicID)

	// 4. 将填充后的、连续的 K 线数据格式化为前端需要的格式
	result := make(map[uint64][][]interface{})
	for _, k := range filledKLines {
		klinePoint := []interface{}{
			k.StartTime.Unix(),
			k.Open.String(),
			k.High.String(),
			k.Low.String(),
			k.Close.String(),
			k.Volume.String(),
		}
		result[k.TopicOptionID] = append(result[k.TopicOptionID], klinePoint)
	}

	// 5. 将填充后的结果写入缓存
	if err := s.klineCacheRepo.Set(ctx, cacheKey, result); err != nil {
		logger.Warn(ctx, "写入 K线数据到 Redis 缓存失败", zap.String("key", cacheKey), zap.Error(err))
	}

	return result, nil
}

// fillKlineGaps 的参数列表，接收修正后的 startTime 和 endTime
func (s *topicService) fillKlineGaps(kLines []*entity.TopicOptionKline, optionIDs []uint64, period string, startTime, endTime *time.Time, originalTopicID uint64) []*entity.TopicOptionKline {
	if startTime == nil || endTime == nil {
		return kLines
	}
	seconds, ok := task.SupportedKlinePeriods[period]
	if !ok {
		return kLines // 无效周期，直接返回
	}
	interval := time.Duration(seconds) * time.Second

	groupedKlines := make(map[uint64][]*entity.TopicOptionKline)
	for _, k := range kLines {
		groupedKlines[k.TopicOptionID] = append(groupedKlines[k.TopicOptionID], k)
	}

	var allFilledKlines []*entity.TopicOptionKline
	defaultPrice := decimal.NewFromFloat(0.5) // 默认价格

	// 遍历所有需要查询的 optionIDs
	for _, optionID := range optionIDs {
		group, groupExists := groupedKlines[optionID]
		filledGroup := make([]*entity.TopicOptionKline, 0)
		klineMap := make(map[int64]*entity.TopicOptionKline)
		for _, k := range group {
			klineMap[k.StartTime.Unix()] = k // 使用秒级 Unix 时间戳作为 key
		}

		var lastClosePrice decimal.Decimal
		var topicID uint64 // 需要确定合成K线的 topicID

		if groupExists && len(group) > 0 {
			// 如果存在数据，使用第一根K线的收盘价作为初始价
			// [注意] 需要找到时间最早的那根K线来确定初始价格
			firstKline := group[0]
			for _, k := range group {
				if k.StartTime.Before(firstKline.StartTime) {
					firstKline = k
				}
			}
			lastClosePrice = firstKline.Close
			topicID = firstKline.TopicID // 使用真实数据的 topicID
		} else {
			// 如果完全没有数据，使用默认价格
			lastClosePrice = defaultPrice
			topicID = originalTopicID
		}

		// 统一遍历时间轴，从修正后的 startTime 开始
		for t := startTime.Truncate(interval); !t.After(*endTime); t = t.Add(interval) {
			// 确保比较的是秒级 Unix 时间戳
			if existingKline, found := klineMap[t.Unix()]; found {
				filledGroup = append(filledGroup, existingKline)
				lastClosePrice = existingKline.Close
			} else {
				// 如果 topicID 仍然为 0（例如，原始请求没有 topicID 且没有真实数据），
				// 我们无法填充 topicID，这可能导致后续问题。
				// 在这种情况下，可以跳过填充，或者记录一个警告。
				if topicID == 0 {
					s.logger.Warn("无法确定合成K线的TopicID", zap.Uint64("optionID", optionID), zap.Time("time", t))
					continue // 或者填充一个默认值如 0
				}

				syntheticKline := &entity.TopicOptionKline{
					TopicID:       topicID, // 使用确定的 topicID
					TopicOptionID: optionID,
					Period:        period,
					Open:          lastClosePrice, High: lastClosePrice, Low: lastClosePrice, Close: lastClosePrice,
					Volume: decimal.Zero, Turnover: decimal.Zero, TradeCount: 0,
					Vwap: lastClosePrice, StartTime: t,
				}
				filledGroup = append(filledGroup, syntheticKline)
			}
		}
		allFilledKlines = append(allFilledKlines, filledGroup...)
	}

	return allFilledKlines
}

// PublicOpenOrdersFilter 定义了公开委托列表的筛选条件
type PublicOpenOrdersFilter struct {
	Page      uint64
	PageSize  uint64
	TopicID   uint64
	OptionID  uint64
	OrderType entity.OrderSide
}

// ListPublicOpenOrders 实现了获取公开委托列表的业务逻辑
func (s *topicService) ListPublicOpenOrders(ctx context.Context, filter *PublicOpenOrdersFilter) (*TopicOpenOrdersResp, error) {
	daoFilter := &dao.OpenOrderFilter{
		Page:      filter.Page,
		PageSize:  filter.PageSize,
		TopicID:   filter.TopicID,
		OptionID:  filter.OptionID,
		OrderType: filter.OrderType,
	}

	// 1. 获取分页的订单列表和总数
	list, total, err := s.orderRepo.FindByFilters(ctx, daoFilter)
	if err != nil {
		return nil, err
	}

	// 2. 获取最优买价
	bestBuyPrice, err := s.orderRepo.FindBestPriceByFilters(ctx, daoFilter, entity.OrderSideBuy)
	if err != nil {
		return nil, err
	}

	// 3. 获取最优卖价
	bestSellPrice, err := s.orderRepo.FindBestPriceByFilters(ctx, daoFilter, entity.OrderSideSell)
	if err != nil {
		return nil, err
	}

	// 4. 应用业务规则：如果价格不存在，默认为 0.5
	if filter.OrderType == "BUY" {
		if bestBuyPrice == nil {
			defaultPrice := decimal.NewFromFloat(0.5)
			bestBuyPrice = &defaultPrice
		}
	}

	if filter.OrderType == "SELL" {
		if bestSellPrice == nil {
			defaultPrice := decimal.NewFromFloat(0.5)
			bestSellPrice = &defaultPrice
		}
	}

	// 直接在此处计算总页数
	var totalPages uint64 = 0
	if total > 0 && filter.PageSize > 0 {
		totalPages = uint64(math.Ceil(float64(total) / float64(filter.PageSize)))
	}

	// 获取市面最大交易总股数
	totalQuantity, err := s.orderRepo.SumUnfilledQuantityByFilters(ctx, daoFilter)
	if err != nil {
		s.logger.Error("获取市面最大交易总股数失败", zap.Error(err), zap.Any("filter", daoFilter))
	}

	// 4. 组装本包内定义的响应结构
	resp := &TopicOpenOrdersResp{
		PageResult: response.PageResult{
			List:       list,
			Total:      total,
			Page:       filter.Page,
			PageSize:   filter.PageSize,
			TotalPages: totalPages,
		},
		BestBuyPrice:  bestBuyPrice,
		BestSellPrice: bestSellPrice,
		TotalQuantity: totalQuantity,
	}

	// 获取最新成交价
	// 只有在请求中明确指定 optionId 时，才返回最新的成交价，
	// 这样可以避免在只按 topicId 筛选时返回一个不明确的价格。
	if filter.OptionID > 0 {
		latestTrade, err := s.tradeRepo.GetLatestTradeByOptionID(ctx, filter.OptionID)
		if err != nil {
			// 即便获取最新价失败，也不应该影响整个接口的返回，仅记录日志
			s.logger.Error("获取最新成交价失败", zap.Error(err), zap.Uint64("optionId", filter.OptionID))
		}

		if latestTrade != nil {
			// 如果找到了成交记录，就使用它的价格
			resp.LatestTradePrice = &latestTrade.Price
		} else {
			// 如果没有找到任何成交记录，则设置默认价格 0.5
			defaultPrice := decimal.NewFromFloat(0.5)
			resp.LatestTradePrice = &defaultPrice
		}
	}

	return resp, nil
}
