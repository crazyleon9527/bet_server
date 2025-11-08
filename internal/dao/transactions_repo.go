package dao

import (
	"context"
	"github.com/hashrace/bet-server/internal/model/entity"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	"time"
)

// TransactionRepository 定义了交易流水仓库的接口
type TransactionRepository interface {
	IBaseRepository[entity.Transaction]

	// FindAllByUserID 分页查询指定用户的所有交易流水
	FindAllByUserID(ctx context.Context, userID uint64, page, pageSize uint64) ([]*entity.Transaction, int64, error)
	// FindByRef 根据关联的外部记录查找唯一的交易流水
	FindByRef(ctx context.Context, refID uint64, refType entity.TransactionRefType) (*entity.Transaction, error)
	// FindByFilters 根据复杂的筛选条件分页查询
	FindByFilters(ctx context.Context, filter *TransactionFilter) ([]*entity.Transaction, int64, error)
	// GetTotalAmountByTypeInPeriod 根据指定的类型和时间范围获取总金额
	GetTotalAmountByTypeInPeriod(ctx context.Context, typeCode entity.TransactionTypeCode, startTime time.Time, endTime time.Time) (decimal.Decimal, error)
	// GetTotalAmountByTypeAndPartnerInPeriod 根据指定的类型,接入商和时间范围获取总金额
	GetTotalAmountByTypeAndPartnerInPeriod(ctx context.Context, typeCode entity.TransactionTypeCode, partnerID uint64, startTime time.Time, endTime time.Time) (decimal.Decimal, error)
}

// transactionRepository 是 TransactionRepository 的实现
type transactionRepository struct {
	*baseRepository[entity.Transaction]
	db *gorm.DB
}

// TransactionFilter 定义了查询的筛选条件
type TransactionFilter struct {
	Page          uint64
	PageSize      uint64
	TriggerUserID uint64
	TypeIDs       []uint64   // 多选的类型ID
	StartTime     *time.Time // 使用指针以支持可选参数
	EndTime       *time.Time
}

// NewTransactionRepository 的构造函数
func NewTransactionRepository(db *gorm.DB) TransactionRepository {
	return &transactionRepository{
		baseRepository: &baseRepository[entity.Transaction]{db: db},
		db:             db,
	}
}

// FindAllByUserID 的具体实现
func (r *transactionRepository) FindAllByUserID(ctx context.Context, userID uint64, page, pageSize uint64) ([]*entity.Transaction, int64, error) {
	var transactions []*entity.Transaction
	var total int64

	query := r.db.WithContext(ctx).Model(&entity.Transaction{}).Where("user_id = ?", userID)
	err := query.Count(&total).Error
	if err != nil {
		return nil, 0, err
	}

	// 交易流水按ID倒序排列，最新的记录在最前面
	err = query.Scopes(Paginate(page, pageSize)).Order("id DESC").Find(&transactions).Error
	if err != nil {
		return nil, 0, err
	}
	return transactions, total, nil
}

// FindByRef 的具体实现
func (r *transactionRepository) FindByRef(ctx context.Context, refID uint64, refType entity.TransactionRefType) (*entity.Transaction, error) {
	var transaction entity.Transaction
	err := r.db.WithContext(ctx).Where("ref_id = ? AND ref_type = ?", refID, refType).First(&transaction).Error
	if err != nil {
		return nil, err
	}
	return &transaction, nil
}

// FindByFilters 实现了复杂的筛选查询
func (r *transactionRepository) FindByFilters(ctx context.Context, filter *TransactionFilter) ([]*entity.Transaction, int64, error) {
	var transactions []*entity.Transaction
	var total int64

	query := r.db.WithContext(ctx).Model(&entity.Transaction{})

	// 1. 核心筛选条件：用户ID
	query = query.Where("trigger_user_id = ?", filter.TriggerUserID)

	// 2. 动态添加筛选条件
	if len(filter.TypeIDs) > 0 {
		query = query.Where("type_id IN (?)", filter.TypeIDs)
	}
	if filter.StartTime != nil {
		query = query.Where("created_at >= ?", *filter.StartTime)
	}
	if filter.EndTime != nil {
		query = query.Where("created_at <= ?", *filter.EndTime)
	}

	// 3. 先计算总数
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	// 4. 再执行分页和排序查询
	err := query.Scopes(Paginate(filter.Page, filter.PageSize)).
		Preload("TransactionType"). // 预加载关联的类型信息
		Order("id DESC").
		Find(&transactions).Error

	return transactions, total, err
}

// GetTotalAmountByTypeInPeriod 根据指定的类型和时间范围获取总金额
func (r *transactionRepository) GetTotalAmountByTypeInPeriod(ctx context.Context, typeCode entity.TransactionTypeCode, startTime time.Time, endTime time.Time) (decimal.Decimal, error) {
	var totalAmount decimal.Decimal

	// 我们需要先从 transaction_types 表找到 TRADE_FEE 对应的 id
	var txType entity.TransactionType
	if err := r.db.WithContext(ctx).Where("code = ?", typeCode).First(&txType).Error; err != nil {
		return decimal.Zero, err
	}

	err := r.db.WithContext(ctx).
		Model(&entity.Transaction{}).
		Select("COALESCE(SUM(amount), 0)").
		Where("type_id = ? AND created_at BETWEEN ? AND ?", txType.ID, startTime, endTime).
		Row().Scan(&totalAmount)

	return totalAmount, err
}

// GetTotalAmountByTypeAndPartnerInPeriod 根据指定的类型和时间范围获取总金额
func (r *transactionRepository) GetTotalAmountByTypeAndPartnerInPeriod(ctx context.Context, typeCode entity.TransactionTypeCode, partnerID uint64, startTime time.Time, endTime time.Time) (decimal.Decimal, error) {
	var totalAmount decimal.Decimal

	// 我们需要先从 transaction_types 表找到 TRADE_FEE 对应的 id
	var txType entity.TransactionType
	if err := r.db.WithContext(ctx).Where("code = ?", typeCode).First(&txType).Error; err != nil {
		return decimal.Zero, err
	}

	err := r.db.WithContext(ctx).
		Model(&entity.Transaction{}).
		Select("COALESCE(SUM(amount), 0)").
		Where("type_id = ? AND partner_id = ? AND created_at BETWEEN ? AND ?", txType.ID, partnerID, startTime, endTime).
		Row().Scan(&totalAmount)

	return totalAmount, err
}
