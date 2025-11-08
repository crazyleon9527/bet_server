package core

import (
	"context"
	"errors"
	"fmt"
	"github.com/hashrace/bet-server/pkg/tx"
	"time"

	"github.com/hashrace/bet-server/internal/service/queue"

	"github.com/hashrace/bet-server/internal/app/constant"
	"github.com/hashrace/bet-server/internal/dao"
	"github.com/hashrace/bet-server/internal/model/entity"
	"github.com/hashrace/bet-server/internal/trader/engine"
	"github.com/hashrace/bet-server/internal/trader/engine/core"
	"github.com/hashrace/bet-server/pkg/common"
	"github.com/shopspring/decimal"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

// OrderExecutionService 封装了订单执行、结算、取消等不区分上下文的核心业务逻辑
type OrderExecutionService interface {
	// SettleTrade 是处理撮合结果的核心入口
	// 它在一个 GORM 事务中运行，负责：
	// 1. 锁定 Maker 和 Taker 订单
	// 2. 更新双方订单的成交/剩余数量
	// 3. 结算双方的资金（扣款、入账、手续费）
	// 4. 结算双方的持仓（加股、减股）
	// 5. 创建 Trade 成交记录
	// 它返回需要后续入队的回调和合并任务
	SettleTrade(ctx context.Context, tx *gorm.DB, e core.TradeEvent) (*entity.Trade, []*PendingCallback, error)

	// PendingOrder 归档一个被引擎标记为完全成交的订单
	PendingOrder(ctx context.Context, tx *gorm.DB, orderID uint64) error

	// CancelOrderInternal 是取消订单的核心入口，设计为可在事务内被调用
	CancelOrderInternal(ctx context.Context, tx *gorm.DB, userID uint64, orderID uint64, isSystemCancel bool) error

	// SubmitOrderToEngine 提交订单到撮合引擎
	SubmitOrderToEngine(ctx context.Context, order *entity.Order) ([]core.Event, error)

	// ProcessEngineEvents 处理撮合引擎返回的订单事件
	ProcessEngineEvents(ctx context.Context, events []core.Event)

	// UnfreezeAssetsForOrder 是一个原子化的解冻订单资产（资金或持仓）的公共方法
	UnfreezeAssetsForOrder(ctx context.Context, tx *gorm.DB, order *entity.Order) error
}

// orderExecutionService 结构体，包含了执行订单业务所需的所有依赖
type orderExecutionService struct {
	logger                        *zap.Logger
	txManager                     *tx.Manager
	engine                        *engine.Engine
	orderRepo                     dao.OrderRepository
	orderHistoryRepo              dao.OrderHistoryRepository
	userRepo                      dao.UserRepository
	topicRepo                     dao.TopicRepository
	tradeRepo                     dao.TradeRepository
	userShareRepo                 dao.UserShareRepository
	topicOptionRepo               dao.TopicOptionRepository
	shareEventRepo                dao.ShareEventRepository
	partnerAccountRepo            dao.PartnerAccountRepository
	partnerConfigService          PartnerConfigService
	transactionService            TransactionService
	userShareLedgerService        UserShareLedgerService
	partnerCallbackService        queue.PartnerCallbackService
	userShareActionService        UserShareActionService
	callbackQueueService          queue.CallbackQueueService
	settlementPendingQueueService queue.OrderSettlementPendingQueueService
}

// NewOrderExecutionService 构造函数
func NewOrderExecutionService(
	logger *zap.Logger,
	txManager *tx.Manager,
	engine *engine.Engine,
	orderRepo dao.OrderRepository,
	orderHistoryRepo dao.OrderHistoryRepository,
	userRepo dao.UserRepository,
	topicRepo dao.TopicRepository,
	tradeRepo dao.TradeRepository,
	userShareRepo dao.UserShareRepository,
	topicOptionRepo dao.TopicOptionRepository,
	shareEventRepo dao.ShareEventRepository,
	partnerAccountRepo dao.PartnerAccountRepository,
	partnerConfigService PartnerConfigService,
	transactionService TransactionService,
	userShareLedgerService UserShareLedgerService,
	partnerCallbackService queue.PartnerCallbackService,
	userShareActionService UserShareActionService,
	callbackQueueService queue.CallbackQueueService,
	settlementPendingQueueService queue.OrderSettlementPendingQueueService,
) OrderExecutionService {
	return &orderExecutionService{
		logger:                        logger,
		txManager:                     txManager,
		engine:                        engine,
		orderRepo:                     orderRepo,
		orderHistoryRepo:              orderHistoryRepo,
		userRepo:                      userRepo,
		topicRepo:                     topicRepo,
		tradeRepo:                     tradeRepo,
		userShareRepo:                 userShareRepo,
		topicOptionRepo:               topicOptionRepo,
		shareEventRepo:                shareEventRepo,
		partnerAccountRepo:            partnerAccountRepo,
		partnerConfigService:          partnerConfigService,
		transactionService:            transactionService,
		userShareLedgerService:        userShareLedgerService,
		partnerCallbackService:        partnerCallbackService,
		userShareActionService:        userShareActionService,
		callbackQueueService:          callbackQueueService,
		settlementPendingQueueService: settlementPendingQueueService,
	}
}

// PendingCallback 定义一个结构体来在函数间传递回调任务
type PendingCallback struct {
	PartnerID uint64
	UserID    uint64
	EventType queue.CallbackEventType
	Payload   queue.EventPayload
}

// CancelOrderInternal 是核心的取消订单私有方法
func (s *orderExecutionService) CancelOrderInternal(ctx context.Context, tx *gorm.DB, userID uint64, orderID uint64, isSystemCancel bool) error {
	// 1. 查找 OPEN 状态的订单
	order, err := s.orderRepo.FindOpenOrderByIDForUpdate(ctx, tx, orderID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return errors.New("订单不存在或已完成")
		}
		return err
	}

	if !isSystemCancel && order.UserID != userID {
		return errors.New("无权限操作此订单")
	}

	// 2. 如果订单是 OPEN 或 PartiallyFilled，才需要从撮合引擎取消
	if order.Status == entity.OrderStatusOpen || order.Status == entity.OrderStatusPartiallyFilled {
		option, err := s.topicOptionRepo.FindByIDInTx(ctx, tx, order.OptionID)
		if err != nil {
			return fmt.Errorf("取消订单时查找 option %d 失败: %w", order.OptionID, err)
		}
		if option.MarketSymbol == "" {
			return fmt.Errorf("option %d 的 market_symbol 为空，无法取消", order.OptionID)
		}
		pair := option.MarketSymbol
		_, err = s.engine.CancelOrder(ctx, pair, order.ID)
		if err != nil {
			s.logger.Warn("从撮合引擎取消订单失败，可能已被成交", zap.Error(err), zap.Uint64("orderID", orderID))
		}

		// 3. 解冻资产 (只有 OPEN 状态的订单才有被冻结的资产)
		if err := s.UnfreezeAssetsForOrder(ctx, tx, order); err != nil {
			return err
		}
	} else {
		// 订单是 PENDING 状态，尚未冻结资产，无需解冻，也无需通知引擎
		s.logger.Info("正在取消一个 PENDING 状态的订单，无需解冻", zap.Uint64("orderID", orderID))
	}

	// 4. 归档订单
	return s.archiveCancelledOrder(ctx, tx, order)
}

