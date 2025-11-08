package processor

import (
	"context"
	"errors"
	"fmt"
	"github.com/google/wire"
	"github.com/hashrace/bet-server/internal/dao"
	"github.com/hashrace/bet-server/internal/model/entity"
	core2 "github.com/hashrace/bet-server/internal/service/core"
	"github.com/hashrace/bet-server/internal/service/queue"
	"github.com/hashrace/bet-server/pkg/tx"
	"github.com/redis/go-redis/v9"
	"github.com/shopspring/decimal"
	"go.uber.org/zap"
	"gorm.io/gorm"
	"time"
)

// OrderSettlementProcessorServiceSet 用于 Google Wire 依赖注入
var OrderSettlementProcessorServiceSet = wire.NewSet(NewOrderSettlementProcessorService)

// OrderSettlementProcessorService 负责处理结算队列
type OrderSettlementProcessorService interface {
	StartProcessing(ctx context.Context, consumerName string)
}

type orderSettlementProcessorService struct {
	logger               *zap.Logger
	redisClient          redis.Cmdable
	db                   *gorm.DB
	txManager            *tx.Manager
	executionService     core2.OrderExecutionService
	callbackQueueService queue.CallbackQueueService // 用于发送 S2S 回调
	orderRepo            dao.OrderRepository
	orderHistoryRepo     dao.OrderHistoryRepository
	tradeRepo            dao.TradeRepository
	partnerRepo          dao.PartnerRepository
	partnerAPIKeyRepo    dao.PartnerAPIKeyRepository
}

// NewOrderSettlementProcessorService 构造函数
func NewOrderSettlementProcessorService(
	logger *zap.Logger,
	redisClient redis.Cmdable,
	db *gorm.DB,
	txManager *tx.Manager,
	executionService core2.OrderExecutionService,
	callbackQueueService queue.CallbackQueueService,
	orderRepo dao.OrderRepository,
	orderHistoryRepo dao.OrderHistoryRepository,
	tradeRepo dao.TradeRepository,
	partnerRepo dao.PartnerRepository,
	partnerAPIKeyRepo dao.PartnerAPIKeyRepository,
) OrderSettlementProcessorService {
	return &orderSettlementProcessorService{
		logger:               logger,
		redisClient:          redisClient,
		db:                   db,
		txManager:            txManager,
		executionService:     executionService,
		callbackQueueService: callbackQueueService,
		orderRepo:            orderRepo,
		orderHistoryRepo:     orderHistoryRepo,
		tradeRepo:            tradeRepo,
		partnerRepo:          partnerRepo,
		partnerAPIKeyRepo:    partnerAPIKeyRepo,
	}
}

