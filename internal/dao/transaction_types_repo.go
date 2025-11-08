package dao

import (
	"context"
	"github.com/hashrace/bet-server/internal/model/entity"
	"gorm.io/gorm"
)

// TransactionTypeRepository 定义了账变类型仓库的接口
type TransactionTypeRepository interface {
	// FindAll 获取所有账变类型定义
	FindAll(ctx context.Context) ([]*entity.TransactionType, error)
	// FindByCode 根据程序代码查找唯一的类型定义
	FindByCode(ctx context.Context, code entity.TransactionTypeCode) (*entity.TransactionType, error)
}

// transactionTypeRepository 是 TransactionTypeRepository 的实现
type transactionTypeRepository struct {
	db *gorm.DB
}

// NewTransactionTypeRepository 的构造函数
func NewTransactionTypeRepository(db *gorm.DB) TransactionTypeRepository {
	return &transactionTypeRepository{db: db}
}

// FindAll 的具体实现
func (r *transactionTypeRepository) FindAll(ctx context.Context) ([]*entity.TransactionType, error) {
	var types []*entity.TransactionType
	err := r.db.WithContext(ctx).Find(&types).Error
	if err != nil {
		return nil, err
	}
	return types, nil
}

// FindByCode 的具体实现
func (r *transactionTypeRepository) FindByCode(ctx context.Context, code entity.TransactionTypeCode) (*entity.TransactionType, error) {
	var txType entity.TransactionType
	err := r.db.WithContext(ctx).Where("code = ?", code).First(&txType).Error
	if err != nil {
		return nil, err
	}
	return &txType, nil
}
