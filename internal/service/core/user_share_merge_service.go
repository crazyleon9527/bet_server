package core

import (
	"context"
	"errors"
	"fmt"
	"github.com/hashrace/bet-server/internal/app/constant"
	"github.com/hashrace/bet-server/internal/dao"
	"github.com/hashrace/bet-server/internal/model/entity"
	"github.com/hashrace/bet-server/pkg/tx"
	"github.com/shopspring/decimal"
	"go.uber.org/zap"
	"gorm.io/gorm"
	"math"
)

// UserShareMergeService 封装了自动合并的独立业务逻辑
type UserShareMergeService interface {
	// ExecuteAutoMerge 在独立的事务中执行一次自动合并检查
	ExecuteAutoMerge(ctx context.Context, userID, topicID, triggerTradeID uint64) error

	// MergeShares S2S 手动合并份额
	MergeShares(ctx context.Context, userID, topicID, quantity uint64, requestID string) (*entity.ShareEvent, error)
}

type userShareMergeService struct {
	logger                 *zap.Logger
	db                     *gorm.DB
	txManager              *tx.Manager
	userRepo               dao.UserRepository
	topicOptionRepo        dao.TopicOptionRepository
	userShareRepo          dao.UserShareRepository
	shareEventRepo         dao.ShareEventRepository
	transactionService     TransactionService
	userShareLedgerService UserShareLedgerService
}

// NewUserShareMergeService 构造函数
func NewUserShareMergeService(
	logger *zap.Logger,
	db *gorm.DB,
	txManager *tx.Manager,
	userRepo dao.UserRepository,
	topicOptionRepo dao.TopicOptionRepository,
	userShareRepo dao.UserShareRepository,
	shareEventRepo dao.ShareEventRepository,
	transactionService TransactionService,
	userShareLedgerService UserShareLedgerService,
) UserShareMergeService {
	return &userShareMergeService{
		logger:                 logger,
		db:                     db,
		txManager:              txManager,
		userRepo:               userRepo,
		topicOptionRepo:        topicOptionRepo,
		userShareRepo:          userShareRepo,
		shareEventRepo:         shareEventRepo,
		transactionService:     transactionService,
		userShareLedgerService: userShareLedgerService,
	}
}

