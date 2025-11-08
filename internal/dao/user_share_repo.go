package dao

import (
	"context"
	"errors"
	"fmt"

	"github.com/hashrace/bet-server/internal/model/entity"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ErrOptimisticLock 表示因版本冲突导致的乐观锁更新失败
var ErrOptimisticLock = errors.New("optimistic lock version conflict")

// UserShareRepository 定义了用户持仓仓库的接口
type UserShareRepository interface {
	IBaseRepository[entity.UserShare]

	// FindByFilter 根据复杂的筛选条件分页查询
	FindByFilter(ctx context.Context, filter *UserShareFilter) ([]*entity.UserShare, int64, error)
	// FindByUserAndOption 根据用户ID和选项ID查找唯一的持仓记录
	FindByUserAndOption(ctx context.Context, userID, optionID uint64) (*entity.UserShare, error)
	// FindAllByUserID 查找指定用户的所有持仓记录
	FindAllByUserID(ctx context.Context, userID uint64) ([]*entity.UserShare, error)
	// UpdateQuantityWithOptimisticLock 使用乐观锁更新持仓数量和版本号
	UpdateQuantityWithOptimisticLock(ctx context.Context, share *entity.UserShare) error
	// FindOrCreateForUpdate 在事务中查找用户的持仓记录，如果不存在则创建一条新的，并使用悲观锁锁定该行
	FindOrCreateForUpdate(ctx context.Context, tx *gorm.DB, shareToFindOrCreate *entity.UserShare) (*entity.UserShare, error)
	// Freeze 冻结指定数量的持仓（用于下卖单）
	Freeze(ctx context.Context, tx *gorm.DB, share *entity.UserShare, amount uint64) error
	// Unfreeze 解冻指定数量的持仓（用于取消卖单）
	Unfreeze(ctx context.Context, tx *gorm.DB, share *entity.UserShare, amount uint64) error
	// DebitShares 从冻结的持仓中扣除指定数量（用于卖单成交）
	DebitShares(ctx context.Context, tx *gorm.DB, share *entity.UserShare, amount uint64) error
	// CreditShares 增加用户的可用持仓（用于买单成交），并更新平均成本
	CreditShares(ctx context.Context, tx *gorm.DB, share *entity.UserShare, amount uint64, price decimal.Decimal) error
	// AddAndFreeze 冻结指定数量的持仓
	AddAndFreeze(ctx context.Context, tx *gorm.DB, share *entity.UserShare, addQuantity uint64, freezeQuantity uint64) error
	// MergeShares 原子化地从两个持仓记录中减去合并的数量
	MergeShares(ctx context.Context, tx *gorm.DB, shareA *entity.UserShare, shareB *entity.UserShare, mergeQuantity uint64) error
	// FindAllUnsettledByOptionID 查找选项未结算持有者的持仓记录
	FindAllUnsettledByOptionID(ctx context.Context, optionID uint64) ([]*entity.UserShare, error)
	// UpdateSettlementResultInTx 更新持仓计算
	UpdateSettlementResultInTx(ctx context.Context, tx *gorm.DB, shareID uint64, status entity.SettlementShareStatus, profit decimal.Decimal) error
	// GetTotalSharesByOptionIDs 根据一组 Option ID 批量获取各自的总股数
	GetTotalSharesByOptionIDs(ctx context.Context, optionIDs []uint64) (map[uint64]uint64, error)
	// FindAllActiveByUserID 获取用户所有有效持仓 (可用或冻结 > 0)
	FindAllActiveByUserID(ctx context.Context, userID uint64) ([]*entity.UserShare, error)
	// FindHoldersByOptionID 分页查询期权的持有者列表，按持仓量降序排列
	FindHoldersByOptionID(ctx context.Context, optionID uint64, page, pageSize uint64) ([]*HolderInfoDTO, int64, error)
	// GetTotalSharesByUserAndOption 获取玩家某个选项的总持股数 (可用)
	GetSharesByUserAndOption(ctx context.Context, userID, optionID uint64) (*entity.UserShare, error)
}

// HolderInfoDTO 用于封装持有者及其持仓数量
type HolderInfoDTO struct {
	UserID       uint64 `json:"userId"`
	Username     string `json:"username"`
	Nickname     string `json:"nickname"`
	Avatar       string `json:"avatar"`
	TotalHolding uint64 `json:"totalHolding"` // 总持有量 (可用 + 冻结)
}

// userShareRepository 是 UserShareRepository 的实现
type userShareRepository struct {
	*baseRepository[entity.UserShare]
	db *gorm.DB
}

// NewUserShareRepository 的构造函数
func NewUserShareRepository(db *gorm.DB) UserShareRepository {
	return &userShareRepository{
		baseRepository: &baseRepository[entity.UserShare]{db: db},
		db:             db,
	}
}

// UserShareFilter 定义了用户持仓的查询筛选条件
type UserShareFilter struct {
	UserID   uint64
	OptionID *uint64
	Page     uint64
	PageSize uint64
}

// FindByFilter 实现了根据条件动态查询的逻辑
func (r *userShareRepository) FindByFilter(ctx context.Context, filter *UserShareFilter) ([]*entity.UserShare, int64, error) {
	var shares []*entity.UserShare
	var total int64

	// 基础查询：查询指定用户且有意义的持仓记录
	query := r.db.WithContext(ctx).Model(&entity.UserShare{}).
		Where("user_id = ? AND (quantity > 0 OR frozen_quantity > 0)", filter.UserID)

	// 动态添加筛选条件
	if filter.OptionID != nil {
		query = query.Where("option_id = ?", *filter.OptionID)
	}

	// 先计算总数
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	// 再执行分页查询
	err := query.
		Scopes(Paginate(filter.Page, filter.PageSize)).
		Order("updated_at DESC").
		Find(&shares).Error

	if err != nil {
		return nil, 0, err
	}
	return shares, total, nil
}

// FindByUserAndOption 的具体实现
func (r *userShareRepository) FindByUserAndOption(ctx context.Context, userID, optionID uint64) (*entity.UserShare, error) {
	var share entity.UserShare
	err := r.db.WithContext(ctx).Where("user_id = ? AND option_id = ?", userID, optionID).First(&share).Error
	if err != nil {
		return nil, err // 如果是 gorm.ErrRecordNotFound，业务层可以判断为首次购买
	}
	return &share, nil
}

// FindAllByUserID 的具体实现
func (r *userShareRepository) FindAllByUserID(ctx context.Context, userID uint64) ([]*entity.UserShare, error) {
	var shares []*entity.UserShare
	err := r.db.WithContext(ctx).Where("user_id = ?", userID).Find(&shares).Error
	if err != nil {
		return nil, err
	}
	return shares, nil
}

// UpdateQuantityWithOptimisticLock 的具体实现
func (r *userShareRepository) UpdateQuantityWithOptimisticLock(ctx context.Context, share *entity.UserShare) error {
	result := r.db.Model(share).WithContext(ctx).
		Where("version = ?", share.Version).
		Updates(map[string]interface{}{
			"quantity":        share.Quantity,
			"frozen_quantity": share.FrozenQuantity,
			"avg_buy_price":   share.AvgBuyPrice,
			"version":         gorm.Expr("version + 1"),
		})

	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return ErrOptimisticLock
	}
	return nil
}

