package core

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/hashrace/bet-server/internal/app/constant"
	"github.com/hashrace/bet-server/internal/cache"
	"github.com/hashrace/bet-server/internal/dao"
	"github.com/hashrace/bet-server/internal/model/entity"
	"github.com/hashrace/bet-server/pkg/tx"
	"github.com/shopspring/decimal"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

var (
	ErrInsufficientBalance     = errors.New("insufficient balance")
	ErrInvalidAmount           = errors.New("transaction amount must be positive")
	ErrTransactionTypeNotFound = errors.New("transaction type not found")
)

// TransactionService 定义了账变服务的接口
type TransactionService interface {
	// AddTransaction 是一个万能的账变方法
	AddTransaction(ctx context.Context, req *AddTransactionRequest) (*entity.Transaction, error)
	// AddTransactionInTx 用于在已有事务中执行
	AddTransactionInTx(ctx context.Context, tx *gorm.DB, req *AddTransactionRequest) (*entity.Transaction, error)
	// LoadTransactionTypes 加载并缓存所有账变类型规则
	LoadTransactionTypes(ctx context.Context) error
	// List 获取用户账变列表
	List(ctx context.Context, filter *TransactionListFilter) ([]*entity.Transaction, int64, error)
	// UpdateRefIDInTx 在事务中回填账变记录的 RefID
	UpdateRefIDInTx(ctx context.Context, tx *gorm.DB, transactionID uint64, refID uint64) error
	// GetPartnerBalance 实现了 Cache-Aside 读策略
	GetPartnerBalance(ctx context.Context, partnerID uint64) (decimal.Decimal, error)
	// FreezePartnerCacheAccount 冻结缓存中的账户
	FreezePartnerCacheAccount(ctx context.Context, partnerID uint64, amount decimal.Decimal) error
	// UnfreezePartnerCacheAccount 在接口中定义 Unfreeze
	UnfreezePartnerCacheAccount(ctx context.Context, partnerID uint64, amount decimal.Decimal) error
	// SetPartnerCacheAccount  在接口中定义 Set (用于缓存回写)
	SetPartnerCacheAccount(ctx context.Context, partnerID uint64, balance, frozen decimal.Decimal) error
}

// AddTransactionRequest 定义了调用账变方法的标准参数
type AddTransactionRequest struct {
	PartnerID           uint64
	TriggerUserID       uint64
	TriggerUserUID      *uint64
	TriggerUserUsername *string
	TypeCode            entity.TransactionTypeCode
	Amount              decimal.Decimal // 金额必须为正数，增加或减少由账变类型决定
	Currency            string
	RefID               uint64
	RefType             entity.TransactionRefType
	Notes               *string
}

type transactionService struct {
	db                  *gorm.DB
	logger              *zap.Logger
	partnerAccountRepo  dao.PartnerAccountRepository
	transactionRepo     dao.TransactionRepository
	transactionTypeRepo dao.TransactionTypeRepository
	txTypeCache         sync.Map                   // 使用map缓存账变类型，避免每次都查询数据库，提高效率
	accountCache        *cache.PartnerAccountCache // 添加缓存依赖
}

// NewTransactionService 的构造函数
func NewTransactionService(
	db *gorm.DB,
	logger *zap.Logger,
	p dao.PartnerAccountRepository,
	t dao.TransactionRepository,
	tt dao.TransactionTypeRepository,
	ac *cache.PartnerAccountCache,
) TransactionService {
	return &transactionService{
		db:                  db,
		logger:              logger,
		partnerAccountRepo:  p,
		transactionRepo:     t,
		transactionTypeRepo: tt,
		accountCache:        ac,
	}
}

// LoadTransactionTypes 加载所有账变类型到缓存中
func (s *transactionService) LoadTransactionTypes(ctx context.Context) error {
	types, err := s.transactionTypeRepo.FindAll(ctx)
	if err != nil {
		return err
	}
	for _, t := range types {
		typ := t
		s.txTypeCache.Store(typ.Code, typ)
	}
	s.logger.Info("Transaction types loaded into cache", zap.Int("count", len(types)))
	return nil
}