// ExecuteAutoMerge 是自动合并的核心逻辑实现
func (s *userShareMergeService) ExecuteAutoMerge(ctx context.Context, userID, topicID, triggerTradeID uint64) error {
	log := s.logger.With(zap.Uint64("userID", userID), zap.Uint64("topicID", topicID), zap.Uint64("triggerTradeID", triggerTradeID))

	// 自动合并逻辑在一个独立的事务中运行
	return s.db.Transaction(func(tx *gorm.DB) error {
		user, err := s.userRepo.FindByID(ctx, userID)
		if err != nil {
			log.Warn("无法找到该用户，跳过合并", zap.Error(err))
			// 返回 nil，用户不存在，无意义
			return nil
		}

		options, err := s.topicOptionRepo.FindAllByTopicID(ctx, topicID)
		if err != nil || len(options) != 2 {
			log.Warn("无法找到话题的份额对，跳过合并", zap.Error(err))
			return nil // 同上，返回 nil 消耗消息
		}

		optionA, optionB := options[0], options[1]

		// 锁定持仓 A
		shareToFindOrCreateBeforeA := &entity.UserShare{
			UserID: user.ID, PartnerID: user.PartnerID, UID: user.UID, Username: user.Username,
			TopicID: topicID, OptionID: optionA.ID,
		}
		shareABefore, err := s.userShareRepo.FindOrCreateForUpdate(ctx, tx, shareToFindOrCreateBeforeA)
		if err != nil {
			return err // 事务将回滚，等待重试
		}

		// 锁定持仓 B
		shareToFindOrCreateBeforeB := &entity.UserShare{
			UserID: user.ID, PartnerID: user.PartnerID, UID: user.UID, Username: user.Username,
			TopicID: topicID, OptionID: optionB.ID,
		}
		shareBBefore, err := s.userShareRepo.FindOrCreateForUpdate(ctx, tx, shareToFindOrCreateBeforeB)
		if err != nil {
			return err // 事务将回滚，等待重试
		}

		mergeQuantity := uint64(math.Min(float64(shareABefore.Quantity), float64(shareBBefore.Quantity)))
		if mergeQuantity == 0 {
			log.Info("份额不足，无需合并")
			return nil // 成功
		}

		log.Info("检测到可合并份额，开始自动合并", zap.Uint64("mergeQuantity", mergeQuantity))
		amountToReturn := decimal.NewFromInt(int64(mergeQuantity))
		mergeReq := &AddTransactionRequest{
			PartnerID: user.PartnerID, TriggerUserID: userID, TriggerUserUID: &user.UID, TriggerUserUsername: &user.Username,
			TypeCode: entity.TransactionTypeCodeMergeCredit, Amount: amountToReturn, Currency: constant.CURRENCY,
			RefID: triggerTradeID, RefType: entity.TransactionRefTypeTradesMerge,
			Notes: &[]string{fmt.Sprintf("交易 #%d 后自动合并 %d 股", triggerTradeID, mergeQuantity)}[0],
		}
		if _, err := s.transactionService.AddTransactionInTx(ctx, tx, mergeReq); err != nil {
			return fmt.Errorf("合并返还代币失败: %w", err)
		}

		yesId, noId := optionA.ID, optionB.ID
		if optionB.Type == 1 {
			yesId, noId = optionB.ID, optionA.ID
		}
		shareEvent := &entity.ShareEvent{
			PartnerID: user.PartnerID, UID: user.UID, Username: user.Username, UserID: userID,
			TopicID: topicID, TriggerTradeID: triggerTradeID, EventType: entity.EventTypeMerge,
			OptionYesID: yesId, OptionNoID: noId, Quantity: mergeQuantity, AmountReturned: amountToReturn,
		}
		createdShareEvent, err := s.shareEventRepo.CreateInTransaction(ctx, tx, shareEvent)
		if err != nil {
			return fmt.Errorf("创建合并事件记录失败: %w", err)
		}

		if err := s.userShareRepo.MergeShares(ctx, tx, shareABefore, shareBBefore, mergeQuantity); err != nil {
			return err
		}

		shareAAfter, err := s.userShareRepo.FindByIDInTx(ctx, tx, shareABefore.ID)
		if err != nil {
			return fmt.Errorf("记录流水时重新获取持仓A失败: %w", err)
		}
		shareBAfter, err := s.userShareRepo.FindByIDInTx(ctx, tx, shareBBefore.ID)
		if err != nil {
			return fmt.Errorf("记录流水时重新获取持仓B失败: %w", err)
		}

		ledgerA := &AddLedgerRequest{
			PartnerID: user.PartnerID, UID: user.UID, Username: user.Username, UserID: userID, TopicID: topicID, OptionID: optionA.ID,
			ChangeType: entity.UserShareLedgerChangeTypeMergeDebit, ChangeAmount: -int64(mergeQuantity),
			QuantityBefore: shareABefore.Quantity, QuantityAfter: shareAAfter.Quantity,
			FrozenBefore: shareABefore.FrozenQuantity, FrozenAfter: shareAAfter.FrozenQuantity,
			RefID: createdShareEvent.ID, RefType: string(entity.TransactionRefTypeShareEvents), Notes: fmt.Sprintf("合并消耗 %d 股", mergeQuantity),
		}
		if err := s.userShareLedgerService.CreateLedgerInTx(ctx, tx, ledgerA); err != nil {
			return err
		}

		ledgerB := &AddLedgerRequest{
			PartnerID: user.PartnerID, UID: user.UID, Username: user.Username, UserID: userID, TopicID: topicID, OptionID: optionB.ID,
			ChangeType: entity.UserShareLedgerChangeTypeMergeDebit, ChangeAmount: -int64(mergeQuantity),
			QuantityBefore: shareBBefore.Quantity, QuantityAfter: shareBAfter.Quantity,
			FrozenBefore: shareBBefore.FrozenQuantity, FrozenAfter: shareBAfter.FrozenQuantity,
			RefID: createdShareEvent.ID, RefType: string(entity.TransactionRefTypeShareEvents), Notes: fmt.Sprintf("合并消耗 %d 股", mergeQuantity),
		}
		return s.userShareLedgerService.CreateLedgerInTx(ctx, tx, ledgerB)
	})
}