// FindOrCreateForUpdate 在事务中查找用户的持仓记录，如果不存在则使用传入的完整信息创建，并锁定该行
func (r *userShareRepository) FindOrCreateForUpdate(ctx context.Context, tx *gorm.DB, shareToFindOrCreate *entity.UserShare) (*entity.UserShare, error) {
	var existingShare entity.UserShare

	// 1. 尝试使用悲观锁查找已存在的记录
	err := tx.WithContext(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("user_id = ? AND option_id = ?", shareToFindOrCreate.UserID, shareToFindOrCreate.OptionID).
		First(&existingShare).Error

	// 2. 如果记录已找到，直接返回
	if err == nil {
		return &existingShare, nil
	}

	// 3. 如果遇到的错误不是 "记录未找到"，则是一个意外的数据库错误，直接返回
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, fmt.Errorf("查找持仓记录时发生意外错误: %w", err)
	}

	// 4. 记录未找到，使用调用方传入的、包含所有必要信息的 shareToFindOrCreate 对象来创建新记录
	// 此时 shareToFindOrCreate 必须包含 PartnerID, UID, Username, UserID, TopicID, OptionID
	err = tx.WithContext(ctx).Create(shareToFindOrCreate).Error
	if err != nil {
		return nil, fmt.Errorf("创建新的持仓记录失败: %w", err)
	}

	// 5. 创建成功后，必须重新查询一次以获取数据库生成的默认值 (如ID, created_at) 并确保返回的记录是被锁定的
	// 直接返回 shareToFindOrCreate 是不安全的，因为它不是从数据库中读出的最新状态
	var newlyCreatedShare entity.UserShare
	err = tx.WithContext(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).
		First(&newlyCreatedShare, shareToFindOrCreate.ID).Error // 用主键ID查询
	if err != nil {
		return nil, fmt.Errorf("创建后重新锁定持仓记录失败: %w", err)
	}

	return &newlyCreatedShare, nil
}