// addTransactionLogic 是真正执行账变的核心逻辑，它不关心事务的开启和提交。
func (s *transactionService) addTransactionLogic(ctx context.Context, db *gorm.DB, req *AddTransactionRequest) (*entity.Transaction, *entity.PartnerAccount, error) {
	// 1. 输入校验
	if req.Amount.IsNegative() || req.Amount.IsZero() {
		return nil, nil, ErrInvalidAmount
	}

	// 2. 获取账变类型指令
	txType, txTypeErr := s.transactionTypeRepo.FindByCode(ctx, req.TypeCode)
	if txTypeErr != nil {
		return nil, nil, fmt.Errorf("%w: %s->%v", ErrTransactionTypeNotFound, req.TypeCode, txTypeErr)
	}

	// 3. 锁定并获取账户信息
	account, err := s.partnerAccountRepo.FindByPartnerIDAndCurrency(ctx, db, req.PartnerID, req.Currency)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil, fmt.Errorf("account not found for partner %d with currency %s", req.PartnerID, req.Currency)
		}
		return nil, nil, err
	}

	// 记录变动前余额
	balanceBefore := account.Balance
	newBalance := account.Balance
	newFrozen := account.Frozen

	// 4. 根据账变类型指令，计算新的余额
	// 可用余额操作
	switch txType.BalanceChangeType {
	case entity.ChangeTypeIncrease:
		newBalance = newBalance.Add(req.Amount)
	case entity.ChangeTypeDecrease:
		newBalance = newBalance.Sub(req.Amount)
	}

	// 冻结余额操作
	switch txType.FrozenChangeType {
	case entity.ChangeTypeIncrease:
		newFrozen = newFrozen.Add(req.Amount)
	case entity.ChangeTypeDecrease:
		newFrozen = newFrozen.Sub(req.Amount)
	}

	// 5. 安全检查：确保余额不会为负
	if newBalance.IsNegative() || newFrozen.IsNegative() {
		return nil, nil, ErrInsufficientBalance // 返回余额不足错误
	}

	// 6. 更新账户余额
	account.Balance = newBalance
	account.Frozen = newFrozen
	if err = s.partnerAccountRepo.UpdateInTransaction(ctx, db, account); err != nil {
		return nil, nil, err
	}

	// 7. 创建并插入交易流水
	transactionRecord := &entity.Transaction{
		PartnerID:           req.PartnerID,
		AccountID:           account.ID,
		TriggerUserID:       req.TriggerUserID,
		TriggerUserUID:      req.TriggerUserUID,
		TriggerUserUsername: req.TriggerUserUsername,
		TypeID:              txType.ID,
		Currency:            req.Currency,
		Amount:              req.Amount,
		BalanceBefore:       balanceBefore,
		BalanceAfter:        newBalance,
		RefID:               req.RefID,
		RefType:             req.RefType,
		Notes:               req.Notes,
	}

	if _, err := s.transactionRepo.CreateInTransaction(ctx, db, transactionRecord); err != nil {
		return nil, nil, err
	}
	return transactionRecord, account, nil
}

// AddTransaction 实现了万能、安全的账变方法
func (s *transactionService) AddTransaction(ctx context.Context, req *AddTransactionRequest) (*entity.Transaction, error) {
	var finalTransaction *entity.Transaction
	var updatedAccount *entity.PartnerAccount // 用于缓存回写
	err := s.db.Transaction(func(tx *gorm.DB) error {
		transaction, account, txErr := s.addTransactionLogic(ctx, tx, req)
		if txErr != nil {
			return txErr
		}
		finalTransaction = transaction
		updatedAccount = account // 保存更新后的账户
		return nil
	})

	if err != nil {
		s.logger.Error("AddTransaction failed", zap.Error(err), zap.Any("request", req))
		return nil, err
	}

	// 事务成功提交后，执行缓存回写
	if updatedAccount != nil {
		err = s.SetPartnerCacheAccount(ctx, updatedAccount.PartnerID, updatedAccount.Balance, updatedAccount.Frozen)
		if err != nil {
			s.logger.Warn("Failed to write-back cache after AddTransaction",
				zap.Error(err),
				zap.Uint64("partnerID", updatedAccount.PartnerID),
			)
		}
	}

	return finalTransaction, nil
}