// --- 订单结算与回调的完整生命周期 ---
//
// 这是一个多阶段、高可用的异步流程，用于将已完成的订单归档、结算，并向接入商发送 S2S 回调。
// 整个流程横跨 4 个核心服务和 2 个 Redis Stream 队列，以实现高度解耦和可靠的重试。
//
// --------------------------------------------------------------------------------------
// 阶段 1: 订单完成 (撮合引擎 -> 队列 1)
// --------------------------------------------------------------------------------------
// * 触发点: 订单在撮合引擎中完成 (e.g., 完全成交 `OrderCompleteEvent`)。
// * 服务:   [order_execution_service.go]
// * 函数:   `ProcessEngineEvents()` -> `callbackToPartner()`
// * 动作:   调用 `s.settlementPendingQueueService.EnqueueSettlement()`
// * 结果:
//  1. 消息 (OrderID) 写入 Redis Stream: [stream:settlement]
//  2. 任务被设置 5 分钟延迟 (写入 Redis ZSet: `SettlementPendingInitialDelaySet`)
//
// --------------------------------------------------------------------------------------
// 阶段 2: 标记为“待结算” (队列 1 -> 数据库)
// --------------------------------------------------------------------------------------
// * 触发点: 阶段 1 的 5 分钟延迟到期。
// * 服务:   [order_settlement_pending_processor_service.go]
// * 函数:   `processDelayedMessagesLoop()` -> `processMessage()`
// * 动作:   (事务内) 调用 `s.executionService.PendingOrder()`
// * 结果:
//  1. 数据库 `orders` 表中的订单被原子性更新:
//     - `status` = 'COMPLETE'
//     - `settlement_status` = 'PENDING'
//  2. 消息从 [stream:settlement] (队列 1) 中被 ACK 并移除
//
// --------------------------------------------------------------------------------------
// 阶段 3: 批量归档 (数据库 -> 队列 2)
// --------------------------------------------------------------------------------------
//
//	<<<<<  StartProcessing 正位于此服务的入口  >>>>>
//
// * 触发点: 此服务 (`order_settlement_processor_service.go`) 的定时器触发 (e.g., 每 30 秒)。
// * 服务:   [order_settlement_processor_service.go]
// * 函数:   `StartProcessing()` -> `startArchiveBatchLoop()` -> `ArchivePendingOrdersBatch()`
// * 动作:
//  1. 批量查询 DB (找出 `settlement_status = 'PENDING'` 的订单)。
//  2. (循环中) `archiveSingleOrder()`:
//     - (事务内) 调用 `s.orderRepo.MoveToHistory()`。
//     - 原子性地将订单从 `orders` (热表) 移至 `order_history` (冷表)。
//  3. `enqueueS2SCallback()`:
//     - 查询 Partner 的 URL 和 APIKey。
//     - 调用 `s.callbackQueueService.EnqueueCallback()`。
//
// * 结果:
//  1. 消息 (URL, APIKey, OrderHistory JSON) 写入 Redis Stream: [archive:notify:stream] (队列 2)
//  2. 任务被设置 5 分钟延迟 (写入 Redis ZSet: `OrderArchiveInitialDelaySet`)
//
// --------------------------------------------------------------------------------------
// 阶段 4: S2S 回调 (队列 2 -> 接入商)
// --------------------------------------------------------------------------------------
// * 触发点: 阶段 3 的 5 分钟延迟到期。
// * 服务:   [order_archive_processor_service.go]
// * 函数:   `processInitialDelay()` (或 `processDelayedRetries()`) -> `processMessage()`
// * 动作:
//  1. 解析消息，获取 `URL`, `APIKey`, `History` JSON。
//  2. 构造 S2S 回调的 `requestData`。
//  3. `s.httpClient.Do()`: 向接入商的 `URL` 发送 HTTP POST 回调。
//
// * 结果:
//   - 成功 (HTTP 2xx): 消息从 [archive:notify:stream] (队列 2) 中被 ACK 并移除。
//   - 失败 (非 2xx/超时): `handleRetry()` 将消息加入重试 ZSet (`OrderArchiveRetryDelaySet`)，
//     系统将按 (15s, 30s, 180s...) 的策略自动重试。
//
// --- 订单结算与回调的完整生命周期 ---
//
// StartProcessing 启动一个阻塞式的循环来处理结算任务
func (s *orderSettlementProcessorService) StartProcessing(ctx context.Context, consumerName string) {

	// 批量查询数据库，查询所有待结算的订单并结算。
	s.logger.Info("启动批量订单归档处理器", zap.String("consumerName", consumerName))
	s.startArchiveBatchLoop(ctx)
}

// startArchiveBatchLoop 启动一个循环来定期执行批量归档任务
func (s *orderSettlementProcessorService) startArchiveBatchLoop(ctx context.Context) {
	s.logger.Info("启动待处理订单归档器")

	// 定时器，每 30 秒执行一次归档检查
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			s.logger.Info("停止待处理订单归档器")
			return
		case <-ticker.C:
			s.ArchivePendingOrdersBatch(ctx)
		}
	}
}

// ArchivePendingOrdersBatch 批量查询数据库，查询所有待结算的订单并结算
func (s *orderSettlementProcessorService) ArchivePendingOrdersBatch(ctx context.Context) {
	log := s.logger.With(zap.String("task", "ArchivePendingOrdersBatch"))
	log.Debug("正在批量查询 PENDING 状态的订单...")

	var ordersToArchive []*entity.Order
	// 查询状态为 PENDING (已标记) 和 Complete (已完成) 的订单
	err := s.db.WithContext(ctx).
		Model(&entity.Order{}).
		Where("settlement_status = ? AND status = ?", entity.OrderSettlementStatusPending, entity.OrderStatusComplete).
		Limit(100). // 每次最多处理 100 条
		Find(&ordersToArchive).Error

	if err != nil {
		log.Error("查询待处理订单失败", zap.Error(err))
		return
	}

	if len(ordersToArchive) == 0 {
		log.Debug("没有需要归档的待处理订单")
		return
	}

	log.Info("发现需要归档的待处理订单", zap.Int("count", len(ordersToArchive)))
	successCount := 0
	for _, order := range ordersToArchive {
		// 逐条归档
		lockedOrder, historyOrder, err := s.archiveSingleOrder(ctx, order)

		if err != nil {
			log.Error("归档单个待处理订单失败，将在下个周期重试",
				zap.Uint64("orderId", order.ID),
				zap.Error(err))
		} else if lockedOrder != nil && historyOrder != nil {
			// 归档成功，推送到S2S回调队列
			successCount++
			s.enqueueS2SCallback(ctx, lockedOrder, historyOrder)
		}
	}
	log.Info("批量归档完成", zap.Int("successCount", successCount), zap.Int("failCount", len(ordersToArchive)-successCount))
}