// UnfreezeAssetsForOrder 负责原子化地解冻订单所占用的资产
func (s *orderExecutionService) UnfreezeAssetsForOrder(ctx context.Context, tx *gorm.DB, order *entity.Order) error {
	if order.UnfilledQuantity == 0 {
		return nil
	}
	if order.OrderSide == entity.OrderSideBuy {
		unfreezeAmount := order.Price.Mul(decimal.NewFromInt(int64(order.UnfilledQuantity)))
		if unfreezeAmount.IsPositive() {
			unfreezeReq := &AddTransactionRequest{
				PartnerID:           order.PartnerID,
				TriggerUserID:       order.UserID,
				TriggerUserUID:      &order.UID,
				TriggerUserUsername: &order.Username,
				TypeCode:            entity.TransactionTypeCodeTradeUnfreeze,
				Amount:              unfreezeAmount,
				Currency:            constant.CURRENCY,
				RefID:               order.ID,
				RefType:             entity.TransactionRefTypeOrderCancel,
				Notes:               &[]string{fmt.Sprintf("取消买单 #%d，解冻资金", order.ID)}[0],
			}
			_, err := s.transactionService.AddTransactionInTx(ctx, tx, unfreezeReq)
			return err
		}
		return nil
	}
	shareToFindOrCreate := &entity.UserShare{
		UserID:    order.UserID,
		PartnerID: order.PartnerID,
		UID:       order.UID,
		Username:  order.Username,
		TopicID:   order.TopicID,
		OptionID:  order.OptionID,
	}
	shareBefore, err := s.userShareRepo.FindOrCreateForUpdate(ctx, tx, shareToFindOrCreate)
	if err != nil {
		return fmt.Errorf("解冻时查找持仓失败: %w", err)
	}
	if err := s.userShareRepo.Unfreeze(ctx, tx, shareBefore, order.UnfilledQuantity); err != nil {
		return fmt.Errorf("解冻持仓失败: %w", err)
	}
	shareAfter, err := s.userShareRepo.FindByIDInTx(ctx, tx, shareBefore.ID)
	if err != nil {
		return fmt.Errorf("记录流水时重新获取持仓失败: %w", err)
	}
	ledgerReq := &AddLedgerRequest{
		PartnerID:      shareBefore.PartnerID,
		UID:            shareBefore.UID,
		Username:       shareBefore.Username,
		UserID:         shareBefore.UserID,
		TopicID:        shareBefore.TopicID,
		OptionID:       shareBefore.OptionID,
		ChangeType:     entity.UserShareLedgerChangeTypeCancelUnfreeze,
		ChangeAmount:   int64(order.UnfilledQuantity),
		QuantityBefore: shareBefore.Quantity,
		QuantityAfter:  shareAfter.Quantity,
		FrozenBefore:   shareBefore.FrozenQuantity,
		FrozenAfter:    shareAfter.FrozenQuantity,
		RefID:          order.ID,
		RefType:        string(entity.TransactionRefTypeOrders),
		Notes:          fmt.Sprintf("取消卖单 #%d 解冻 %d 股", order.ID, order.UnfilledQuantity),
	}
	return s.userShareLedgerService.CreateLedgerInTx(ctx, tx, ledgerReq)
}

