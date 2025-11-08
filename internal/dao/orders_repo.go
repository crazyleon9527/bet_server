package dao

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/hashrace/bet-server/internal/model/entity"
	"github.com/hashrace/bet-server/pkg/logger"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// OrderRepository 定义了订单仓库的接口，包含了对 `orders` 和 `order_history` 表的所有操作
type OrderRepository interface {
	//IBaseRepository 继承了基础的 CRUD 方法
	IBaseRepository[entity.Order]

	// FindOrderByIDForUpdate 在事务中通过悲观锁锁定并获取一个订单
	FindOrderByIDForUpdate(ctx context.Context, tx *gorm.DB, orderID uint64) (*entity.Order, error)

	// FindOpenOrderByIDForUpdate 在事务中通过悲观锁锁定并获取一个未完成的订单
	FindOpenOrderByIDForUpdate(ctx context.Context, tx *gorm.DB, orderID uint64) (*entity.Order, error)

	// FindOpenOrdersByUserID 分页查询某用户所有未完成的订单
	FindOpenOrdersByUserID(ctx context.Context, userID uint64, page, pageSize uint64) ([]*entity.Order, int64, error)

	// FindOpenOrdersByOptionID 分页查询某个交易选项的挂单列表
	FindOpenOrdersByOptionID(ctx context.Context, optionID uint64, orderType entity.OrderSide, page, pageSize uint64) ([]*entity.Order, int64, error)

	// MoveToHistory 将一个订单从 `orders` 表移动到 `order_history` 表
	MoveToHistory(ctx context.Context, tx *gorm.DB, order entity.Order, finalStatus entity.OrderHistoryStatus, avgFillPrice decimal.Decimal) (*entity.OrderHistory, error)

	// FindAllUnfinished 查找所有服务器中未完成的订单，用于服务重启后恢复内存撮合引擎
	FindAllUnfinished(ctx context.Context) ([]*entity.Order, error)

	// FindByFilters 根据复杂的筛选条件分页查询
	FindByFilters(ctx context.Context, filter *OpenOrderFilter) ([]*entity.Order, int64, error)

	// FindAllOpenOrdersByTopicID 查找所有未完成的订单，用于系统结算时撤单
	FindAllOpenOrdersByTopicID(ctx context.Context, tx *gorm.DB, topicID uint64) ([]*entity.Order, error)

	// FindAllOpenOrdersInBatch 批量查询所有未完成的订单
	FindAllOpenOrdersInBatch(ctx context.Context, page, pageSize uint64) ([]*entity.Order, error)

	// FindAllOpenLimitOrdersInBatch 批量查询所有未完成的限价单
	FindAllOpenLimitOrdersInBatch(ctx context.Context, page, pageSize uint64) ([]*entity.Order, error)

	// FindBestPriceByFilters 根据筛选条件查找最优价格
	FindBestPriceByFilters(ctx context.Context, filter *OpenOrderFilter, orderType entity.OrderSide) (*decimal.Decimal, error)

	// SumUnfilledQuantityByFilters 根据筛选条件计算未完成订单的总股数
	SumUnfilledQuantityByFilters(ctx context.Context, filter *OpenOrderFilter) (uint, error)
}

type orderRepository struct {
	*baseRepository[entity.Order]
	db *gorm.DB
}

// NewOrderRepository 的构造函数
func NewOrderRepository(db *gorm.DB) OrderRepository {
	return &orderRepository{
		baseRepository: &baseRepository[entity.Order]{db: db},
		db:             db,
	}
}

// OpenOrderFilter 定义了当前委托的查询筛选条件
type OpenOrderFilter struct {
	Page      uint64
	PageSize  uint64
	UserID    uint64           // 指定用户
	TopicID   uint64           // 按话题ID筛选
	OptionID  uint64           // 按选项ID筛选
	OrderType entity.OrderSide // 可选项：筛选买单或卖单
	StartTime *time.Time       // 可选项：筛选时间范围的开始 (按创建时间)
	EndTime   *time.Time       // 可选项：筛选时间范围的结束 (按创建时间)
}

