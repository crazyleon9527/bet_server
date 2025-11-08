package dao

import (
	"context"
	"github.com/hashrace/bet-server/internal/model/entity"
	"gorm.io/gorm"
	"time"
)

// OrderHistoryRepository 定义了历史订单仓库的接口
type OrderHistoryRepository interface {
	IBaseRepository[entity.OrderHistory]

	// FindByOriginalOrderID 根据原始订单ID查找唯一的历史记录
	FindByOriginalOrderID(ctx context.Context, originalOrderID uint64) (*entity.OrderHistory, error)
	// FindByOriginalOrderIDInTx 根据原始订单ID查找唯一的历史记录
	FindByOriginalOrderIDInTx(ctx context.Context, tx *gorm.DB, originalOrderID uint64) (*entity.OrderHistory, error)
	// FindAllByUserID 分页查询某用户的所有历史订单
	FindAllByUserID(ctx context.Context, userID uint64, page, pageSize uint64) ([]*entity.OrderHistory, int64, error)
	// FindByFilters 根据复杂的筛选条件分页查询 (新方法)
	FindByFilters(ctx context.Context, filter *OrderHistoryFilter) ([]*entity.OrderHistory, int64, error)
}

// orderHistoryRepository 是 OrderHistoryRepository 的实现
type orderHistoryRepository struct {
	*baseRepository[entity.OrderHistory]
	db *gorm.DB
}

// NewOrderHistoryRepository 的构造函数
func NewOrderHistoryRepository(db *gorm.DB) OrderHistoryRepository {
	return &orderHistoryRepository{
		baseRepository: &baseRepository[entity.OrderHistory]{db: db},
		db:             db,
	}
}

// OrderHistoryFilter 定义了历史订单的查询筛选条件
type OrderHistoryFilter struct {
	Page      uint64
	PageSize  uint64
	UserID    uint64
	OrderType entity.OrderSide
	StartTime *time.Time
	EndTime   *time.Time
}

// FindByOriginalOrderID 的具体实现
func (r *orderHistoryRepository) FindByOriginalOrderID(ctx context.Context, originalOrderID uint64) (*entity.OrderHistory, error) {
	var history entity.OrderHistory
	err := r.db.Where("original_order_id = ?", originalOrderID).WithContext(ctx).First(&history).Error
	if err != nil {
		return nil, err
	}
	return &history, nil
}

// FindByOriginalOrderIDInTx 根据原始订单ID查找唯一的历史订单记录
func (r *orderHistoryRepository) FindByOriginalOrderIDInTx(ctx context.Context, tx *gorm.DB, originalOrderID uint64) (*entity.OrderHistory, error) {
	var historyOrder entity.OrderHistory
	err := tx.WithContext(ctx).Where("original_order_id = ?", originalOrderID).First(&historyOrder).Error
	return &historyOrder, err
}

// FindAllByUserID 的具体实现
func (r *orderHistoryRepository) FindAllByUserID(ctx context.Context, userID uint64, page, pageSize uint64) ([]*entity.OrderHistory, int64, error) {
	var histories []*entity.OrderHistory
	var total int64

	query := r.db.Model(&entity.OrderHistory{}).WithContext(ctx).Where("user_id = ?", userID)

	err := query.Count(&total).Error
	if err != nil {
		return nil, 0, err
	}

	// 历史订单通常按完成时间倒序排列，最新的在最前面
	err = query.Scopes(Paginate(page, pageSize)).Order("completed_at DESC").Find(&histories).Error
	if err != nil {
		return nil, 0, err
	}
	return histories, total, nil
}

// FindByFilters 的具体实现
func (r *orderHistoryRepository) FindByFilters(ctx context.Context, filter *OrderHistoryFilter) ([]*entity.OrderHistory, int64, error) {
	var histories []*entity.OrderHistory
	var total int64

	// 1. 基础查询，针对用户ID
	query := r.db.Model(&entity.OrderHistory{}).WithContext(ctx).Where("user_id = ?", filter.UserID)

	// 2. 根据过滤器的值，动态构建查询条件
	if filter.OrderType != "" {
		query = query.Where("order_type = ?", filter.OrderType)
	}
	if filter.StartTime != nil {
		query = query.Where("completed_at >= ?", *filter.StartTime)
	}
	if filter.EndTime != nil {
		query = query.Where("completed_at <= ?", *filter.EndTime)
	}

	// 3. 先计算总数 (在应用分页和排序之前)
	err := query.Count(&total).Error
	if err != nil {
		return nil, 0, err
	}

	// 4. 应用排序逻辑
	// 默认按完成时间倒序
	orderSort := "completed_at DESC"
	if filter.OrderType != "" {
		// 如果指定了订单类型，则实现“出价最优”排序
		// 买单：价格越高越优
		// 卖单：价格越低越优
		// 相同价格的，仍然按时间倒序
		if filter.OrderType == entity.OrderSideBuy {
			orderSort = "price DESC, completed_at DESC"
		} else if filter.OrderType == entity.OrderSideSell {
			orderSort = "price ASC, completed_at DESC"
		}
	}

	// 5. 应用分页和最终查询
	err = query.Scopes(Paginate(filter.Page, filter.PageSize)).Order(orderSort).Find(&histories).Error
	if err != nil {
		return nil, 0, err
	}
	return histories, total, nil
}