// archiveCancelledOrder 存档取消的订单
func (s *orderExecutionService) archiveCancelledOrder(ctx context.Context, tx *gorm.DB, order *entity.Order) error {
	finalStatus := entity.OrderHistoryStatusCanceled
	avgFillPrice := decimal.Zero
	var err error
	if order.FilledQuantity > 0 {
		finalStatus = entity.OrderHistoryStatusPartiallyFilledAndCanceled
		avgFillPrice, err = s.tradeRepo.CalculateAvgFillPriceForOrder(ctx, tx, order.ID)
		if err != nil {
			return fmt.Errorf("计算平均成交价失败: %w", err)
		}
	}
	_, err = s.orderRepo.MoveToHistory(ctx, tx, *order, finalStatus, avgFillPrice)
	return err
}

// SubmitOrderToEngine 负责将订单提交到撮合引擎
func (s *orderExecutionService) SubmitOrderToEngine(ctx context.Context, order *entity.Order) ([]core.Event, error) {
	option, err := s.topicOptionRepo.FindByID(ctx, order.OptionID)
	if err != nil {
		s.logger.Error("获取话题选项失败:" + err.Error())
		return nil, err
	}

	if option.MarketSymbol == "" {
		s.logger.Error("订单交易项为空，无法提交到引擎：%v" + option.MarketSymbol)
		return nil, fmt.Errorf("订单交易项为空，无法提交到引擎: " + option.MarketSymbol)
	}

	// 5. 调用撮合引擎 (在 GORM 事务之外)
	events, err := s.engine.SubmitOrder(ctx, core.Order{
		ID:     order.ID,
		Pair:   option.MarketSymbol,
		Side:   core.OrderSide(order.OrderSide),
		Type:   core.OrderType(order.OrderType),
		Price:  order.Price,
		Amount: decimal.NewFromUint64(order.UnfilledQuantity),
		Total:  order.Total,
	})
	if err != nil {
		s.logger.Error("订单提交引擎失败", zap.Error(err))
		return nil, err
	}

	s.logger.Info("订单提交引擎成功", zap.Uint64("orderId", order.ID))
	return events, nil
}

// ProcessEngineEvents 在事务中处理引擎返回的事件
func (s *orderExecutionService) ProcessEngineEvents(ctx context.Context, events []core.Event) {
	err := s.txManager.Execute(ctx, func(tx *gorm.DB) error {
		s.logger.Debug("开始处理撮合引擎事件", zap.Int("event_count", len(events)))

		for _, event := range events {
			switch e := event.(type) {
			case core.TradeEvent:
				err := s.handleTradeEvent(ctx, tx, e)
				if err != nil {
					s.logger.Error("处理TradeEvent失败，将回滚事务", zap.Error(err))
					return err
				}
			case core.OrderCompleteEvent:
				err := s.callbackToPartner(ctx, tx, e.ID)
				if err != nil {
					s.logger.Error("处理订单完结事件失败，将回滚事务", zap.Error(err), zap.Uint64("orderId", e.ID))
					return err
				}
			case core.OrderCancelledEvent:
				s.logger.Debug("订单已取消", zap.Uint64("orderId", e.ID))
			case core.OrderCreatedEvent:
				s.logger.Debug("订单已挂单", zap.Uint64("orderId", e.ID))
			}
		}

		return nil
	})

	// tx.Manager.Execute 已经自动处理了 Commit/Rollback 和回调
	if err != nil {
		s.logger.Error("ProcessEngineEvents 事务执行失败", zap.Error(err))
	}
}