// archiveSingleOrder 实现单一的订单结算，并返回归档的数据用于回调
func (s *orderSettlementProcessorService) archiveSingleOrder(ctx context.Context, order *entity.Order) (*entity.Order, *entity.OrderHistory, error) {
	var historyOrder *entity.OrderHistory
	var lockedOrder *entity.Order

	txErr := s.txManager.Execute(ctx, func(tx *gorm.DB) error {
		var err error
		// 1. 锁定订单
		lockedOrder, err = s.orderRepo.FindOrderByIDForUpdate(ctx, tx, order.ID)
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				s.logger.Warn("archiveSingleOrder: 订单未找到，可能已被处理", zap.Uint64("orderId", order.ID))
				return nil // 订单没了，返回 nil 停止处理
			}
			return fmt.Errorf("archiveSingleOrder: 锁定订单失败: %w", err)
		}

		// 2. 状态校验
		if lockedOrder.SettlementStatus != entity.OrderSettlementStatusPending || lockedOrder.Status != entity.OrderStatusComplete {
			s.logger.Warn("archiveSingleOrder: 订单状态不匹配，跳过",
				zap.Uint64("lockedOrder", lockedOrder.ID),
				zap.String("status", string(lockedOrder.Status)),
				zap.String("settlementStatus", string(lockedOrder.SettlementStatus)))
			return nil // 状态不对，返回 nil 停止处理
		}

		// 检查订单是否有未成交的部分，如果有，则解冻剩余的资产
		if lockedOrder.UnfilledQuantity > 0 {
			s.logger.Info("订单未完全成交，解冻剩余资产",
				zap.Uint64("orderId", lockedOrder.ID),
				zap.Uint64("unfilledQty", lockedOrder.UnfilledQuantity),
				zap.String("side", string(lockedOrder.OrderSide)))

			// 调用 executionService 来处理资产解冻（资金或持仓）
			if err := s.executionService.UnfreezeAssetsForOrder(ctx, tx, lockedOrder); err != nil {
				// 解冻失败，回滚整个事务
				return fmt.Errorf("archiveSingleOrder: 解冻剩余资产失败: %w", err)
			}
		}

		// 3. 计算平均成交价
		avgFillPrice, err := s.tradeRepo.CalculateAvgFillPriceForOrder(ctx, tx, lockedOrder.ID)
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				// 订单没有成交记录（例如一个市价单完全没成交就被归档）
				avgFillPrice = decimal.Zero
			} else {
				return fmt.Errorf("archiveSingleOrder: 计算平均成交价失败: %w", err)
			}
		}

		// 4. 确定最终状态
		finalStatus := entity.OrderHistoryStatusCompleted
		if lockedOrder.FilledQuantity < lockedOrder.TotalQuantity {
			finalStatus = entity.OrderHistoryStatusPartiallyFilledAndCanceled
		}

		// 5. 移动到历史表 (原子操作：创建 history, 删除 order)
		historyOrder, err = s.orderRepo.MoveToHistory(ctx, tx, *lockedOrder, finalStatus, avgFillPrice)
		if err != nil {
			return fmt.Errorf("archiveSingleOrder: 移动订单到历史表失败: %w", err)
		}

		s.logger.Info("已归档待处理订单", zap.Uint64("orderId", lockedOrder.ID))
		return nil
	})

	if txErr != nil {
		return nil, nil, txErr
	}

	// 返回归档前的订单信息和归档后的历史信息
	return lockedOrder, historyOrder, nil
}

// enqueueS2SCallback 添加一个订单的回调任务
func (s *orderSettlementProcessorService) enqueueS2SCallback(ctx context.Context, order *entity.Order, history *entity.OrderHistory) {
	log := s.logger.With(zap.Uint64("orderId", order.ID))

	// 1. 查找接入商信息
	partner, err := s.partnerRepo.FindByID(ctx, order.PartnerID)
	if err != nil {
		log.Error("归档成功，但发送回调失败：无法找到接入商", zap.Error(err))
		return
	}
	if partner.EventCallbackURL == nil || *partner.EventCallbackURL == "" {
		log.Info("接入商未配置回调URL，跳过发送")
		return
	}

	// 2. 查找有效的 API Key
	apiKeys, err := s.partnerAPIKeyRepo.FindAllByPartnerID(ctx, order.PartnerID)
	var activeKey *entity.PartnerAPIKey
	for _, key := range apiKeys {
		if key.Status == entity.APIKeyStatusActive {
			activeKey = key
			break
		}
	}
	if activeKey == nil {
		log.Error("归档成功，但发送回调失败：找不到有效的API凭证")
		return
	}

	// 3. 构建消息
	msg := &queue.OrderArchiveMessage{
		URL:     *partner.EventCallbackURL,
		APIKey:  activeKey.APIKey,
		History: history, // 传入归档后的历史订单
	}

	// 4. 入队 (推送到 archive:notify:stream)
	if _, err = s.callbackQueueService.EnqueueCallback(ctx, msg); err != nil {
		log.Error("归档成功，但S2S回调入队失败", zap.Error(err))
	}
}
