package dao

import (
	"context"
	"errors"
	"github.com/hashrace/bet-server/internal/model/entity"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// PartnerAccountRepository 定义了接入商账户仓库的接口
type PartnerAccountRepository interface {
	IBaseRepository[entity.PartnerAccount]
	// FindByPartnerIDAndCurrency 在事务中锁定并获取账户
	FindByPartnerIDAndCurrency(ctx context.Context, tx *gorm.DB, partnerID uint64, currency string) (*entity.PartnerAccount, error)
	// FindAccount 在事务中锁定并获取账户
	FindAccount(ctx context.Context, partnerID uint64, currency string) (*entity.PartnerAccount, error)
}

type partnerAccountRepository struct {
	*baseRepository[entity.PartnerAccount]
	db *gorm.DB
}

// NewPartnerAccountRepository 的构造函数
func NewPartnerAccountRepository(db *gorm.DB) PartnerAccountRepository {
	return &partnerAccountRepository{
		baseRepository: &baseRepository[entity.PartnerAccount]{db: db},
		db:             db,
	}
}

// FindByPartnerIDAndCurrency 实现了在事务中通过悲观锁获取账户的方法
// 它接收一个 tx *gorm.DB 参数，确保操作在同一个事务中
func (r *partnerAccountRepository) FindByPartnerIDAndCurrency(ctx context.Context, tx *gorm.DB, partnerID uint64, currency string) (*entity.PartnerAccount, error) {
	var account entity.PartnerAccount

	// 使用 gorm.io/gorm/clause.Locking 实现 SELECT ... FOR UPDATE
	// 这会锁定查询到的行，直到当前事务提交或回滚
	// 这是防止并发下资金污染的关键
	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).WithContext(ctx).
		Where("partner_id = ? AND currency = ?", partnerID, currency).
		First(&account).Error

	if err != nil {
		// 如果记录不存在，也返回错误，由Service层决定是否要创建新账户
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, gorm.ErrRecordNotFound
		}
		return nil, err
	}
	return &account, nil
}

// FindAccount 获取接入商账户
func (r *partnerAccountRepository) FindAccount(ctx context.Context, partnerID uint64, currency string) (*entity.PartnerAccount, error) {
	var account entity.PartnerAccount
	err := r.db.Model(&entity.PartnerAccount{}).WithContext(ctx).
		Where("partner_id = ? AND currency = ?", partnerID, currency).
		First(&account).Error

	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, gorm.ErrRecordNotFound
		}
		return nil, err
	}
	return &account, nil
}