// handleTradeEvent 处理成交事件
// 每个事件的“挂单者”和“吃单者”的订单状态都要更新，不管是市价单还是限价单
// 成交数量不可超过订单的数量
func (s *orderExecutionService) handleTradeEvent(ctx context.Context, tx *gorm.DB, e core.TradeEvent) error {

	// todo 更新 order
	makerOrder, err := s.orderRepo.FindOpenOrderByIDForUpdate(ctx, tx, e.MakerID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {

			_, historyErr := s.orderHistoryRepo.FindByOriginalOrderIDInTx(ctx, tx, e.MakerID)
			if historyErr == nil {
				s.logger.Warn("结算时发现Maker订单已处理完毕，跳过此笔成交",
					zap.Uint64("makerOrderId", e.MakerID),
					zap.Uint64("takerOrderId", e.TakerID),
				)
				return nil
			}

			s.logger.Warn("Taker 订单已消失，将作废此笔交易并撤销 Maker 订单", zap.Any("tradeEvent", e))

			// 调用内部撤单方法，撤销 Maker 的订单以释放其资产
			if cancelErr := s.CancelOrderInternal(ctx, tx, 0, e.MakerID, true); cancelErr != nil {

				// 如果撤销失败的原因是“订单不存在或已完成”，我们将其视为成功
				if cancelErr.Error() == "订单不存在或已完成" {
					s.logger.Warn("作废交易时，目标 Maker 订单已处理完毕，无需再次撤销", zap.Uint64("makerOrderId", e.MakerID))
				} else {
					// 对于其他未知错误，仍然视为严重问题
					s.logger.Error("CRITICAL: 作废交易时，撤销 Maker 订单失败", zap.Error(cancelErr), zap.Uint64("makerOrderId", e.MakerID))
					return cancelErr
				}
			}
			return nil
		}
		// 如果不是 "record not found" 错误，或者在历史表中也找不到，则确实是严重错误
		return fmt.Errorf("找不到Maker订单 %d: %w", e.MakerID, err)
	}

	takerOrder, err := s.orderRepo.FindOpenOrderByIDForUpdate(ctx, tx, e.TakerID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			_, historyErr := s.orderHistoryRepo.FindByOriginalOrderIDInTx(ctx, tx, e.TakerID)
			if historyErr == nil {
				s.logger.Warn("结算时发现Taker订单已处理完毕，跳过此笔成交",
					zap.Uint64("makerOrderId", e.MakerID),
					zap.Uint64("takerOrderId", e.TakerID),
				)
				return nil
			}

			s.logger.Warn("Maker 订单已消失，将作废此笔交易并撤销 Taker 订单", zap.Any("tradeEvent", e))

			// 调用内部撤单方法，将 Taker 的订单取消，资产解冻
			// 这里的 userID 传 0，因为是系统行为
			if cancelErr := s.CancelOrderInternal(ctx, tx, 0, e.TakerID, true); cancelErr != nil {

				// 如果撤销失败的原因是“订单不存在或已完成”，我们将其视为成功
				if cancelErr.Error() == "订单不存在或已完成" {
					s.logger.Warn("作废交易时，目标 Maker 订单已处理完毕，无需再次撤销", zap.Uint64("takerOrderId", e.TakerID))
				} else {
					// 对于其他未知错误，仍然视为严重问题
					s.logger.Error("CRITICAL: 作废交易时，撤销 Maker 订单失败", zap.Error(cancelErr), zap.Uint64("takerOrderId", e.TakerID))
					return cancelErr
				}
			}
			return nil // 成功作废交易，继续处理下一笔
		}
		return fmt.Errorf("找不到Taker订单 %d: %w", e.TakerID, err)
	}
	topic, err := s.topicRepo.FindByIDInTx(ctx, tx, makerOrder.TopicID)
	if err != nil {
		return fmt.Errorf("结算时查找话题 %d 失败: %w", makerOrder.TopicID, err)
	}
	if topic.Status != entity.TopicStatusOpen {
		s.logger.Error("CRITICAL: 结算中止，话题状态已关闭但仍发生撮合", zap.Any("tradeEvent", e))
		_ = s.CancelOrderInternal(ctx, tx, 0, makerOrder.ID, true)
		_ = s.CancelOrderInternal(ctx, tx, 0, takerOrder.ID, true)
		return fmt.Errorf("结算中止：话题 %d 已非开放状态(%s)", topic.ID, topic.Status)
	}
	var buyer, seller *entity.Order
	if takerOrder.OrderSide == entity.OrderSideBuy {
		buyer, seller = takerOrder, makerOrder
	} else {
		buyer, seller = makerOrder, takerOrder
	}
	buyerUser, err := s.userRepo.FindByIDInTx(ctx, tx, buyer.UserID)
	if err != nil {
		return fmt.Errorf("结算时查找买家用户信息 %d 失败: %w", buyer.UserID, err)
	}
	sellerUser, err := s.userRepo.FindByIDInTx(ctx, tx, seller.UserID)
	if err != nil {
		return fmt.Errorf("结算时查找卖家用户信息 %d 失败: %w", seller.UserID, err)
	}
	if buyerUser.Status != entity.UserStatusActive || sellerUser.Status != entity.UserStatusActive {
		s.logger.Error("CRITICAL: 结算中止，交易用户状态异常", zap.Any("tradeEvent", e))
		_ = s.CancelOrderInternal(ctx, tx, 0, makerOrder.ID, true)
		_ = s.CancelOrderInternal(ctx, tx, 0, takerOrder.ID, true)
		return errors.New("结算中止：交易用户状态异常")
	}

	tradeQuantity := uint64(e.Amount.IntPart())
	makerOrder.FilledQuantity += tradeQuantity
	makerOrder.UnfilledQuantity -= tradeQuantity
	if makerOrder.UnfilledQuantity > 0 {
		makerOrder.Status = entity.OrderStatusPartiallyFilled
	}
	if err = s.orderRepo.UpdateInTransaction(ctx, tx, makerOrder); err != nil {
		return err
	}
	takerOrder.FilledQuantity += tradeQuantity
	takerOrder.UnfilledQuantity -= tradeQuantity
	if takerOrder.UnfilledQuantity > 0 {
		takerOrder.Status = entity.OrderStatusPartiallyFilled
	}
	if err = s.orderRepo.UpdateInTransaction(ctx, tx, takerOrder); err != nil {
		return err
	}
	if err = s.settleForBuyer(ctx, tx, buyer, e.Amount, e.Price); err != nil {
		return err
	}
	if err = s.settleForSeller(ctx, tx, seller, e.Amount, e.Price); err != nil {
		return err
	}
	tradeRecord, err := s.createTradeRecord(ctx, tx, e, buyer, seller)
	if err != nil {
		return err
	}

	// 实时更新话题的总成交额和总成交股数
	tradeValue := tradeRecord.Price.Mul(decimal.NewFromUint64(tradeRecord.Quantity))
	if err := tx.Model(&entity.Topic{}).Where("id = ?", tradeRecord.TopicID).Updates(map[string]interface{}{
		"total_volume": gorm.Expr("total_volume + ?", tradeValue),
		"total_shares": gorm.Expr("total_shares + ?", tradeRecord.Quantity),
	}).Error; err != nil {
		// 即使这里失败，也不应该回滚整个成交事务，所以只记录错误
		s.logger.Error("实时更新话题成交统计失败",
			zap.Uint64("topicId", tradeRecord.TopicID),
			zap.Error(err),
		)
	}

	return nil
}