// Freeze 使用数据库原子操作来冻结持仓
func (r *userShareRepository) Freeze(ctx context.Context, tx *gorm.DB, share *entity.UserShare, amount uint64) error {
	if share.Quantity < amount {
		return errors.New("可用持仓不足")
	}
	result := tx.WithContext(ctx).Model(share).Updates(map[string]interface{}{
		"quantity":        gorm.Expr("quantity - ?", amount),
		"frozen_quantity": gorm.Expr("frozen_quantity + ?", amount),
		"version":         gorm.Expr("version + 1"),
	})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return ErrOptimisticLock
	}
	return nil
}

// Unfreeze 使用数据库原子操作来解冻持仓
func (r *userShareRepository) Unfreeze(ctx context.Context, tx *gorm.DB, share *entity.UserShare, amount uint64) error {
	if share.FrozenQuantity < amount {
		return errors.New("冻结持仓不足")
	}
	result := tx.WithContext(ctx).Model(share).Updates(map[string]interface{}{
		"quantity":        gorm.Expr("quantity + ?", amount),
		"frozen_quantity": gorm.Expr("frozen_quantity - ?", amount),
		"version":         gorm.Expr("version + 1"),
	})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return ErrOptimisticLock
	}
	return nil
}

// DebitShares 从冻结仓位中扣除股份
func (r *userShareRepository) DebitShares(ctx context.Context, tx *gorm.DB, share *entity.UserShare, amount uint64) error {
	if share.FrozenQuantity < amount {
		return errors.New("冻结持仓不足")
	}
	result := tx.WithContext(ctx).Model(share).Updates(map[string]interface{}{
		"frozen_quantity": gorm.Expr("frozen_quantity - ?", amount),
		"version":         gorm.Expr("version + 1"),
	})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return ErrOptimisticLock
	}
	return nil
}

// CreditShares 增加可用持仓并重新计算平均成本
// CreditShares 增加可用持仓并重新计算平均成本
func (r *userShareRepository) CreditShares(ctx context.Context, tx *gorm.DB, share *entity.UserShare, amount uint64, price decimal.Decimal) error {
	oldQuantity := decimal.NewFromInt(int64(share.Quantity))
	oldValue := oldQuantity.Mul(share.AvgBuyPrice)
	newQuantity := decimal.NewFromInt(int64(amount))
	newValue := newQuantity.Mul(price)
	totalQuantity := oldQuantity.Add(newQuantity)
	totalValue := oldValue.Add(newValue)

	var newAvgPrice decimal.Decimal
	if totalQuantity.IsZero() {
		newAvgPrice = decimal.Zero
	} else {
		newAvgPrice = totalValue.Div(totalQuantity)
	}

	result := tx.WithContext(ctx).Model(share).Updates(map[string]interface{}{
		"quantity":      gorm.Expr("quantity + ?", amount),
		"avg_buy_price": newAvgPrice,
		"version":       gorm.Expr("version + 1"),
	})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return ErrOptimisticLock
	}
	return nil
}

// AddAndFreeze 原子化地增加可用股数并冻结指定数量的股数
func (r *userShareRepository) AddAndFreeze(ctx context.Context, tx *gorm.DB, share *entity.UserShare, addQuantity uint64, freezeQuantity uint64) error {
	result := tx.WithContext(ctx).Model(share).
		Where("quantity + ? >= ?", addQuantity, freezeQuantity).
		Updates(map[string]interface{}{
			"quantity":        gorm.Expr("quantity + ? - ?", addQuantity, freezeQuantity),
			"frozen_quantity": gorm.Expr("frozen_quantity + ?", freezeQuantity),
			"version":         gorm.Expr("version + 1"),
		})

	if result.Error != nil {
		return fmt.Errorf("增加并冻结持仓失败: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		return errors.New("增加并冻结失败，可用持仓不足")
	}
	return nil
}

// MergeShares 原子化地从两个持仓记录中减去合并的数量
func (r *userShareRepository) MergeShares(ctx context.Context, tx *gorm.DB, shareA *entity.UserShare, shareB *entity.UserShare, mergeQuantity uint64) error {
	if mergeQuantity == 0 {
		return nil
	}

	resultA := tx.WithContext(ctx).Model(shareA).
		Where("quantity >= ?", mergeQuantity).
		Updates(map[string]interface{}{
			"quantity": gorm.Expr("quantity - ?", mergeQuantity),
			"version":  gorm.Expr("version + 1"),
		})

	if resultA.Error != nil {
		return fmt.Errorf("合并时扣减持仓A失败: %w", resultA.Error)
	}
	if resultA.RowsAffected == 0 {
		return errors.New("合并失败，可用持仓A不足")
	}

	resultB := tx.WithContext(ctx).Model(shareB).
		Where("quantity >= ?", mergeQuantity).
		Updates(map[string]interface{}{
			"quantity": gorm.Expr("quantity - ?", mergeQuantity),
			"version":  gorm.Expr("version + 1"),
		})
	if resultB.Error != nil {
		return fmt.Errorf("合并时扣减持仓B失败: %w", resultB.Error)
	}
	if resultB.RowsAffected == 0 {
		return errors.New("合并失败，可用持仓B不足")
	}

	return nil
}

// FindAllUnsettledByOptionID 查找用户查找未结算且有持仓的记录
func (r *userShareRepository) FindAllUnsettledByOptionID(ctx context.Context, optionID uint64) ([]*entity.UserShare, error) {
	var shares []*entity.UserShare
	err := r.db.WithContext(ctx).
		Where("option_id = ? AND settlement_status = 'UNSETTLED' AND (quantity > 0 OR frozen_quantity > 0)", optionID).
		Find(&shares).Error
	return shares, err
}

// UpdateSettlementResultInTx 更新持仓结算记录
func (r *userShareRepository) UpdateSettlementResultInTx(ctx context.Context, tx *gorm.DB, shareID uint64, status entity.SettlementShareStatus, profit decimal.Decimal) error {
	updates := map[string]interface{}{
		"settlement_status": status,
		"profit":            profit,
		"version":           gorm.Expr("version + 1"),
	}
	result := tx.WithContext(ctx).Model(&entity.UserShare{}).Where("id = ?", shareID).Updates(updates)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return errors.New("更新用户持仓结算状态失败，记录未找到或无变化")
	}
	return nil
}

