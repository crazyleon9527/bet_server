package dao

import (
	"context"
	"errors"
	"time"

	"github.com/hashrace/bet-server/internal/model/entity"
	"github.com/hashrace/bet-server/pkg/logger"
	"github.com/shopspring/decimal"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

// TradeFilter 定义了查询成交记录的通用过滤器
type TradeFilter struct {
	TopicID   uint64          `json:"topicId"`
	OptionID  uint64          `json:"optionId"`
	MinAmount decimal.Decimal `json:"minAmount"` // 最小金额筛选

	UserID    uint64     `json:"-"`         // UserID 不从请求body获取，而是从JWT解析后由Handler层注入，防止越权
	StartTime *time.Time `json:"startTime"` // 使用指针类型，允许API调用者不传此参数
	EndTime   *time.Time `json:"endTime"`   // 使用指针类型，允许API调用者不传此参数

	// 用于支持按多个子话题ID查询，由服务层填充
	TopicIDs []uint64 `json:"-"`

	// 分页参数
	Page     uint64 `json:"page"`
	PageSize uint64 `json:"pageSize"`

	// 排序参数
	SortBy string `json:"sortBy"`
}

// TradeRepository 定义了成交记录仓库的接口
type TradeRepository interface {
	IBaseRepository[entity.Trade]

	CreateWithKline(ctx context.Context, trade *entity.Trade) error
	// FindAllByTopicID 分页查询指定话题的所有成交记录
	FindAllByTopicID(ctx context.Context, topicID uint64, page, pageSize uint64) ([]*entity.Trade, int64, error)
	// FindAllByUserID 分页查询指定用户参与的所有交易（无论买方或卖方）
	FindAllByUserID(ctx context.Context, userID uint64, page, pageSize uint64) ([]*entity.Trade, int64, error)
	// CalculateAvgFillPriceForOrder 计算一个订单的加权平均成交价
	CalculateAvgFillPriceForOrder(ctx context.Context, tx *gorm.DB, orderID uint64) (decimal.Decimal, error)
	// FindAllInPeriod 获取时间范围内所有成交记录
	FindAllInPeriod(ctx context.Context, startTime time.Time, endTime time.Time) ([]*entity.Trade, error)
	// FindAllByPartnerIDInPeriod 获取时间范围内指定商户所有成交记录
	FindAllByPartnerIDInPeriod(ctx context.Context, partnerID uint64, startTime time.Time, endTime time.Time) ([]*entity.Trade, error)
	// ListByOptionID 根据期权ID分页查询成交记录
	ListByOptionID(ctx context.Context, optionID uint64, page, pageSize uint64, sortBy string, minAmount decimal.Decimal) ([]*entity.Trade, int64, error)
	// FindByFilter 根据过滤条件查询
	FindByFilter(ctx context.Context, filter *TradeFilter) ([]*entity.Trade, int64, error)
	// GetLatestTradeByOptionID 获取指定选项的最新一笔成交记录
	GetLatestTradeByOptionID(ctx context.Context, optionID uint64) (*entity.Trade, error)
}

// tradeRepository 是 TradeRepository 的实现
type tradeRepository struct {
	*baseRepository[entity.Trade]
	db         *gorm.DB
	influxRepo TradeInfluxRepository
}

// NewTradeRepository 的构造函数
func NewTradeRepository(db *gorm.DB, influxRepo TradeInfluxRepository) TradeRepository {
	return &tradeRepository{
		baseRepository: &baseRepository[entity.Trade]{db: db},
		db:             db,
		influxRepo:     influxRepo,
	}
}

// CreateWithKline 实现了双重写入逻辑
func (r *tradeRepository) CreateWithKline(ctx context.Context, trade *entity.Trade) error {
	// 1. 写入 MySQL (主数据源)
	// 我们直接调用 db.Create，因为它会填充 trade 对象的 ID 和时间戳
	if err := r.db.WithContext(ctx).Create(trade).Error; err != nil {
		return err
	}

	// 2. 写入 InfluxDB (K线数据源)
	// 以 "fire-and-forget" 方式在 goroutine 中执行此操作，
	// 避免 InfluxDB 的延迟或失败影响核心交易流程。
	if r.influxRepo != nil {
		go func() {
			// 创建一个新的后台 context，因为它在原始请求的 context 之外运行
			bgCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			if err := r.influxRepo.WriteTrade(bgCtx, trade); err != nil {
				logger.Error(bgCtx, "写入 InfluxDB [trades] 失败 (非阻塞)",
					zap.Error(err),
					zap.Uint64("trade_id", trade.ID),
					zap.Uint64("option_id", trade.OptionID))
			}
		}()
	}

	return nil
}

// FindAllByTopicID 的具体实现
func (r *tradeRepository) FindAllByTopicID(ctx context.Context, topicID uint64, page, pageSize uint64) ([]*entity.Trade, int64, error) {
	var trades []*entity.Trade
	var total int64

	query := r.db.WithContext(ctx).Model(&entity.Trade{}).Where("topic_id = ?", topicID)

	err := query.Count(&total).Error
	if err != nil {
		return nil, 0, err
	}

	// 交易记录按成交时间倒序排列，最新的在最前面
	err = query.Scopes(Paginate(page, pageSize)).Order("trade_time DESC").Find(&trades).Error
	if err != nil {
		return nil, 0, err
	}
	return trades, total, nil
}

// FindAllByUserID 的具体实现
func (r *tradeRepository) FindAllByUserID(ctx context.Context, userID uint64, page, pageSize uint64) ([]*entity.Trade, int64, error) {
	var trades []*entity.Trade
	var total int64

	// 查询用户作为买方 或 作为卖方的所有交易
	query := r.db.WithContext(ctx).Model(&entity.Trade{}).Where("buyer_id = ? OR seller_id = ?", userID, userID)
	err := query.Count(&total).Error
	if err != nil {
		return nil, 0, err
	}

	err = query.Scopes(Paginate(page, pageSize)).Order("trade_time DESC").Find(&trades).Error
	if err != nil {
		return nil, 0, err
	}
	return trades, total, nil
}

// CalculateAvgFillPriceForOrder 实现了计算逻辑
func (r *tradeRepository) CalculateAvgFillPriceForOrder(ctx context.Context, tx *gorm.DB, orderID uint64) (decimal.Decimal, error) {
	var result struct {
		TotalValue    decimal.Decimal `gorm:"column:total_value"`
		TotalQuantity decimal.Decimal `gorm:"column:total_quantity"`
	}

	err := tx.WithContext(ctx).Model(&entity.Trade{}).
		Select("SUM(price * quantity) as total_value, SUM(quantity) as total_quantity").
		Where("buy_order_id = ? OR sell_order_id = ?", orderID, orderID).
		Scan(&result).Error

	if err != nil {
		return decimal.Zero, err
	}

	// 避免除以零
	if result.TotalQuantity.IsZero() {
		return decimal.Zero, nil
	}

	return result.TotalValue.Div(result.TotalQuantity), nil
}

// FindAllInPeriod 获取时间范围内所有成交记录
func (r *tradeRepository) FindAllInPeriod(ctx context.Context, startTime time.Time, endTime time.Time) ([]*entity.Trade, error) {
	var trades []*entity.Trade
	err := r.db.WithContext(ctx).
		Where("trade_time BETWEEN ? AND ?", startTime, endTime).
		Find(&trades).Error
	return trades, err
}

// FindAllByPartnerIDInPeriod 获取时间范围内指定商户所有成交记录
func (r *tradeRepository) FindAllByPartnerIDInPeriod(ctx context.Context, partnerID uint64, startTime time.Time, endTime time.Time) ([]*entity.Trade, error) {
	var trades []*entity.Trade
	err := r.db.WithContext(ctx).
		Joins("JOIN users ON users.id = trades.seller_id").
		Where("users.partner_id = ? AND trades.trade_time BETWEEN ? AND ?", partnerID, startTime, endTime).
		Find(&trades).Error
	return trades, err
}

// ListByOptionID 根据期权ID分页查询成交记录，并支持动态排序
func (r *tradeRepository) ListByOptionID(ctx context.Context, optionID uint64, page, pageSize uint64, sortBy string, minAmount decimal.Decimal) ([]*entity.Trade, int64, error) {
	var trades []*entity.Trade
	var total int64

	query := r.db.WithContext(ctx).Model(&entity.Trade{}).Where("option_id = ?", optionID)
	if minAmount.IsPositive() {
		query = query.Where("turnover >= ?", minAmount)
	}
	err := query.Count(&total).Error
	if err != nil {
		return nil, 0, err
	}

	// 根据 sortBy 参数构建 order a
	orderClause := "trade_time DESC" // 默认按交易时间倒序
	switch sortBy {
	case "time_asc":

		orderClause = "trade_time ASC"
	case "price_desc":

		orderClause = "price DESC"
	case "price_asc":

		orderClause = "price ASC"
	case "amount_desc":
		// 直接使用已索引的 turnover 字段排序

		orderClause = "turnover DESC"
	case "amount_asc":
		orderClause = "turnover ASC"
	}

	err = query.
		Scopes(Paginate(page, pageSize)).
		Order(orderClause). // 应用动态排序
		Find(&trades).Error
	if err != nil {
		return nil, 0, err
	}
	return trades, total, nil
}

// FindByFilter 根据一个灵活的过滤器来查询成交记录
func (r *tradeRepository) FindByFilter(ctx context.Context, filter *TradeFilter) ([]*entity.Trade, int64, error) {
	var trades []*entity.Trade
	var total int64

	// 动态构建查询
	query := r.db.WithContext(ctx).Model(&entity.Trade{})

	// 优先使用 TopicIDs 列表进行 'IN' 查询
	if len(filter.TopicIDs) > 0 {
		query = query.Where("topic_id IN (?)", filter.TopicIDs)
	} else if filter.TopicID > 0 {
		query = query.Where("topic_id = ?", filter.TopicID)
	}

	if filter.OptionID > 0 {
		query = query.Where("option_id = ?", filter.OptionID)
	}
	if filter.MinAmount.IsPositive() {
		query = query.Where("turnover >= ?", filter.MinAmount)
	}

	if filter.UserID > 0 {
		query = query.Where("buyer_id = ? OR seller_id = ?", filter.UserID, filter.UserID)
	}
	if filter.StartTime != nil {
		query = query.Where("trade_time >= ?", *filter.StartTime)
	}
	if filter.EndTime != nil {
		query = query.Where("trade_time <= ?", *filter.EndTime)
	}

	// 首先计算总数
	err := query.Count(&total).Error
	if err != nil {
		return nil, 0, err
	}

	// 构建排序子句
	orderClause := "trade_time DESC" // 默认按交易时间倒序
	switch filter.SortBy {
	case "time_asc":
		orderClause = "trade_time ASC"
	case "price_desc":
		orderClause = "price DESC"
	case "price_asc":
		orderClause = "price ASC"
	case "amount_desc":
		// 直接使用已索引的 turnover 字段排序
		orderClause = "turnover DESC"
	case "amount_asc":
		// 直接使用已索引的 turnover 字段排序
		orderClause = "turnover ASC"
	}

	// 应用分页和排序
	err = query.
		Scopes(Paginate(filter.Page, filter.PageSize)).
		Order(orderClause).
		Find(&trades).Error
	if err != nil {
		return nil, 0, err
	}
	return trades, total, nil
}

// GetLatestTradeByOptionID 实现了获取最新成交记录的逻辑
func (r *tradeRepository) GetLatestTradeByOptionID(ctx context.Context, optionID uint64) (*entity.Trade, error) {
	var trade entity.Trade
	err := r.db.WithContext(ctx).
		Model(&entity.Trade{}).
		Where("option_id = ?", optionID).
		Order("trade_time DESC"). // 按成交时间倒序
		First(&trade).Error

	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			// 如果没有找到任何成交记录，这不是一个程序错误，返回 nil, nil
			return nil, nil
		}
		// 对于其他数据库错误，则向上层返回
		return nil, err
	}

	return &trade, nil
}
