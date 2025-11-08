package queue

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/google/wire"
	"github.com/redis/go-redis/v9"
	"go.uber.org/zap"
)

// OrderSettlementPendingQueueServiceSet 用于 Google Wire 依赖注入
var OrderSettlementPendingQueueServiceSet = wire.NewSet(NewOrderSettlementPendingQueueService)

const (
	SettlementPendingStreamKey     = "settlement:pending:stream"
	SettlementPendingConsumerGroup = "settlement:pending:group:processors"
	// SettlementPendingInitialDelaySet - 初始延迟队列（Redis Sorted Set，score 为首次执行时间戳）
	SettlementPendingInitialDelaySet = "settlement:pending:initial_delay"
	// SettlementPendingInitialDelay - 首次执行延迟时间，5分钟
	SettlementPendingInitialDelay = 5 * time.Minute
)

// SettlementPendingMessage 是推送到结算流的消息体
type SettlementPendingMessage struct {
	OrderID uint64 `json:"orderId"`
}

// OrderSettlementPendingQueueService 定义了结算队列的接口
type OrderSettlementPendingQueueService interface {
	EnqueueSettlement(ctx context.Context, msg *SettlementPendingMessage) (string, error)
}

// orderSettlementPendingQueueService 将订单标记为待结算的服务
type orderSettlementPendingQueueService struct {
	redisClient redis.Cmdable
	logger      *zap.Logger
}

// NewOrderSettlementPendingQueueService 构造函数
func NewOrderSettlementPendingQueueService(redisClient redis.Cmdable, logger *zap.Logger) OrderSettlementPendingQueueService {
	// 启动时自动创建 Consumer Group
	go func() {
		ctx := context.Background()
		err := redisClient.XGroupCreateMkStream(ctx, SettlementPendingStreamKey, SettlementPendingConsumerGroup, "0").Err()
		if err != nil && !errors.Is(err, redis.Nil) && err.Error() != "BUSYGROUP Consumer Group name already exists" {
			logger.Fatal("无法创建 Settlement Pending consumer group", zap.Error(err))
		} else {
			logger.Info("Settlement Pending consumer group 准备就绪")
		}
	}()
	return &orderSettlementPendingQueueService{redisClient: redisClient, logger: logger}
}

// EnqueueSettlement 将结算任务推入 Redis Stream
func (s *orderSettlementPendingQueueService) EnqueueSettlement(ctx context.Context, msg *SettlementPendingMessage) (string, error) {
	values := map[string]interface{}{
		"OrderID": msg.OrderID,
	}

	streamID, err := s.redisClient.XAdd(ctx, &redis.XAddArgs{
		Stream: SettlementPendingStreamKey,
		Values: values,
	}).Result()

	if err != nil {
		s.logger.Error("订单待结算任务入队失败", zap.String("stream", SettlementPendingStreamKey), zap.Error(err))
		return "", err
	}

	// 设置初始延迟：将消息ID加入初始延迟队列，延迟时间为 SettlementPendingInitialDelay（5分钟）
	nextExecuteTime := time.Now().Add(SettlementPendingInitialDelay).Unix()
	err = s.redisClient.ZAdd(ctx, SettlementPendingInitialDelaySet, redis.Z{
		Score:  float64(nextExecuteTime),
		Member: streamID,
	}).Err()

	if err != nil {
		s.logger.Error("设置初始延迟失败", zap.String("streamId", streamID), zap.Error(err))
		// 即使延迟设置失败，消息已经入队，继续返回
	} else {
		s.logger.Debug("订单待结算任务已设置初始延迟", zap.String("streamId", streamID), zap.Duration("delay", SettlementPendingInitialDelay))
	}

	s.logger.Debug("订单待结算任务成功入队", zap.String("streamId", streamID), zap.String("OrderID", strconv.FormatUint(msg.OrderID, 10)))
	return streamID, nil
}