// FindOrderByIDForUpdate 使用悲观锁来安全地获取订单，防止并发修改
func (r *orderRepository) FindOrderByIDForUpdate(ctx context.Context, tx *gorm.DB, orderID uint64) (*entity.Order, error) {
	var order entity.Order
	err := tx.WithContext(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("id = ?", orderID).
		First(&order).Error
	return &order, err
}

// FindOpenOrderByIDForUpdate 使用悲观锁安全地获取开放状态订单（状态只需为Open）
func (r *orderRepository) FindOpenOrderByIDForUpdate(ctx context.Context, tx *gorm.DB, orderID uint64) (*entity.Order, error) {
	var order entity.Order
	err := tx.WithContext(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("id = ? AND status = ?", orderID, entity.OrderStatusOpen).
		First(&order).Error
	return &order, err
}

// FindOpenOrdersByUserID 的具体实现
func (r *orderRepository) FindOpenOrdersByUserID(ctx context.Context, userID uint64, page, pageSize uint64) ([]*entity.Order, int64, error) {
	var orders []*entity.Order
	var total int64
	query := r.db.Model(&entity.Order{}).WithContext(ctx).Where("user_id = ? AND status = ?", userID, entity.OrderStatusOpen)

	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	if err := query.Scopes(Paginate(page, pageSize)).Order("id DESC").Find(&orders).Error; err != nil {
		return nil, 0, err
	}
	return orders, total, nil
}

// FindOpenOrdersByOptionID 的具体实现
func (r *orderRepository) FindOpenOrdersByOptionID(ctx context.Context, optionID uint64, orderType entity.OrderSide, page, pageSize uint64) ([]*entity.Order, int64, error) {
	var orders []*entity.Order
	var total int64
	query := r.db.Model(&entity.Order{}).WithContext(ctx).Where("option_id = ? AND order_type = ? AND status = ?", optionID, orderType, entity.OrderStatusOpen)

	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	orderSort := "price DESC, id ASC" // 价格优先，同价先来的优先
	if orderType == entity.OrderSideSell {
		orderSort = "price ASC, id ASC"
	}

	if err := query.Scopes(Paginate(page, pageSize)).Order(orderSort).Find(&orders).Error; err != nil {
		return nil, 0, err
	}
	return orders, total, nil
}

// MoveToHistory 将订单归档至历史表
func (r *orderRepository) MoveToHistory(ctx context.Context, tx *gorm.DB, order entity.Order, finalStatus entity.OrderHistoryStatus, avgFillPrice decimal.Decimal) (*entity.OrderHistory, error) {
	now := time.Now()
	historyOrder := entity.OrderHistory{
		OriginalOrderID:     order.ID,
		PartnerID:           order.PartnerID,
		UID:                 order.UID,
		Username:            order.Username,
		UserID:              order.UserID,
		TopicID:             order.TopicID,
		OptionID:            order.OptionID,
		OrderType:           order.OrderSide,
		Price:               order.Price,
		TotalQuantity:       order.TotalQuantity,
		FinalFilledQuantity: order.FilledQuantity,
		AvgFillPrice:        avgFillPrice,
		FinalStatus:         finalStatus,
		CompletedAt:         &now,
	}

	if err := tx.WithContext(ctx).Create(&historyOrder).Error; err != nil {
		return nil, err
	}
	if err := tx.WithContext(ctx).Delete(&entity.Order{}, order.ID).Error; err != nil {
		return nil, err
	}

	return &historyOrder, nil
}

// FindAllUnfinished 查找所有未完成的订单，用于服务重启恢复
func (r *orderRepository) FindAllUnfinished(ctx context.Context) ([]*entity.Order, error) {
	var orders []*entity.Order
	err := r.db.WithContext(ctx).Where("status = ?", entity.OrderStatusOpen).Find(&orders).Error
	return orders, err
}

// FindByFilters 实现了当前委托的复杂筛选查询
func (r *orderRepository) FindByFilters(ctx context.Context, filter *OpenOrderFilter) ([]*entity.Order, int64, error) {
	var orders []*entity.Order
	var total int64
	// 1. 基础查询
	query := r.db.Model(&entity.Order{}).WithContext(ctx).
		Where("status = ?", entity.OrderStatusOpen)

	// 2. 动态构建查询条件
	if filter.TopicID > 0 {
		// 检查传入的 topicID 的类型
		var topic entity.Topic
		if err := r.db.First(&topic, filter.TopicID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				// 话题不存在，直接返回空
				return nil, 0, nil
			}
			return nil, 0, err // 其他数据库错误
		}

		var targetTopicIDs []uint64
		if topic.Type == entity.TopicTypeMultiple {
			if err := r.db.Model(&entity.Topic{}).
				Where("pid = ?", topic.ID).
				Pluck("id", &targetTopicIDs).Error; err != nil {
				return nil, 0, err
			}
		} else {
			// 这是一个可交易的独立话题 (NONE)
			targetTopicIDs = []uint64{topic.ID}
		}

		if len(targetTopicIDs) == 0 {
			// 如果父话题下没有子话题，返回空
			return nil, 0, nil
		}

		// 使用 IN 查询替换 = 查询
		query = query.Where("topic_id IN (?)", targetTopicIDs)

	}

	if filter.TopicID > 0 {
		query = query.Where("topic_id = ?", filter.TopicID)
	}
	if filter.OptionID > 0 {
		query = query.Where("option_id = ?", filter.OptionID)
	}

	if filter.UserID > 0 {
		query = query.Where("user_id = ?", filter.UserID)
	}

	// 2. 动态构建查询条件
	if filter.OrderType != "" {
		query = query.Where("order_type = ?", filter.OrderType)
	}
	if filter.StartTime != nil {
		query = query.Where("created_at >= ?", *filter.StartTime)
	}
	if filter.EndTime != nil {
		query = query.Where("created_at <= ?", *filter.EndTime)
	}

	// 3. 计算总数
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	// 4. 应用排序逻辑
	// 默认按创建时间倒序（最新挂的单在最前）
	orderSort := "id DESC"
	if filter.OrderType != "" {
		// 价格优先，时间优先（通过ID升序实现）
		if filter.OrderType == entity.OrderSideBuy {
			orderSort = "price DESC, id ASC" // 买单：价格高的优先
		} else if filter.OrderType == entity.OrderSideSell {
			orderSort = "price ASC, id ASC" // 卖单：价格低的优先
		}
	}

	// 5. 应用分页和最终查询
	if err := query.Scopes(Paginate(filter.Page, filter.PageSize)).Order(orderSort).Find(&orders).Error; err != nil {
		return nil, 0, err
	}
	return orders, total, nil
}

// FindAllOpenOrdersByTopicID 查找系统中所有未完成订单，用于系统撤单
func (r *orderRepository) FindAllOpenOrdersByTopicID(ctx context.Context, tx *gorm.DB, topicID uint64) ([]*entity.Order, error) {
	var orders []*entity.Order
	openStatuses := []entity.OrderStatus{entity.OrderStatusOpen, entity.OrderStatusPartiallyFilled}

	err := tx.WithContext(ctx).
		Where("topic_id = ? AND status IN (?)", topicID, openStatuses).
		Find(&orders).Error

	return orders, err
}

// FindAllOpenOrdersInBatch 批量查询系统中所有未完成订单
func (r *orderRepository) FindAllOpenOrdersInBatch(ctx context.Context, page, pageSize uint64) ([]*entity.Order, error) {
	var orders []*entity.Order
	err := r.db.WithContext(ctx).
		Where("status = ? ", entity.OrderStatusOpen).
		Scopes(Paginate(page, pageSize)).
		Order("id ASC"). // 按ID升序处理，保证顺序
		Find(&orders).Error
	return orders, err
}

// FindAllOpenLimitOrdersInBatch 批量查询系统中所有未完成限价单
func (r *orderRepository) FindAllOpenLimitOrdersInBatch(ctx context.Context, page, pageSize uint64) ([]*entity.Order, error) {
	var orders []*entity.Order
	err := r.db.WithContext(ctx).
		Where("status = ? ", entity.OrderStatusOpen).
		Where("order_type = ? ", entity.OrderTypeLimit).
		Scopes(Paginate(page, pageSize)).
		Order("id ASC").
		Find(&orders).Error
	return orders, err
}

func (r *orderRepository) FindBestPriceByFilters(ctx context.Context, filter *OpenOrderFilter, orderType entity.OrderSide) (*decimal.Decimal, error) {
	// 使用标准库的 sql.NullString 作为中间人来接收结果
	var nullablePrice sql.NullString

	query := r.db.WithContext(ctx).Model(&entity.Order{})

	if filter.TopicID > 0 {
		query = query.Where("topic_id = ?", filter.TopicID)
	}
	if filter.OptionID > 0 {
		query = query.Where("option_id = ?", filter.OptionID)
	}

	var selectExpr string
	if orderType == entity.OrderSideBuy {
		query = query.Where("order_type = ?", entity.OrderSideBuy)
		selectExpr = "MAX(price)"
	} else {
		query = query.Where("order_type = ?", entity.OrderSideSell)
		selectExpr = "MIN(price)"
	}

	// 这一步 Scan 现在总是安全的，即便是 NULL 值
	err := query.Select(selectExpr).Scan(&nullablePrice).Error
	if err != nil {
		return nil, err
	}

	// 检查中间变量是否有效
	if !nullablePrice.Valid {
		// 如果无效，说明数据库返回的是 NULL，我们返回 nil
		return nil, nil
	}

	// 如果有效，说明有价格，我们将 string 转换为 decimal.Decimal
	bestPrice, err := decimal.NewFromString(nullablePrice.String)
	if err != nil {
		// 如果字符串转换失败（理论上不应发生），记录错误并返回
		logger.Error(ctx, "Failed to parse price from string:"+err.Error())
		return nil, err
	}

	return &bestPrice, nil
}

// SumUnfilledQuantityByFilters 的具体实现
func (r *orderRepository) SumUnfilledQuantityByFilters(ctx context.Context, filter *OpenOrderFilter) (uint, error) {
	var totalQuantity uint

	query := r.db.WithContext(ctx).Model(&entity.Order{})

	// 只计算状态为 OPEN 的订单
	query = query.Where("status = ?", entity.OrderStatusOpen)

	if filter.TopicID > 0 {
		query = query.Where("topic_id = ?", filter.TopicID)
	}
	if filter.OptionID > 0 {
		query = query.Where("option_id = ?", filter.OptionID)
	}
	if filter.OrderType != "" {
		query = query.Where("order_type = ?", filter.OrderType)
	}

	// 使用 COALESCE 确保在没有匹配行时返回 0 而不是 NULL
	err := query.Select("COALESCE(SUM(unfilled_quantity), 0)").Scan(&totalQuantity).Error
	if err != nil {
		return 0, err
	}

	return totalQuantity, nil
}