// AddTransactionInTx 允许在外部事务中执行账变逻辑
func (s *transactionService) AddTransactionInTx(ctx context.Context, txDB *gorm.DB, req *AddTransactionRequest) (*entity.Transaction, error) {
	transaction, account, err := s.addTransactionLogic(ctx, txDB, req)

	// 这个回调函数是一个闭包，它捕获了 'account' 变量
	tx.RegisterPostCommitCallback(txDB, func() {
		// 这段代码只会在事务 *成功提交后* 被 tx.Manager 执行
		bgCtx := context.Background()
		log := s.logger.With(zap.Uint64("partnerID", account.PartnerID))

		log.Info("Executing post-commit cache update...")
		err := s.SetPartnerCacheAccount(bgCtx, account.PartnerID, account.Balance, account.Frozen)
		if err != nil {
			log.Error("Post-commit cache update failed", zap.Error(err))
		} else {
			log.Info("Post-commit cache update successful")
		}
	})
	return transaction, err
}

// TransactionListFilter 结构体，用于在各层之间传递复杂的查询条件
type TransactionListFilter struct {
	Page          uint64
	PageSize      uint64
	TriggerUserID uint64
	TypeIDs       []uint64
	StartTime     *time.Time
	EndTime       *time.Time
}

// List 实现了获取账变列表的业务逻辑
func (s *transactionService) List(ctx context.Context, filter *TransactionListFilter) ([]*entity.Transaction, int64, error) {
	daoFilter := &dao.TransactionFilter{
		Page:          filter.Page,
		PageSize:      filter.PageSize,
		TriggerUserID: filter.TriggerUserID,
		TypeIDs:       filter.TypeIDs,
		StartTime:     filter.StartTime,
		EndTime:       filter.EndTime,
	}
	return s.transactionRepo.FindByFilters(ctx, daoFilter)
}

// UpdateRefIDInTx 在事务中回填账变记录的 RefID
func (s *transactionService) UpdateRefIDInTx(ctx context.Context, tx *gorm.DB, transactionID uint64, refID uint64) error {
	result := tx.WithContext(ctx).
		Model(&entity.Transaction{}).
		Where("id = ?", transactionID).
		Update("ref_id", refID)

	if result.Error != nil {
		s.logger.Error("UpdateRefIDInTx failed", zap.Error(result.Error), zap.Uint64("txID", transactionID))
		return result.Error
	}

	if result.RowsAffected == 0 {
		s.logger.Warn("UpdateRefIDInTx: no rows affected", zap.Uint64("txID", transactionID), zap.Uint64("refID", refID))
	}
	return nil
}

// GetPartnerBalance 实现了 Cache-Aside 读策略
func (s *transactionService) GetPartnerBalance(ctx context.Context, partnerID uint64) (decimal.Decimal, error) {

	// 1. 尝试从缓存获取
	cachedBalance, _, err := s.accountCache.GetAccount(ctx, partnerID)
	if err == nil {
		// 缓存命中
		return cachedBalance, nil
	}

	// 2. 缓存未命中，从数据库获取
	dbAccount, err := s.partnerAccountRepo.FindAccount(ctx, partnerID, constant.CURRENCY)
	if err != nil {
		return decimal.Zero, err
	}

	// 3. 将从数据库读到的数据回写到缓存
	err = s.SetPartnerCacheAccount(ctx, partnerID, dbAccount.Balance, dbAccount.Frozen)
	if err != nil {
		// 记录日志，但不阻断返回
		s.logger.Warn("Failed to write-back cache after GetPartnerBalance",
			zap.Error(err),
			zap.Uint64("partnerID", partnerID),
		)
	}

	return dbAccount.Balance, nil
}

// getPartnerCacheKey 生成 Redis 键
func (s *transactionService) getPartnerCacheKey(partnerID uint64) string {
	return fmt.Sprintf("partner:cache:%d", partnerID)
}

// === 缓存原子操作 ===

// FreezePartnerCacheAccount 冻结缓存
func (s *transactionService) FreezePartnerCacheAccount(ctx context.Context, partnerID uint64, amount decimal.Decimal) error {
	return s.accountCache.Freeze(ctx, partnerID, amount)
}

// UnfreezePartnerCacheAccount 解冻缓存
func (s *transactionService) UnfreezePartnerCacheAccount(ctx context.Context, partnerID uint64, amount decimal.Decimal) error {
	return s.accountCache.Unfreeze(ctx, partnerID, amount)
}

// SetPartnerCacheAccount 设置缓存
func (s *transactionService) SetPartnerCacheAccount(ctx context.Context, partnerID uint64, balance, frozen decimal.Decimal) error {
	return s.accountCache.SetBalanceAndFrozen(ctx, partnerID, balance, frozen)
}
