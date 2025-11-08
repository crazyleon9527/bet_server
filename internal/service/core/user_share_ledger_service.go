package core

import (
	"context"
	"github.com/hashrace/bet-server/internal/dao"
	"github.com/hashrace/bet-server/internal/model/entity"
	"gorm.io/gorm"
)

// AddLedgerRequest 定义了创建一条持仓流水的标准参数
type AddLedgerRequest struct {
	PartnerID      uint64
	UID            uint64
	Username       string
	UserID         uint64
	TopicID        uint64
	OptionID       uint64
	ChangeType     entity.UserShareLedgerChangeType
	ChangeAmount   int64
	QuantityBefore uint64
	QuantityAfter  uint64
	FrozenBefore   uint64
	FrozenAfter    uint64
	RefID          uint64
	RefType        string
	Notes          string
}

// UserShareLedgerService 定义了持仓流水服务的接口
type UserShareLedgerService interface {
	// CreateLedgerInTx 在一个外部事务中创建一条持仓流水
	CreateLedgerInTx(ctx context.Context, tx *gorm.DB, req *AddLedgerRequest) error
}

type userShareLedgerService struct {
	repo dao.UserShareLedgerRepository
}

// NewUserShareLedgerService 的构造函数
func NewUserShareLedgerService(repo dao.UserShareLedgerRepository) UserShareLedgerService {
	return &userShareLedgerService{
		repo: repo,
	}
}

// CreateLedgerInTx 实现了创建流水的逻辑
func (s *userShareLedgerService) CreateLedgerInTx(ctx context.Context, tx *gorm.DB, req *AddLedgerRequest) error {
	ledger := &entity.UserShareLedger{
		PartnerID:      req.PartnerID,
		UID:            req.UID,
		Username:       req.Username,
		UserID:         req.UserID,
		TopicID:        req.TopicID,
		OptionID:       req.OptionID,
		ChangeType:     req.ChangeType,
		ChangeAmount:   req.ChangeAmount,
		QuantityBefore: req.QuantityBefore,
		QuantityAfter:  req.QuantityAfter,
		FrozenBefore:   req.FrozenBefore,
		FrozenAfter:    req.FrozenAfter,
		RefID:          req.RefID,
		RefType:        req.RefType,
		Notes:          req.Notes,
	}
	_, err := s.repo.CreateInTransaction(ctx, tx, ledger)
	return err
}