// settleForBuyer 封装买家结算逻辑
func (s *orderExecutionService) settleForBuyer(ctx context.Context, tx *gorm.DB, buyer *entity.Order, amount, price decimal.Decimal) error {
	tradeValue := price.Mul(amount)
	debitReq := &AddTransactionRequest{
		PartnerID:           buyer.PartnerID,
		TriggerUserID:       buyer.UserID,
		TriggerUserUID:      &buyer.UID,
		TriggerUserUsername: &buyer.Username,
		TypeCode:            entity.TransactionTypeCodeTradeDebit,
		Amount:              tradeValue,
		Currency:            constant.CURRENCY,
		RefID:               buyer.ID,
		RefType:             entity.TransactionRefTypeTradesDebit,
		Notes:               &[]string{fmt.Sprintf("买入成交，订单 #%d", buyer.ID)}[0],
	}
	if _, err := s.transactionService.AddTransactionInTx(ctx, tx, debitReq); err != nil {
		return fmt.Errorf("买家资金扣款失败: %w", err)
	}
	buyerShareToFindOrCreate := &entity.UserShare{
		UserID:    buyer.UserID,
		PartnerID: buyer.PartnerID,
		UID:       buyer.UID,
		Username:  buyer.Username,
		TopicID:   buyer.TopicID,
		OptionID:  buyer.OptionID,
	}
	shareBefore, err := s.userShareRepo.FindOrCreateForUpdate(ctx, tx, buyerShareToFindOrCreate)
	if err != nil {
		return err
	}
	if err := s.userShareRepo.CreditShares(ctx, tx, shareBefore, uint64(amount.IntPart()), price); err != nil {
		return err
	}
	shareAfter, err := s.userShareRepo.FindByIDInTx(ctx, tx, shareBefore.ID)
	if err != nil {
		return fmt.Errorf("记录流水时重新获取持仓失败: %w", err)
	}
	ledgerReq := &AddLedgerRequest{
		PartnerID:      shareBefore.PartnerID,
		UID:            shareBefore.UID,
		Username:       shareBefore.Username,
		UserID:         shareBefore.UserID,
		TopicID:        shareBefore.TopicID,
		OptionID:       shareBefore.OptionID,
		ChangeType:     entity.UserShareLedgerChangeTypeBuyTrade,
		ChangeAmount:   amount.IntPart(),
		QuantityBefore: shareBefore.Quantity,
		QuantityAfter:  shareAfter.Quantity,
		FrozenBefore:   shareBefore.FrozenQuantity,
		FrozenAfter:    shareAfter.FrozenQuantity,
		RefID:          buyer.ID,
		RefType:        string(entity.TransactionRefTypeTrades),
		Notes:          fmt.Sprintf("买入成交 %s 股", amount.String()),
	}
	s.logger.Info("买家结算成功", zap.Uint64("userId", buyer.UserID), zap.String("value", tradeValue.String()))
	return s.userShareLedgerService.CreateLedgerInTx(ctx, tx, ledgerReq)
}

