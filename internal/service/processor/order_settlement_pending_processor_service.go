package processor

import (
	"context"
	"errors"
	"fmt"
	"github.com/google/wire"
	core2 "github.com/hashrace/bet-server/internal/service/core"
	"github.com/hashrace/bet-server/internal/service/queue"
	"github.com/hashrace/bet-server/pkg/tx"
	"github.com/redis/go-redis/v9"
	"go.uber.org/zap"
	"gorm.io/gorm"
	"strconv"
	"time"
)

// OrderSettlementPendingProcessorServiceSet 用于 Google Wire 依赖注入
var OrderSettlementPendingProcessorServiceSet = wire.NewSet(NewOrderSettlementPendingProcessorService)

// OrderSettlementPendingProcessorService 负责处理结算队列
type OrderSettlementPendingProcessorService interface {
	StartProcessing(ctx context.Context, consumerName string)
}

type orderSettlementPendingProcessorService struct {
	logger           *zap.Logger
	redisClient      redis.Cmdable
	db               *gorm.DB
	txManager        *tx.Manager
	executionService core2.OrderExecutionService
}

// NewOrderSettlementPendingProcessorService 构造函数
func NewOrderSettlementPendingProcessorService(
	logger *zap.Logger,
	redisClient redis.Cmdable,
	db *gorm.DB,
	executionService core2.OrderExecutionService,
) OrderSettlementPendingProcessorService {
	return &orderSettlementPendingProcessorService{
		logger:           logger,
		redisClient:      redisClient,
		db:               db,
		executionService: executionService,
	}
}

// StartProcessing 启动一个阻塞式的循环来处理结算任务
func (s *orderSettlementPendingProcessorService) StartProcessing(ctx context.Context, consumerName string) {
	s.logger.Info("启动结算待处理处理器 (阶段 3: 结算)", zap.String("consumerName", consumerName))

	// 确保消费组存在 (消费 SettlementPendingStreamKey)
	err := s.redisClient.XGroupCreateMkStream(ctx, queue.SettlementPendingStreamKey, queue.SettlementPendingConsumerGroup, "0").Err()
	if err != nil && !errors.Is(err, redis.Nil) && err.Error() != "BUSYGROUP Consumer Group name already exists" {
		s.logger.Fatal("创建结算待处理消费组失败，工作进程无法启动", zap.Error(err))
		return
	}

	// 启动一个 goroutine 处理延迟到期的消息
	go s.processDelayedMessagesLoop(ctx, consumerName)
	for {
		select {
		case <-ctx.Done():
			s.logger.Info("停止结算待处理处理器", zap.String("consumerName", consumerName))
			return
		default:
			// 增加一个处理新消息的逻辑
			s.processNewMessages(ctx, consumerName)
			// 处理超时的 PENDING 消息 (用于故障恢复)
			s.processPendingMessages(ctx, consumerName)
			// 短暂休眠，避免 CPU 占用过高
			time.Sleep(2 * time.Second) // 2秒
		}
	}
}

// processMessage 处理单条结算消息
func (s *orderSettlementPendingProcessorService) processMessage(ctx context.Context, msg *redis.XMessage) {
	orderIDStr, exists := msg.Values["OrderID"].(string)
	if !exists {
		s.logger.Error("无效的结算消息格式，缺少 OrderID，消息将被 ACK 并丢弃",
			zap.String("messageId", msg.ID))
		s.ackMessage(ctx, msg.ID)
		return
	}
	orderID, err := strconv.ParseUint(orderIDStr, 10, 64)
	if err != nil {
		s.logger.Error("无效的 OrderID 格式，消息将被 ACK 并丢弃",
			zap.String("messageId", msg.ID), zap.String("orderIDStr", orderIDStr))
		s.ackMessage(ctx, msg.ID)
		return
	}

	logFields := []zap.Field{
		zap.String("messageId", msg.ID),
		zap.Uint64("orderId", orderID),
	}
	txErr := s.txManager.Execute(ctx, func(tx *gorm.DB) error {
		if err := s.executionService.PendingOrder(ctx, tx, orderID); err != nil {
			return fmt.Errorf("PendingOrder 失败: %w", err)
		}
		return nil
	})

	if txErr != nil {
		s.logger.Error("结算事务执行失败，将自动重试", append(logFields, zap.Error(txErr))...)
		return
	}

	s.redisClient.ZRem(ctx, queue.SettlementPendingInitialDelaySet, msg.ID)
	s.ackMessage(ctx, msg.ID)
	s.logger.Info("结算消息处理成功 (已标记为 PENDING)", logFields...)
}

// processDelayedMessagesLoop 在独立的 goroutine 中循环处理延迟到期的消息
func (s *orderSettlementPendingProcessorService) processDelayedMessagesLoop(ctx context.Context, consumerName string) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			for {
				hasMore := s.processDelayedMessages(ctx, consumerName)
				if !hasMore {
					break
				}
				time.Sleep(10 * time.Millisecond)
			}
		}
	}
}

