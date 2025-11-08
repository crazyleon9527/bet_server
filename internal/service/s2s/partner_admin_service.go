package s2s

import (
	"context"
	"fmt"
	"github.com/hashrace/bet-server/internal/app/constant"
	"github.com/hashrace/bet-server/internal/model/entity"
	"github.com/hashrace/bet-server/internal/service/core"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

// PartnerBalanceRequest 定义了服务层接收的参数结构
type PartnerBalanceRequest struct {
	PartnerID uint64
	Amount    decimal.Decimal
	RequestID string // 用于幂等性控制，关联到 ref_id
	Notes     string
}

// PartnerAdminService 定义了后台管理服务的接口
type PartnerAdminService interface {
	Credit(ctx context.Context, req *PartnerBalanceRequest) (*entity.Transaction, error)
	Debit(ctx context.Context, req *PartnerBalanceRequest) (*entity.Transaction, error)
}

// partnerAdminService 结构体
type partnerAdminService struct {
	db                 *gorm.DB
	transactionService core.TransactionService
}

// NewPartnerAdminService 的构造函数
func NewPartnerAdminService(db *gorm.DB, transactionService core.TransactionService) PartnerAdminService {
	return &partnerAdminService{
		db:                 db,
		transactionService: transactionService,
	}
}

// Credit 实现了上分逻辑
func (s *partnerAdminService) Credit(ctx context.Context, req *PartnerBalanceRequest) (*entity.Transaction, error) {
	var createdTx *entity.Transaction
	err := s.db.Transaction(func(tx *gorm.DB) error {
		// 模拟一个系统管理员用户ID，或者从 context 中获取真实的操作员ID
		const adminUserID uint64 = 0
		notes := fmt.Sprintf("后台上分: %s", req.Notes)

		addTxReq := &core.AddTransactionRequest{
			PartnerID:     req.PartnerID,
			TriggerUserID: adminUserID,    // 由系统或管理员触发
			TypeCode:      "ADMIN_CREDIT", // 使用我们新定义的类型
			Amount:        req.Amount,
			Currency:      constant.CURRENCY, // 假设默认货币为TWD
			RefID:         0,                 // 后台操作不关联具体业务，或可存 requestId
			RefType:       "admin_op_credit",
			Notes:         &notes,
		}

		var txErr error
		createdTx, txErr = s.transactionService.AddTransactionInTx(ctx, tx, addTxReq)
		return txErr
	})

	return createdTx, err
}

// Debit 实现了下分逻辑
func (s *partnerAdminService) Debit(ctx context.Context, req *PartnerBalanceRequest) (*entity.Transaction, error) {
	var createdTx *entity.Transaction
	err := s.db.Transaction(func(tx *gorm.DB) error {
		const adminUserID uint64 = 0
		notes := fmt.Sprintf("后台下分: %s", req.Notes)

		addTxReq := &core.AddTransactionRequest{
			PartnerID:     req.PartnerID,
			TriggerUserID: adminUserID,
			TypeCode:      "ADMIN_DEBIT", // 使用我们新定义的类型
			Amount:        req.Amount,
			Currency:      constant.CURRENCY,
			RefID:         0,
			RefType:       "admin_op_debit",
			Notes:         &notes,
		}

		var txErr error
		createdTx, txErr = s.transactionService.AddTransactionInTx(ctx, tx, addTxReq)
		return txErr
	})

	return createdTx, err
}