// settleForSeller 封装卖家结算逻辑
func (s *orderExecutionService) settleForSeller(ctx context.Context, tx *gorm.DB, seller *entity.Order, amount, price decimal.Decimal) error {
	sellerShareToFindOrCreate := &entity.UserShare{
		UserID:    seller.UserID,
		PartnerID: seller.PartnerID,
		UID:       seller.UID,
		Username:  seller.Username,
		TopicID:   seller.TopicID,
		OptionID:  seller.OptionID,
	}
	shareBefore, err := s.userShareRepo.FindOrCreateForUpdate(ctx, tx, sellerShareToFindOrCreate)
	if err != nil {
		return fmt.Errorf("结算卖家时查找持仓失败: %w", err)
	}
	if err = s.userShareRepo.DebitShares(ctx, tx, shareBefore, uint64(amount.IntPart())); err != nil {
		return fmt.Errorf("卖家持仓扣除失败: %w", err)
	}
	shareAfter, err := s.userShareRepo.FindByIDInTx(ctx, tx, shareBefore.ID)
	if err != nil {
		return fmt.Errorf("记录流水时重新获取持仓失败: %w", err)
	}
	ledgerReq := &AddLedgerRequest{
		PartnerID:      shareBefore.PartnerID,
		UID:            shareBefore.UID,
		Username:       shareBefore.Username,
		UserID:         shareBefore.UserID,
		TopicID:        shareBefore.TopicID,
		OptionID:       shareBefore.OptionID,
		ChangeType:     entity.UserShareLedgerChangeTypeSellTradeDebit,
		ChangeAmount:   0,
		QuantityBefore: shareBefore.Quantity,
		QuantityAfter:  shareAfter.Quantity,
		FrozenBefore:   shareBefore.FrozenQuantity,
		FrozenAfter:    shareAfter.FrozenQuantity,
		RefID:          seller.ID,
		RefType:        string(entity.TransactionRefTypeTrades),
		Notes:          fmt.Sprintf("卖出成交 %s 股, 订单 #%d", amount.String(), seller.ID),
	}
	if err := s.userShareLedgerService.CreateLedgerInTx(ctx, tx, ledgerReq); err != nil {
		return fmt.Errorf("为卖家创建持仓流水失败: %w", err)
	}
	grossProceeds := price.Mul(amount)
	feeRate, err := s.partnerConfigService.GetTradeFeeRate(ctx, seller.PartnerID)
	if err != nil {
		s.logger.Error("获取手续费率失败，将使用0费率", zap.Error(err), zap.Uint64("partnerId", seller.PartnerID))
		feeRate = decimal.Zero
	}
	fee := grossProceeds.Mul(feeRate).Round(6)
	netProceeds := grossProceeds.Sub(fee)
	if fee.IsPositive() {
		feeReq := &AddTransactionRequest{
			PartnerID:           seller.PartnerID,
			TriggerUserID:       seller.UserID,
			TriggerUserUID:      &seller.UID,
			TriggerUserUsername: &seller.Username,
			TypeCode:            entity.TransactionTypeCodeTradeFee,
			Amount:              fee, Currency: constant.CURRENCY,
			RefID:   seller.ID,
			RefType: entity.TransactionRefTypeTradesFee,
			Notes:   &[]string{fmt.Sprintf("订单 #%d 成交手续费", seller.ID)}[0],
		}
		if _, err = s.transactionService.AddTransactionInTx(ctx, tx, feeReq); err != nil {
			return fmt.Errorf("手续费扣款失败: %w", err)
		}
	}
	if netProceeds.IsPositive() {
		creditReq := &AddTransactionRequest{
			PartnerID:           seller.PartnerID,
			TriggerUserID:       seller.UserID,
			TriggerUserUID:      &seller.UID,
			TriggerUserUsername: &seller.Username,
			TypeCode:            entity.TransactionTypeCodeTradeCredit,
			Amount:              netProceeds,
			Currency:            constant.CURRENCY,
			RefID:               seller.ID,
			RefType:             entity.TransactionRefTypeTradesCredit,
			Notes:               &[]string{fmt.Sprintf("卖出成交，订单 #%d", seller.ID)}[0],
		}
		if _, err = s.transactionService.AddTransactionInTx(ctx, tx, creditReq); err != nil {
			return fmt.Errorf("卖家资金入账失败: %w", err)
		}
	}
	s.logger.Info("卖家结算成功", zap.Uint64("userId", seller.UserID), zap.String("netProceeds", netProceeds.String()))
	return nil
}

// createTradeRecord 封装创建成交记录逻辑
func (s *orderExecutionService) createTradeRecord(ctx context.Context, tx *gorm.DB, e core.TradeEvent, buyer, seller *entity.Order) (*entity.Trade, error) {
	tradeRecord := &entity.Trade{
		TopicID:        buyer.TopicID,
		OptionID:       buyer.OptionID,
		BuyerID:        buyer.UserID,
		SellerID:       seller.UserID,
		BuyOrderID:     buyer.ID,
		SellOrderID:    seller.ID,
		BuyerUsername:  buyer.Username,
		SellerUsername: seller.Username,
		Quantity:       uint64(e.Amount.IntPart()),
		Price:          e.Price,
		TradeTime:      common.Timestamp(time.Now()),
		IsTakerBuy:     buyer.ID == e.TakerID,
	}
	createdTrade, err := s.tradeRepo.CreateInTransaction(ctx, tx, tradeRecord)
	if err != nil {
		return nil, err
	}
	return createdTrade, nil
}

// callbackToPartner 封装归档已完成订单的逻辑
func (s *orderExecutionService) callbackToPartner(ctx context.Context, tx *gorm.DB, orderID uint64) error {
	// 收到事件后，延迟5分钟，修改订单状态为已完成，结算状态为待结算
	_, err := s.settlementPendingQueueService.EnqueueSettlement(ctx, &queue.SettlementPendingMessage{})
	if err != nil {
		return err
	}
	return err
}