// processNewMessages 处理新到来的消息
func (s *orderSettlementPendingProcessorService) processNewMessages(ctx context.Context, consumerName string) {
	streams, err := s.redisClient.XReadGroup(ctx, &redis.XReadGroupArgs{
		Group:    queue.SettlementPendingConsumerGroup,
		Consumer: consumerName,
		Streams:  []string{queue.SettlementPendingStreamKey, ">"}, // ">" 表示只读新消息
		Count:    10,
		Block:    time.Second, // 阻塞1秒
	}).Result()

	if err != nil {
		if !errors.Is(err, redis.Nil) && err.Error() != "redis: nil" {
			s.logger.Error("读取新消息失败", zap.Error(err))
		}
		return
	}

	for _, stream := range streams {
		for _, msg := range stream.Messages {
			// 检查是否已达到延迟时间
			score, err := s.redisClient.ZScore(ctx, queue.SettlementPendingInitialDelaySet, msg.ID).Result()
			if err != nil || score > float64(time.Now().Unix()) {
				// 尚未到期，或 ZSet 中已无记录（可能被 processDelayedMessages 抢先处理），跳过
				continue
			}

			// 确认到期，从 ZSet 移除并处理
			s.redisClient.ZRem(ctx, queue.SettlementPendingInitialDelaySet, msg.ID)
			s.processMessage(ctx, &msg)
		}
	}
}

// processDelayedMessages 处理延迟到期的消息，返回是否处理了消息
func (s *orderSettlementPendingProcessorService) processDelayedMessages(ctx context.Context, consumerName string) bool {
	now := time.Now().Unix()
	readyMessages, err := s.redisClient.ZRangeByScoreWithScores(ctx, queue.SettlementPendingInitialDelaySet, &redis.ZRangeBy{
		Min:    "0",
		Max:    fmt.Sprintf("%d", now),
		Offset: 0,
		Count:  10,
	}).Result()

	if err != nil {
		if !errors.Is(err, redis.Nil) {
			s.logger.Error("获取延迟消息失败", zap.Error(err))
		}
		return false
	}

	if len(readyMessages) == 0 {
		return false
	}

	messageIDs := make([]string, 0, len(readyMessages))
	for _, z := range readyMessages {
		messageIDs = append(messageIDs, z.Member.(string))
	}

	claimedMessages, err := s.redisClient.XClaim(ctx, &redis.XClaimArgs{
		Stream:   queue.SettlementPendingStreamKey,
		Group:    queue.SettlementPendingConsumerGroup,
		Consumer: consumerName,
		MinIdle:  0,
		Messages: messageIDs,
	}).Result()

	if err != nil {
		if !errors.Is(err, redis.Nil) {
			s.logger.Error("Claim 延迟消息失败", zap.Strings("messageIds", messageIDs), zap.Error(err))
		}
		return false
	}

	processed := false
	for _, msg := range claimedMessages {
		s.redisClient.ZRem(ctx, queue.SettlementPendingInitialDelaySet, msg.ID)
		s.processMessage(ctx, &msg)
		processed = true
	}
	return processed
}

// processPendingMessages 处理超时的 Pending 消息，返回是否处理了消息
func (s *orderSettlementPendingProcessorService) processPendingMessages(ctx context.Context, consumerName string) bool {
	pendingInfo, err := s.redisClient.XPendingExt(ctx, &redis.XPendingExtArgs{
		Stream: queue.SettlementPendingStreamKey,
		Group:  queue.SettlementPendingConsumerGroup,
		Start:  "-",
		End:    "+",
		Count:  10,
	}).Result()

	if err != nil {
		if !errors.Is(err, redis.Nil) {
			s.logger.Error("获取 Pending 消息失败", zap.Error(err))
		}
		return false
	}

	if len(pendingInfo) == 0 {
		return false
	}

	pendingTimeout := 60 * time.Second
	processed := false
	for _, pending := range pendingInfo {
		if pending.Idle >= pendingTimeout {
			claimed, err := s.redisClient.XClaim(ctx, &redis.XClaimArgs{
				Stream:   queue.SettlementPendingStreamKey,
				Group:    queue.SettlementPendingConsumerGroup,
				Consumer: consumerName,
				MinIdle:  pendingTimeout,
				Messages: []string{pending.ID},
			}).Result()

			if err != nil {
				if !errors.Is(err, redis.Nil) {
					s.logger.Error("Claim Pending 消息失败", zap.String("messageId", pending.ID), zap.Error(err))
				}
				continue
			}
			for _, msg := range claimed {
				s.logger.Warn("正在处理一个超时的 Pending 消息", zap.String("messageId", msg.ID), zap.Duration("idleTime", pending.Idle))
				s.processMessage(ctx, &msg)
				processed = true
			}
		}
	}
	return processed
}

// ackMessage 确认消息已被处理
func (s *orderSettlementPendingProcessorService) ackMessage(ctx context.Context, messageID string) {
	if err := s.redisClient.XAck(ctx, queue.SettlementPendingStreamKey, queue.SettlementPendingConsumerGroup, messageID).Err(); err != nil {
		s.logger.Error("ACK 结算消息失败", zap.String("messageId", messageID), zap.Error(err))
	}
}
