package query

import (
	"context"
	"github.com/hashrace/bet-server/internal/dao"
	"github.com/hashrace/bet-server/internal/model/entity"
)

// TransactionTypeService 定义了账变类型服务的接口
type TransactionTypeService interface {
	List(ctx context.Context) ([]*entity.TransactionType, error)
}

type transactionTypeService struct {
	repo dao.TransactionTypeRepository
}

// NewTransactionTypeService 的构造函数
func NewTransactionTypeService(repo dao.TransactionTypeRepository) TransactionTypeService {
	return &transactionTypeService{repo: repo}
}

// List 实现了获取账变类型列表的业务逻辑
func (s *transactionTypeService) List(ctx context.Context) ([]*entity.TransactionType, error) {
	// 未来可在此处加入缓存逻辑
	return s.repo.FindAll(ctx)
}