func (s *userShareMergeService) MergeShares(ctx context.Context, userID, topicID, quantity uint64, requestID string) (*entity.ShareEvent, error) {
	log := s.logger.With(zap.Uint64("userID", userID), zap.Uint64("topicID", topicID), zap.Uint64("quantity", quantity), zap.String("requestID", requestID))
	if quantity == 0 {
		return nil, errors.New("合并数量必须大于 0")
	}

	var createdShareEvent *entity.ShareEvent

	// 合并逻辑在一个独立的事务中运行
	err := s.txManager.Execute(ctx, func(tx *gorm.DB) error {
		user, err := s.userRepo.FindByIDInTx(ctx, tx, userID)
		if err != nil {
			log.Warn("无法找到该用户，跳过合并", zap.Error(err))
			return errors.New("用户不存在")
		}

		options, err := s.topicOptionRepo.FindAllByTopicID(ctx, topicID)
		if err != nil || len(options) != 2 {
			log.Warn("无法找到话题的份额对，跳过合并", zap.Error(err))
			return errors.New("话题选项无效")
		}

		optionA, optionB := options[0], options[1]
		shareToFindOrCreateBeforeA := &entity.UserShare{
			UserID: user.ID, PartnerID: user.PartnerID, UID: user.UID, Username: user.Username,
			TopicID: topicID, OptionID: optionA.ID,
		}
		shareABefore, err := s.userShareRepo.FindOrCreateForUpdate(ctx, tx, shareToFindOrCreateBeforeA)
		if err != nil {
			return err
		}
		shareToFindOrCreateBeforeB := &entity.UserShare{
			UserID: user.ID, PartnerID: user.PartnerID, UID: user.UID, Username: user.Username,
			TopicID: topicID, OptionID: optionB.ID,
		}
		shareBBefore, err := s.userShareRepo.FindOrCreateForUpdate(ctx, tx, shareToFindOrCreateBeforeB)
		if err != nil {
			return err
		}

		mergeQuantity := quantity
		if shareABefore.Quantity < mergeQuantity || shareBBefore.Quantity < mergeQuantity {
			log.Warn("份额不足，无法合并", zap.Uint64("reqQty", mergeQuantity), zap.Uint64("shareAQty", shareABefore.Quantity), zap.Uint64("shareBQty", shareBBefore.Quantity))
			return errors.New("份额不足，无法合并")
		}

		log.Info("S2S 开始合并份额", zap.Uint64("mergeQuantity", mergeQuantity))
		amountToReturn := decimal.NewFromInt(int64(mergeQuantity))

		// 1. 返还代币
		mergeReq := &AddTransactionRequest{
			PartnerID: user.PartnerID, TriggerUserID: userID, TriggerUserUID: &user.UID, TriggerUserUsername: &user.Username,
			TypeCode: entity.TransactionTypeCodeMergeCredit, Amount: amountToReturn, Currency: constant.CURRENCY,
			RefID:   0,
			RefType: entity.TransactionRefTypeShareEvents,
			Notes:   &[]string{fmt.Sprintf("S2S 自动合并 %d 股 (ReqID: %s)", mergeQuantity, requestID)}[0],
		}

		// 捕获返回的 mergeTransaction 对象
		mergeTransaction, err := s.transactionService.AddTransactionInTx(ctx, tx, mergeReq)
		if err != nil {
			return fmt.Errorf("合并返还代币失败: %w", err)
		}

		// 2. 创建 ShareEvent
		yesId, noId := optionA.ID, optionB.ID
		if optionB.Type == 1 {
			yesId, noId = optionB.ID, optionA.ID
		}
		shareEvent := &entity.ShareEvent{
			PartnerID: user.PartnerID, UID: user.UID, Username: user.Username, UserID: userID,
			TopicID: topicID, TriggerTradeID: 0,
			EventType:   entity.EventTypeMerge,
			OptionYesID: yesId, OptionNoID: noId, Quantity: mergeQuantity, AmountReturned: amountToReturn,
		}
		createdShareEvent, err = s.shareEventRepo.CreateInTransaction(ctx, tx, shareEvent)
		if err != nil {
			return fmt.Errorf("创建合并事件记录失败: %w", err)
		}

		// 2：调用UpdateRefIDInTx
		if err := s.transactionService.UpdateRefIDInTx(ctx, tx, mergeTransaction.ID, createdShareEvent.ID); err != nil {
			log.Error("回填 ShareEventID 到 Transaction 失败", zap.Error(err), zap.Uint64("txID", mergeTransaction.ID))
		}

		// 3. 扣减双方持仓
		if err := s.userShareRepo.MergeShares(ctx, tx, shareABefore, shareBBefore, mergeQuantity); err != nil {
			return err
		}

		// 4. 记录流水 (A)
		shareAAfter, err := s.userShareRepo.FindByIDInTx(ctx, tx, shareABefore.ID)
		if err != nil {
			return fmt.Errorf("记录流水时重新获取持仓A失败: %w", err)
		}
		ledgerA := &AddLedgerRequest{
			PartnerID:      user.PartnerID,
			UID:            user.UID,
			Username:       user.Username,
			UserID:         userID,
			TopicID:        topicID,
			OptionID:       optionA.ID,
			ChangeType:     entity.UserShareLedgerChangeTypeMergeDebit,
			ChangeAmount:   -int64(mergeQuantity),
			QuantityBefore: shareABefore.Quantity,
			QuantityAfter:  shareAAfter.Quantity,
			FrozenBefore:   shareABefore.FrozenQuantity,
			FrozenAfter:    shareAAfter.FrozenQuantity,
			RefID:          createdShareEvent.ID,
			RefType:        string(entity.TransactionRefTypeShareEvents),
			Notes:          fmt.Sprintf("合并消耗 %d 股", mergeQuantity),
		}
		if err := s.userShareLedgerService.CreateLedgerInTx(ctx, tx, ledgerA); err != nil {
			return err
		}

		// 5. 记录流水 (B)
		shareBAfter, err := s.userShareRepo.FindByIDInTx(ctx, tx, shareBBefore.ID)
		if err != nil {
			return fmt.Errorf("记录流水时重新获取持仓B失败: %w", err)
		}
		ledgerB := &AddLedgerRequest{
			PartnerID:      user.PartnerID,
			UID:            user.UID,
			Username:       user.Username,
			UserID:         userID,
			TopicID:        topicID,
			OptionID:       optionB.ID,
			ChangeType:     entity.UserShareLedgerChangeTypeMergeDebit,
			ChangeAmount:   -int64(mergeQuantity),
			QuantityBefore: shareBBefore.Quantity,
			QuantityAfter:  shareBAfter.Quantity,
			FrozenBefore:   shareBBefore.FrozenQuantity,
			FrozenAfter:    shareBAfter.FrozenQuantity,
			RefID:          createdShareEvent.ID,
			RefType:        string(entity.TransactionRefTypeShareEvents),
			Notes:          fmt.Sprintf("合并消耗 %d 股", mergeQuantity),
		}
		return s.userShareLedgerService.CreateLedgerInTx(ctx, tx, ledgerB)
	})

	if err != nil {
		return nil, err
	}

	return createdShareEvent, err
}
