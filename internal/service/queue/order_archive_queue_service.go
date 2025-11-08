package queue

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/wire"
	"github.com/hashrace/bet-server/internal/model/entity"
	"github.com/redis/go-redis/v9"
	"go.uber.org/zap"
)

var OrderArchiveQueueServiceSet = wire.NewSet(NewOrderArchiveQueueService)

const (
	// archive:notify:stream - 回调通知消息流（Redis Stream）
	OrderArchiveStreamKey = "archive:notify:stream"
	// archive:notify:group - 回调通知消费者组名称
	OrderArchiveConsumerGroup = "archive:notify:group"
	// archive:initial:delay - 初始延迟队列（Redis Sorted Set，score 为首次执行时间戳）
	OrderArchiveInitialDelaySet = "archive:initial:delay"
	// archive:retry:delay - 延迟重试队列（Redis Sorted Set，score 为下次重试时间戳）
	OrderArchiveRetryDelaySet = "archive:retry:delay"
	// archive:retry:count - 重试次数存储（Redis Hash，key 为消息ID，value 为重试次数）
	OrderArchiveRetryCountHash = "archive:retry:count"
	OrderArchiveMaxRetries     = 15               // 最大重试次数
	OrderArchivePendingTimeout = 60 * time.Second // Pending 消息超时时间
	OrderArchiveInitialDelay   = 5 * time.Minute  // 首次执行延迟时间，为了等待所有engine event都执行完成
)

// OrderArchiveMessage 是推送到回调流的消息体
type OrderArchiveMessage struct {
	URL     string               `json:"url"`
	APIKey  string               `json:"apiKey"`
	History *entity.OrderHistory `json:"history"`
}

type CallbackQueueService interface {
	EnqueueCallback(ctx context.Context, msg *OrderArchiveMessage) (string, error)
}

type OrderArchiveQueueService struct {
	redisClient redis.Cmdable
	logger      *zap.Logger
}

func NewOrderArchiveQueueService(redisClient redis.Cmdable, logger *zap.Logger) CallbackQueueService {
	// 启动时自动创建 Consumer Group
	go func() {
		ctx := context.Background()
		err := redisClient.XGroupCreateMkStream(ctx, OrderArchiveStreamKey, OrderArchiveConsumerGroup, "0").Err()
		if err != nil && err.Error() != "BUSYGROUP Order Archive Consumer Group name already exists" {
			logger.Fatal("无法创建 Order Archive Consumer Group", zap.Error(err))
		} else {
			logger.Info("Order Archive Consumer Group 准备就绪")
		}
	}()
	return &OrderArchiveQueueService{redisClient: redisClient, logger: logger}
}

// EnqueueCallback 订单已结算后，将订单信息推入队列
func (s *OrderArchiveQueueService) EnqueueCallback(ctx context.Context, msg *OrderArchiveMessage) (string, error) {
	historyBytes, err := json.Marshal(msg.History)
	if err != nil {
		s.logger.Error("序列化 OrderHistory 失败", zap.Error(err))
		return "", err
	}

	// 将 OrderArchiveMessage 序列化为 map[string]interface{} 以便 XAdd
	values := map[string]interface{}{
		"url":     msg.URL,
		"apiKey":  msg.APIKey,
		"history": string(historyBytes),
	}

	streamID, err := s.redisClient.XAdd(ctx, &redis.XAddArgs{
		Stream: OrderArchiveStreamKey,
		Values: values,
	}).Result()

	if err != nil {
		s.logger.Error("回调入队失败", zap.Error(err))
		return "", err
	}

	// 设置第0次执行延迟：将消息ID加入初始延迟队列，延迟时间为 OrderArchiveInitialDelay
	nextExecuteTime := time.Now().Add(OrderArchiveInitialDelay).Unix()
	err = s.redisClient.ZAdd(ctx, OrderArchiveInitialDelaySet, redis.Z{
		Score:  float64(nextExecuteTime),
		Member: streamID,
	}).Err()

	if err != nil {
		s.logger.Error("设置初始延迟失败", zap.String("streamId", streamID), zap.Error(err))
		// 即使延迟设置失败，消息已经入队，继续返回
	} else {
		s.logger.Info("订单归档和回调任务已设置初始延迟", zap.String("streamId", streamID), zap.Duration("delay", OrderArchiveInitialDelay))
	}

	s.logger.Info("订单归档和回调任务成功入队", zap.String("streamId", streamID))
	return streamID, nil
}