// processAutoSplit 封装了当卖单持仓不足时，自动拆分份额的完整逻辑
func (s *orderExecutionService) processAutoSplit(ctx context.Context, tx *gorm.DB, user *entity.User, order *entity.Order, shortfall uint64) error {
	s.logger.Info("持仓不足，开始自动拆分", zap.Uint64("userId", user.ID), zap.Uint64("orderId", order.ID), zap.Uint64("shortfall", shortfall))

	req := &SplitSharesRequest{
		UserID:         user.ID,
		User:           user,
		TopicID:        order.TopicID,
		Quantity:       shortfall,
		TriggerRefID:   order.ID,
		TriggerRefType: string(entity.TransactionRefTypeOrderSplit),
		Notes:          fmt.Sprintf("卖单 #%d 自动拆分 %d 股", order.ID, shortfall),
	}

	// 在当前订单的事务中执行拆分
	_, err := s.userShareActionService.ExecuteSplitInTx(ctx, tx, req)
	if err != nil {
		return err
	}

	return nil
}

// SettleTrade 结算成交
func (s *orderExecutionService) SettleTrade(ctx context.Context, tx *gorm.DB, e core.TradeEvent) (*entity.Trade, []*PendingCallback, error) {
	var callbacksToSend []*PendingCallback
	if e.Amount.IsZero() {
		s.logger.Warn("接收到成交量为零的无效交易事件，已自动忽略",
			zap.Uint64("makerOrderId", e.MakerID),
			zap.Uint64("takerOrderId", e.TakerID),
		)
		return nil, nil, nil
	}

	// 锁定 Maker 订单
	makerOrder, err := s.orderRepo.FindOpenOrderByIDForUpdate(ctx, tx, e.MakerID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			// 检查是否已在历史表
			_, historyErr := s.orderHistoryRepo.FindByOriginalOrderIDInTx(ctx, tx, e.MakerID)
			if historyErr == nil {
				s.logger.Warn("结算时发现Maker订单已处理完毕，跳过此笔成交",
					zap.Uint64("makerOrderId", e.MakerID),
					zap.Uint64("takerOrderId", e.TakerID),
				)
				return nil, nil, nil
			}
			// GORM 找不到记录，历史表也找不到，这是一个错误
			s.logger.Error("CRITICAL: 结算时找不到 Maker 订单", zap.Uint64("makerOrderId", e.MakerID), zap.Error(err))
		}
		return nil, nil, fmt.Errorf("结算时找不到Maker订单 %d: %w", e.MakerID, err)
	}

	// 锁定 Taker 订单
	takerOrder, err := s.orderRepo.FindOpenOrderByIDForUpdate(ctx, tx, e.TakerID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			_, historyErr := s.orderHistoryRepo.FindByOriginalOrderIDInTx(ctx, tx, e.TakerID)
			if historyErr == nil {
				s.logger.Warn("结算时发现Taker订单已处理完毕，跳过此笔成交",
					zap.Uint64("makerOrderId", e.MakerID),
					zap.Uint64("takerOrderId", e.TakerID),
				)
				return nil, nil, nil
			}
			s.logger.Error("CRITICAL: 结算时找不到 Taker 订单", zap.Uint64("takerOrderId", e.TakerID), zap.Error(err))
		}
		return nil, nil, fmt.Errorf("结算时找不到Taker订单 %d: %w", e.TakerID, err)
	}

	// 校验话题状态
	topic, err := s.topicRepo.FindByIDInTx(ctx, tx, makerOrder.TopicID)
	if err != nil {
		return nil, nil, fmt.Errorf("结算时查找话题 %d 失败: %w", makerOrder.TopicID, err)
	}
	if topic.Status != entity.TopicStatusOpen {
		s.logger.Error("CRITICAL: 结算中止，话题状态已关闭但仍发生撮合", zap.Any("tradeEvent", e))
		// 尝试撤销这两个订单
		_ = s.CancelOrderInternal(ctx, tx, 0, makerOrder.ID, true)
		_ = s.CancelOrderInternal(ctx, tx, 0, takerOrder.ID, true)
		return nil, nil, fmt.Errorf("结算中止：话题 %d 已非开放状态(%s)", topic.ID, topic.Status)
	}

	// 校验用户状态
	buyerUser, err := s.userRepo.FindByIDInTx(ctx, tx, (map[bool]uint64{true: takerOrder.UserID, false: makerOrder.UserID})[takerOrder.OrderSide == entity.OrderSideBuy])
	if err != nil {
		return nil, nil, fmt.Errorf("结算时查找买家用户信息失败: %w", err)
	}
	sellerUser, err := s.userRepo.FindByIDInTx(ctx, tx, (map[bool]uint64{true: takerOrder.UserID, false: makerOrder.UserID})[takerOrder.OrderSide == entity.OrderSideSell])
	if err != nil {
		return nil, nil, fmt.Errorf("结算时查找卖家用户信息失败: %w", err)
	}
	if buyerUser.Status != entity.UserStatusActive || sellerUser.Status != entity.UserStatusActive {
		s.logger.Error("CRITICAL: 结算中止，交易用户状态异常", zap.Any("tradeEvent", e))
		_ = s.CancelOrderInternal(ctx, tx, 0, makerOrder.ID, true)
		_ = s.CancelOrderInternal(ctx, tx, 0, takerOrder.ID, true)
		return nil, nil, errors.New("结算中止：交易用户状态异常")
	}

	var buyer, seller *entity.Order
	if takerOrder.OrderSide == entity.OrderSideBuy {
		buyer, seller = takerOrder, makerOrder
	} else {
		buyer, seller = makerOrder, takerOrder
	}

	// 更新订单成交数量
	tradeQuantity := uint64(e.Amount.IntPart())
	makerOrder.FilledQuantity += tradeQuantity
	makerOrder.UnfilledQuantity -= tradeQuantity
	if makerOrder.UnfilledQuantity > 0 {
		makerOrder.Status = entity.OrderStatusPartiallyFilled
	}
	if err := s.orderRepo.UpdateInTransaction(ctx, tx, makerOrder); err != nil {
		return nil, nil, err
	}

	takerOrder.FilledQuantity += tradeQuantity
	takerOrder.UnfilledQuantity -= tradeQuantity
	if takerOrder.UnfilledQuantity > 0 {
		takerOrder.Status = entity.OrderStatusPartiallyFilled
	}
	if err := s.orderRepo.UpdateInTransaction(ctx, tx, takerOrder); err != nil {
		return nil, nil, err
	}

	// 结算双方资产
	if err := s.settleForBuyer(ctx, tx, buyer, e.Amount, e.Price); err != nil {
		return nil, nil, err
	}
	if err := s.settleForSeller(ctx, tx, seller, e.Amount, e.Price); err != nil {
		return nil, nil, err
	}

	// 创建成交记录
	tradeRecord, err := s.createTradeRecord(ctx, tx, e, buyer, seller)
	if err != nil {
		return nil, nil, err
	}

	// 更新话题成交额
	tradeValue := tradeRecord.Price.Mul(decimal.NewFromUint64(tradeRecord.Quantity))
	if err := tx.Model(&entity.Topic{}).Where("id = ?", tradeRecord.TopicID).Updates(map[string]interface{}{
		"total_volume": gorm.Expr("total_volume + ?", tradeValue),
		"total_shares": gorm.Expr("total_shares + ?", tradeRecord.Quantity),
	}).Error; err != nil {
		s.logger.Error("实时更新话题成交统计失败",
			zap.Uint64("topicId", tradeRecord.TopicID),
			zap.Error(err),
		)
	}

	// 收集回调任务 (买家)
	callbacksToSend = append(callbacksToSend, &PendingCallback{
		PartnerID: buyerUser.PartnerID,
		UserID:    buyerUser.ID,
		EventType: queue.EventTypeTradeExecuted,
		Payload: queue.EventPayload{
			TradeID:      tradeRecord.ID,
			OrderID:      buyer.ID,
			UID:          buyerUser.UID,
			OrderType:    "BUY",
			ActualAmount: "0", // 买家回调不关心金额
			Fee:          "0",
		},
	})

	// 收集回调任务 (卖家)
	feeRate, _ := s.partnerConfigService.GetTradeFeeRate(ctx, seller.PartnerID)
	grossProceeds := tradeRecord.Price.Mul(decimal.NewFromUint64(tradeRecord.Quantity))
	fee := grossProceeds.Mul(feeRate).Round(6)
	netProceeds := grossProceeds.Sub(fee)

	callbacksToSend = append(callbacksToSend, &PendingCallback{
		PartnerID: sellerUser.PartnerID,
		UserID:    sellerUser.ID,
		EventType: queue.EventTypeTradeExecuted,
		Payload: queue.EventPayload{
			TradeID:      tradeRecord.ID,
			OrderID:      seller.ID,
			UID:          sellerUser.UID,
			OrderType:    "SELL",
			ActualAmount: netProceeds.String(),
			Fee:          fee.String(),
		},
	})

	return tradeRecord, callbacksToSend, nil
}

// PendingOrder 将订单设置成已完成，结算状态设置成待结算
func (s *orderExecutionService) PendingOrder(ctx context.Context, tx *gorm.DB, orderID uint64) error {
	order, err := s.orderRepo.FindOrderByIDForUpdate(ctx, tx, orderID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		// 订单可能已经被 SettleTrade 的并发事务归档了，这是正常现象
		s.logger.Warn("归档时订单已不存在，可能已被处理", zap.Uint64("orderId", orderID))
		return nil
	}
	if err != nil {
		return err
	}

	// 将订单状态设置为已完成，结算状态设置为待结算
	order.Status = entity.OrderStatusComplete
	order.SettlementStatus = entity.OrderSettlementStatusPending

	if err := s.orderRepo.UpdateInTransaction(ctx, tx, order); err != nil {
		return fmt.Errorf("更新订单状态失败: %w", err)
	}

	return nil
}