// GetTotalSharesByOptionIDs 批量获取多个选项的总持仓（可用+冻结）
func (r *userShareRepository) GetTotalSharesByOptionIDs(ctx context.Context, optionIDs []uint64) (map[uint64]uint64, error) {
	if len(optionIDs) == 0 {
		return make(map[uint64]uint64), nil
	}

	// 定义一个临时的结果结构体来接收查询结果
	type Result struct {
		OptionID    uint64 `gorm:"column:option_id"`
		TotalShares uint64 `gorm:"column:total_shares"`
	}

	var results []Result
	// 使用 GROUP BY 和 SUM 来高效计算总数
	err := r.db.WithContext(ctx).
		Model(&entity.UserShare{}).
		Select("option_id, SUM(quantity + frozen_quantity) as total_shares").
		Where("option_id IN ?", optionIDs).
		Group("option_id").
		Find(&results).Error

	if err != nil {
		return nil, err
	}

	// 将查询结果转换为 map[optionID]totalShares 的格式，方便业务层使用
	totalSharesMap := make(map[uint64]uint64, len(results))
	for _, res := range results {
		totalSharesMap[res.OptionID] = res.TotalShares
	}

	return totalSharesMap, nil
}

// FindAllActiveByUserID 获取用户所有有效（即数量>0）的持仓记录
func (r *userShareRepository) FindAllActiveByUserID(ctx context.Context, userID uint64) ([]*entity.UserShare, error) {
	var shares []*entity.UserShare
	err := r.db.WithContext(ctx).
		Where("user_id = ? AND (quantity > 0 OR frozen_quantity > 0)", userID).
		Find(&shares).Error
	if err != nil {
		return nil, err
	}
	return shares, nil
}

// FindHoldersByOptionID 的具体实现
func (r *userShareRepository) FindHoldersByOptionID(ctx context.Context, optionID uint64, page, pageSize uint64) ([]*HolderInfoDTO, int64, error) {
	var results []*HolderInfoDTO
	var total int64

	// 基础查询，只查询有持仓的用户
	query := r.db.WithContext(ctx).
		Model(&entity.UserShare{}).
		Where("option_id = ? AND (quantity + frozen_quantity) > 0", optionID)

	// 先计算总的持有者数量
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	// 执行分页和连接查询
	err := query.
		Select(`
			user_shares.user_id,
			users.username,
			users.nickname,
			users.avatar,
			(user_shares.quantity + user_shares.frozen_quantity) as total_holding
		`).
		Joins("LEFT JOIN users ON users.id = user_shares.user_id").
		Scopes(Paginate(page, pageSize)).
		Order("total_holding DESC").
		Scan(&results).Error

	if err != nil {
		return nil, 0, err
	}
	return results, total, nil
}

// GetSharesByUserAndOption 获取玩家某个选项的总持股数 (可用)
func (r *userShareRepository) GetSharesByUserAndOption(ctx context.Context, userID, optionID uint64) (*entity.UserShare, error) {
	var share entity.UserShare
	err := r.db.WithContext(ctx).
		Where("user_id = ? AND option_id = ?", userID, optionID).
		First(&share).Error

	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			// 没找到持仓记录，持股数为 0
			return nil, nil
		}
		// 其他数据库错误
		return nil, err
	}

	return &share, nil
}
