package dao

import (
	"context"
	"github.com/hashrace/bet-server/internal/model/entity"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

// UserShareLedgerRepository 定义了用户持仓流水仓库的接口
type UserShareLedgerRepository interface {
	// IBaseRepository 继承了基础的 CRUD 方法，保持项目代码风格一致
	IBaseRepository[entity.UserShareLedger]

	// CreateInTransaction 在一个给定的数据库事务中创建一条新的持仓流水记录
	CreateInTransaction(ctx context.Context, tx *gorm.DB, ledger *entity.UserShareLedger) (*entity.UserShareLedger, error)
	// GetTotalShareChangeByOptionID 获取指定选项的持仓流水的总变化
	GetTotalShareChangeByOptionID(ctx context.Context, optionID uint64) (decimal.Decimal, error)
}

// userShareLedgerRepository 是 UserShareLedgerRepository 的具体实现
type userShareLedgerRepository struct {
	*baseRepository[entity.UserShareLedger]
	db *gorm.DB
}

// NewUserShareLedgerRepository 是 userShareLedgerRepository 的构造函数
func NewUserShareLedgerRepository(db *gorm.DB) UserShareLedgerRepository {
	return &userShareLedgerRepository{
		baseRepository: &baseRepository[entity.UserShareLedger]{db: db},
		db:             db,
	}
}

// CreateInTransaction 实现了在事务中创建流水记录的逻辑
// 这是确保所有操作原子性的关键一环
func (r *userShareLedgerRepository) CreateInTransaction(ctx context.Context, tx *gorm.DB, ledger *entity.UserShareLedger) (*entity.UserShareLedger, error) {
	// 使用传入的事务句柄 `tx` 来执行 Create 操作
	if err := tx.WithContext(ctx).Create(ledger).Error; err != nil {
		return nil, err
	}

	// 创建成功后，GORM 会将数据库生成的 ID 等默认值回填到 ledger 结构体中
	return ledger, nil
}

// GetTotalShareChangeByOptionID 获取指定选项的持仓流水的总变化
func (r *userShareLedgerRepository) GetTotalShareChangeByOptionID(ctx context.Context, optionID uint64) (decimal.Decimal, error) {
	var totalChange decimal.Decimal
	err := r.db.WithContext(ctx).
		Model(&entity.UserShareLedger{}).
		Select("COALESCE(SUM(change_amount), 0)").
		Where("option_id = ?", optionID).
		Row().Scan(&totalChange)
	return totalChange, err
}
