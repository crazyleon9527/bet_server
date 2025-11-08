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
)

// SplitSharesRequest 定义了拆分请求的参数
type SplitSharesRequest struct {
	UserID         uint64
	User           *entity.User // 传入 User 实体以减少查询
	TopicID        uint64
	Quantity       uint64 // 要拆分的数量
	TriggerRefID   uint64 // 触发源 ID (例如订单ID，S2S时可为0)
	TriggerRefType string // 触发源类型
	Notes          string // 备注
}

// UserShareActionService 接口定义了份额相关的操作
type UserShareActionService interface {
	// ExecuteSplitInTx 在一个外部事务中执行份额拆分
	ExecuteSplitInTx(ctx context.Context, tx *gorm.DB, req *SplitSharesRequest) (*entity.ShareEvent, error)
	// SplitShares 启动一个新事务来执行份额拆分（S2S 接口使用）
	SplitShares(ctx context.Context, userID, topicID, quantity uint64, requestID string) (*entity.ShareEvent, error)
}

type userShareActionService struct {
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

// NewUserShareActionService 构造函数
func NewUserShareActionService(
	logger *zap.Logger,
	db *gorm.DB,
	txManager *tx.Manager,
	userRepo dao.UserRepository,
	topicOptionRepo dao.TopicOptionRepository,
	userShareRepo dao.UserShareRepository,
	shareEventRepo dao.ShareEventRepository,
	transactionService TransactionService,
	userShareLedgerService UserShareLedgerService,
) UserShareActionService {
	return &userShareActionService{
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

// SplitShares S2S 调用的入口，它自己管理事务
func (s *userShareActionService) SplitShares(ctx context.Context, userID, topicID, quantity uint64, requestID string) (*entity.ShareEvent, error) {
	var createdShareEvent *entity.ShareEvent
	err := s.txManager.Execute(ctx, func(tx *gorm.DB) error {
		user, err := s.userRepo.FindByIDInTx(ctx, tx, userID)
		if err != nil {
			return errors.New("用户不存在")
		}

		req := &SplitSharesRequest{
			UserID:         userID,
			User:           user,
			TopicID:        topicID,
			Quantity:       quantity,
			TriggerRefID:   0,                                            // S2S 手动拆分
			TriggerRefType: string(entity.TransactionRefTypeShareEvents), // 复用事件类型
			Notes:          fmt.Sprintf("S2S 拆分 %d 股 (ReqID: %s)", quantity, requestID),
		}

		createdShareEvent, err = s.ExecuteSplitInTx(ctx, tx, req)
		return err
	})

	if err != nil {
		return nil, err
	}

	return createdShareEvent, err
}

// ExecuteSplitInTx 在事务中执行拆分的核心逻辑
func (s *userShareActionService) ExecuteSplitInTx(ctx context.Context, tx *gorm.DB, req *SplitSharesRequest) (*entity.ShareEvent, error) {
	log := s.logger.With(zap.Uint64("userId", req.UserID), zap.Uint64("topicId", req.TopicID), zap.Uint64("quantity", req.Quantity))

	if req.Quantity == 0 {
		return nil, errors.New("拆分数量必须大于 0")
	}

	user := req.User

	// 1. 扣除拆分成本 (1:1 扣除)
	splitCost := decimal.NewFromInt(int64(req.Quantity))
	splitReq := &AddTransactionRequest{
		PartnerID:           user.PartnerID,
		TriggerUserID:       user.ID,
		TriggerUserUID:      &user.UID,
		TriggerUserUsername: &user.Username,
		TypeCode:            entity.TransactionTypeCodeSplitDebit, // 拆分扣款
		Amount:              splitCost,
		Currency:            constant.CURRENCY,
		RefID:               req.TriggerRefID, // 关联的订单ID或0
		RefType:             entity.TransactionRefType(req.TriggerRefType),
		Notes:               &req.Notes,
	}
	if _, err := s.transactionService.AddTransactionInTx(ctx, tx, splitReq); err != nil {
		return nil, fmt.Errorf("拆分失败，代币余额不足: %w", err)
	}

	// 2. 查找话题的两个选项
	options, err := s.topicOptionRepo.FindAllByTopicID(ctx, req.TopicID) // 复用 user_share_merge_service 的逻辑
	if err != nil || len(options) != 2 {
		return nil, fmt.Errorf("查找话题选项对失败: %w", err)
	}

	optionA, optionB := options[0], options[1]
	yesId, noId := optionA.ID, optionB.ID
	if optionB.Type == 1 {
		yesId, noId = optionB.ID, optionA.ID
	}

	// 3. 创建 ShareEvent 记录
	shareEvent := &entity.ShareEvent{
		PartnerID:      user.PartnerID,
		UID:            user.UID,
		Username:       user.Username,
		UserID:         user.ID,
		TopicID:        req.TopicID,
		TriggerOrderID: req.TriggerRefID,
		EventType:      entity.EventTypeSplit,
		OptionYesID:    yesId,
		OptionNoID:     noId,
		Quantity:       req.Quantity,
	}
	createdShareEvent, err := s.shareEventRepo.CreateInTransaction(ctx, tx, shareEvent)
	if err != nil {
		return nil, fmt.Errorf("创建拆分事件记录失败: %w", err)
	}

	// 为 Option A 增加持仓
	notesA := fmt.Sprintf("拆分获得 %d 股 (A)", req.Quantity)
	if err := s.creditSharesAndLog(ctx, tx, user, req.TopicID, optionA.ID, req.Quantity, createdShareEvent.ID, notesA); err != nil {
		return nil, fmt.Errorf("增加持仓 A 失败: %w", err)
	}

	// 为 Option B 增加持仓
	notesB := fmt.Sprintf("拆分获得 %d 股 (B)", req.Quantity)
	if err := s.creditSharesAndLog(ctx, tx, user, req.TopicID, optionB.ID, req.Quantity, createdShareEvent.ID, notesB); err != nil {
		return nil, fmt.Errorf("增加持仓 B 失败: %w", err)
	}

	log.Info("份额拆分成功")
	return createdShareEvent, nil
}

// creditSharesAndLog 是一个辅助函数，用于增加用户持仓并记录流水
func (s *userShareActionService) creditSharesAndLog(ctx context.Context, tx *gorm.DB, user *entity.User, topicID, optionID, quantity, refEventID uint64, notes string) error {

	// 查找或创建持仓
	shareToFindOrCreate := &entity.UserShare{
		UserID:    user.ID,
		PartnerID: user.PartnerID,
		UID:       user.UID,
		Username:  user.Username,
		TopicID:   topicID,
		OptionID:  optionID,
	}
	shareBefore, err := s.userShareRepo.FindOrCreateForUpdate(ctx, tx, shareToFindOrCreate)
	if err != nil {
		return fmt.Errorf("查找或创建持仓失败: %w", err)
	}

	// 增加持仓
	if err := s.userShareRepo.CreditShares(ctx, tx, shareBefore, quantity, decimal.NewFromInt(1)); err != nil {
		return fmt.Errorf("CreditShares 失败: %w", err)
	}

	// 获取更新后的持仓
	shareAfter, err := s.userShareRepo.FindByIDInTx(ctx, tx, shareBefore.ID)
	if err != nil {
		return fmt.Errorf("记录流水时重新获取持仓失败: %w", err)
	}

	// 创建持仓流水
	ledgerReq := &AddLedgerRequest{
		PartnerID:      user.PartnerID,
		UID:            user.UID,
		Username:       user.Username,
		UserID:         user.ID,
		TopicID:        topicID,
		OptionID:       optionID,
		ChangeType:     entity.UserShareLedgerChangeTypeSplitCredit,
		ChangeAmount:   int64(quantity),
		QuantityBefore: shareBefore.Quantity,
		QuantityAfter:  shareAfter.Quantity,
		FrozenBefore:   shareBefore.FrozenQuantity,
		FrozenAfter:    shareAfter.FrozenQuantity,
		RefID:          refEventID,
		RefType:        string(entity.TransactionRefTypeShareEvents),
		Notes:          notes,
	}

	return s.userShareLedgerService.CreateLedgerInTx(ctx, tx, ledgerReq)
}
