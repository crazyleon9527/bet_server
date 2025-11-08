package processor

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/hashrace/bet-server/internal/service/queue"
	"github.com/redis/go-redis/v9"
	"go.uber.org/zap"
)

// OrderArchiveProcessorService 负责处理“订单归档”和“订单回调”队列
type OrderArchiveProcessorService interface {
	StartProcessing(ctx context.Context, consumerName string)
}

type orderArchiveProcessorService struct {
	logger      *zap.Logger
	redisClient redis.Cmdable
	httpClient  *http.Client
}

func NewOrderArchiveProcessorService(
	logger *zap.Logger,
	redisClient redis.Cmdable,
) OrderArchiveProcessorService {
	return &orderArchiveProcessorService{
		logger:      logger,
		redisClient: redisClient,
		httpClient:  &http.Client{Timeout: 15 * time.Second}, // 回调超时设为 15 秒
	}
}

// StartProcessing 启动一个阻塞式的循环来处理消息
func (s *orderArchiveProcessorService) StartProcessing(ctx context.Context, consumerName string) {
	s.logger.Info("starting callback processor", zap.String("consumerName", consumerName))

	// 确保Group存在
	err := s.redisClient.XGroupCreateMkStream(ctx, queue.OrderArchiveStreamKey, queue.OrderArchiveConsumerGroup, "0").Err()
	if err != nil && !errors.Is(err, redis.Nil) && err.Error() != "BUSYGROUP Consumer Group name already exists" {
		s.logger.Error("failed to ensure consumer group exists, worker will not start", zap.Error(err))
		return
	}

	// 启动一个 goroutine 处理初始延迟消息
	go s.processInitialDelay(ctx, consumerName)
	// 启动一个 goroutine 处理延迟重试消息
	go s.processDelayedRetries(ctx, consumerName)

	// 主循环只处理超时的 Pending 消息（用于恢复网络故障等情况）
	// 新消息的初始延迟由 processInitialDelay 处理，重试延迟由 processDelayedRetries 处理
	for {
		select {
		case <-ctx.Done():
			s.logger.Info("stopping callback processor", zap.String("consumerName", consumerName))
			return
		default:
			s.processPendingMessages(ctx, consumerName)
			// 短暂休眠，避免 CPU 占用过高
			time.Sleep(5 * time.Second)
		}
	}
}

// processInitialDelay 处理初始延迟到期的消息
func (s *orderArchiveProcessorService) processInitialDelay(ctx context.Context, consumerName string) {
	ticker := time.NewTicker(5 * time.Second) // 每5秒检查一次
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			now := time.Now().Unix()

			// 获取到期的初始延迟消息（score <= now）
			readyMessages, err := s.redisClient.ZRangeByScoreWithScores(ctx, queue.OrderArchiveInitialDelaySet, &redis.ZRangeBy{
				Min:    "0",
				Max:    fmt.Sprintf("%d", now),
				Offset: 0,
				Count:  10,
			}).Result()

			if err != nil {
				if !errors.Is(err, redis.Nil) {
					s.logger.Error("获取初始延迟消息失败", zap.Error(err))
				}
			}

			// 构建已到期的消息ID集合，用于快速查找
			readyMessageIDs := make(map[string]bool)
			for _, z := range readyMessages {
				messageID := z.Member.(string)
				readyMessageIDs[messageID] = true
			}

			// 读取新消息，只处理已到期的
			streams, err := s.redisClient.XReadGroup(ctx, &redis.XReadGroupArgs{
				Group:    queue.OrderArchiveConsumerGroup,
				Consumer: consumerName,
				Streams:  []string{queue.OrderArchiveStreamKey, ">"}, // ">" 表示只读新消息
				Count:    10,
				Block:    0, // 非阻塞，立即返回
			}).Result()

			if err != nil {
				if !errors.Is(err, redis.Nil) {
					s.logger.Error("读取新消息失败", zap.Error(err))
				}
				continue
			}

			// 处理已到期的消息
			for _, stream := range streams {
				for _, msg := range stream.Messages {
					if readyMessageIDs[msg.ID] {
						// 从初始延迟集合中移除
						s.redisClient.ZRem(ctx, queue.OrderArchiveInitialDelaySet, msg.ID)
						// 处理已到期的消息
						s.processMessage(ctx, &msg)
					}
					// 如果消息未到期，它会在 Pending 中等待，直到延迟到期
				}
			}
		}
	}
}

// processDelayedRetries 处理延迟重试的消息
func (s *orderArchiveProcessorService) processDelayedRetries(ctx context.Context, consumerName string) {
	ticker := time.NewTicker(5 * time.Second) // 每5秒检查一次
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			now := time.Now().Unix()

			// 获取到期的延迟重试消息（score <= now）
			readyMessages, err := s.redisClient.ZRangeByScoreWithScores(ctx, queue.OrderArchiveRetryDelaySet, &redis.ZRangeBy{
				Min:    "0",
				Max:    fmt.Sprintf("%d", now),
				Offset: 0,
				Count:  10,
			}).Result()

			if err != nil {
				if !errors.Is(err, redis.Nil) {
					s.logger.Error("获取延迟重试消息失败", zap.Error(err))
				}
				continue
			}

			for _, z := range readyMessages {
				messageID := z.Member.(string)

				// 从延迟集合中移除
				s.redisClient.ZRem(ctx, queue.OrderArchiveRetryDelaySet, messageID)

				// 使用 XClaim 来获取消息（因为消息应该在 Pending 中）
				// 如果消息不在 Pending 中，说明已经被 ACK 了，可以忽略
				claimed, err := s.redisClient.XClaim(ctx, &redis.XClaimArgs{
					Stream:   queue.OrderArchiveStreamKey,
					Group:    queue.OrderArchiveConsumerGroup,
					Consumer: consumerName,
					MinIdle:  0, // 不限制最小空闲时间，因为我们已经通过延迟集合控制了时间
					Messages: []string{messageID},
				}).Result()

				if err != nil {
					if !errors.Is(err, redis.Nil) {
						s.logger.Warn("Claim 延迟重试消息失败，消息可能已被处理", zap.String("messageId", messageID), zap.Error(err))
					}
					// 如果 Claim 失败（可能是消息已被 ACK），清理相关数据
					s.redisClient.ZRem(ctx, queue.OrderArchiveInitialDelaySet, messageID)
					s.redisClient.HDel(ctx, queue.OrderArchiveRetryCountHash, messageID)
					continue
				}

				// 处理 Claim 到的消息
				if len(claimed) > 0 {
					for _, msg := range claimed {
						s.processMessage(ctx, &msg)
					}
				}
			}
		}
	}
}

// processMessage 处理单条回调消息
func (s *orderArchiveProcessorService) processMessage(ctx context.Context, msg *redis.XMessage) {
	// 从 Hash 中获取重试次数（如果不存在则默认为 0）
	retryCount := 0
	retryCountStr, err := s.redisClient.HGet(ctx, queue.OrderArchiveRetryCountHash, msg.ID).Result()
	if err != nil && !errors.Is(err, redis.Nil) {
		s.logger.Warn("获取重试次数失败，使用默认值", zap.String("messageId", msg.ID), zap.Error(err))
		retryCount = 0
	} else if err == nil && retryCountStr != "" {
		// Hash 中存在，解析并使用
		if count, err := strconv.Atoi(retryCountStr); err == nil {
			retryCount = count
		} else {
			// 解析失败，使用默认值 0
			retryCount = 0
		}
	}
	url, _ := msg.Values["url"].(string)
	apiKey, _ := msg.Values["apiKey"].(string)
	orderStr, _ := msg.Values["order"].(string)
	logFields := []zap.Field{
		zap.String("messageId", msg.ID),
		zap.String("url", url),
		zap.Int("retryCount", retryCount),
	}

	if url == "" || apiKey == "" || orderStr == "" {
		s.logger.Error("无效的回调消息格式，消息将被 ACK 并丢弃", logFields...)
		s.ackMessage(ctx, msg.ID)
		return
	}

	// todo 2 MoveToHistory 、构造 requestData、通过S2S回调给partner
	// 订单未全部完成，需要返回退款金额 RefundAmount decimal.Decimal
	requestData := orderStr
	//
	//filledOrder, err := s.orderRepo.FindOpenOrderByIDForUpdate(ctx, tx, orderID)
	//if errors.Is(err, gorm.ErrRecordNotFound) {
	//	return nil
	//}
	//if err != nil {
	//	return err
	//}
	//avgPrice, err := s.tradeRepo.CalculateAvgFillPriceForOrder(ctx, tx, orderID)
	//if err != nil {
	//	return err
	//}
	//_, err = s.orderRepo.MoveToHistory(ctx, tx, *filledOrder, entity.OrderHistoryStatusCompleted, avgPrice)

	// 发送 HTTP POST 请求
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewBufferString(requestData))
	if err != nil {
		s.logger.Error("创建回调 HTTP 请求失败，消息将被 ACK 并丢弃", append(logFields, zap.Error(err))...)
		s.ackMessage(ctx, msg.ID) // 请求都创建失败，重试也没用
		return
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-API-KEY", apiKey)

	resp, err := s.httpClient.Do(req)
	if err != nil {
		// 网络错误或目标服务器超时 -> 安排延迟重试
		s.logger.Warn("S2S 回调请求失败，将安排延迟重试", append(logFields, zap.Error(err))...)
		s.handleRetry(ctx, msg, retryCount)
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode >= http.StatusOK && resp.StatusCode < http.StatusMultipleChoices {
		// 2xx 成功
		s.logger.Info("S2S 回调发送成功", logFields...)
		// 从初始延迟集合中移除（如果存在）
		s.redisClient.ZRem(ctx, queue.OrderArchiveInitialDelaySet, msg.ID)
		// 从延迟重试集合中移除（如果存在）
		s.redisClient.ZRem(ctx, queue.OrderArchiveRetryDelaySet, msg.ID)
		// 从重试次数 Hash 中移除
		s.redisClient.HDel(ctx, queue.OrderArchiveRetryCountHash, msg.ID)
		s.ackMessage(ctx, msg.ID)
	} else {
		// 非2xx状态码（包括4xx和5xx）-> 安排延迟重试
		s.logger.Warn("S2S 回调失败，将安排延迟重试", append(logFields, zap.Int("statusCode", resp.StatusCode))...)
		s.handleRetry(ctx, msg, retryCount)
	}
}

// handleRetry 处理重试逻辑
func (s *orderArchiveProcessorService) handleRetry(ctx context.Context, msg *redis.XMessage, currentRetryCount int) {
	newRetryCount := currentRetryCount + 1

	// 检查是否超过最大重试次数
	if newRetryCount > queue.OrderArchiveMaxRetries {
		s.logger.Warn("回调重试次数已达上限，消息将被 ACK 并丢弃",
			zap.String("messageId", msg.ID),
			zap.Int("retryCount", newRetryCount),
			zap.Int("maxRetries", queue.OrderArchiveMaxRetries))
		// 清理相关数据
		s.redisClient.ZRem(ctx, queue.OrderArchiveInitialDelaySet, msg.ID)
		s.redisClient.ZRem(ctx, queue.OrderArchiveRetryDelaySet, msg.ID)
		s.redisClient.HDel(ctx, queue.OrderArchiveRetryCountHash, msg.ID)
		s.ackMessage(ctx, msg.ID)
		return
	}

	// 更新重试次数到 Hash
	err := s.redisClient.HSet(ctx, queue.OrderArchiveRetryCountHash, msg.ID, fmt.Sprintf("%d", newRetryCount)).Err()
	if err != nil {
		s.logger.Error("更新重试次数失败", zap.String("messageId", msg.ID), zap.Error(err))
		return
	}

	// 安排延迟重试
	// 注意：这里使用 currentRetryCount 而不是 newRetryCount
	// 因为 getRetryDelay 的索引是从0开始的：delays[0] 是第1次重试的延迟，delays[1] 是第2次重试的延迟
	// currentRetryCount = 0 时，应该用 delays[0]（第1次重试的延迟）
	// currentRetryCount = 1 时，应该用 delays[1]（第2次重试的延迟）
	delay := s.getRetryDelay(currentRetryCount)
	nextRetryTime := time.Now().Add(delay).Unix()

	// 将消息 ID 添加到延迟重试的 Sorted Set 中，score 为下次重试的时间戳
	err = s.redisClient.ZAdd(ctx, queue.OrderArchiveRetryDelaySet, redis.Z{
		Score:  float64(nextRetryTime),
		Member: msg.ID,
	}).Err()

	if err != nil {
		s.logger.Error("安排延迟重试失败", zap.String("messageId", msg.ID), zap.Int("retryCount", currentRetryCount), zap.Error(err))
		return
	}

	s.logger.Info("已安排延迟重试", zap.String("messageId", msg.ID), zap.Int("retryCount", currentRetryCount), zap.Duration("delay", delay))

	// 不 ACK 消息，让它保持在 Pending 状态
	// 延迟重试会通过 processDelayedRetries 来处理
}

// processPendingMessages 处理超时的 Pending 消息
func (s *orderArchiveProcessorService) processPendingMessages(ctx context.Context, consumerName string) {
	// 获取 Pending 消息
	pendingInfo, err := s.redisClient.XPendingExt(ctx, &redis.XPendingExtArgs{
		Stream: queue.OrderArchiveStreamKey,
		Group:  queue.OrderArchiveConsumerGroup,
		Start:  "-",
		End:    "+",
		Count:  10,
	}).Result()

	if err != nil {
		if !errors.Is(err, redis.Nil) {
			s.logger.Error("获取 Pending 消息失败", zap.Error(err))
		}
		return
	}

	// 检查是否有超时的 Pending 消息需要处理
	for _, pending := range pendingInfo {
		// 检查空闲时间是否超过阈值
		if pending.Idle >= queue.OrderArchivePendingTimeout {
			// 使用 XClaim 将超时的消息重新分配给当前消费者
			claimed, err := s.redisClient.XClaim(ctx, &redis.XClaimArgs{
				Stream:   queue.OrderArchiveStreamKey,
				Group:    queue.OrderArchiveConsumerGroup,
				Consumer: consumerName,
				MinIdle:  queue.OrderArchivePendingTimeout,
				Messages: []string{pending.ID},
			}).Result()

			if err != nil {
				if !errors.Is(err, redis.Nil) {
					s.logger.Error("Claim Pending 消息失败", zap.String("messageId", pending.ID), zap.Error(err))
				}
				continue
			}

			// 处理 Claim 到的消息
			for _, msg := range claimed {
				s.processMessage(ctx, &msg)
			}
		}
	}
}

// ackMessage 确认消息已被处理
func (s *orderArchiveProcessorService) ackMessage(ctx context.Context, messageID string) {
	if err := s.redisClient.XAck(ctx, queue.OrderArchiveStreamKey, queue.OrderArchiveConsumerGroup, messageID).Err(); err != nil {
		s.logger.Error("failed to ack callback message", zap.String("messageId", messageID), zap.Error(err))
	}
}

// getRetryDelay 根据重试次数计算延迟时间
// 重试机制
// 重试触发：
//
//	如果回调没有收到商户的成功应答（例如返回了失败状态码、超时（5秒）未应答、网络错误等），回调付会认为通知失败。
//
// 重试策略：
//
//	回调会按照一个指数退避（Exponential Backoff）的策略进行重试。
//	这意味着初始间隔较短，后续间隔逐渐拉长，以给商户系统足够的时间恢复，同时避免过度占用网络资源。
//	重复发送回调通知，直到收到商户的成功应答，或达到最大发送次数。
//	最大重试次数：15次
//	重试间隔：15、15、30、180、600、1200、1800、1800、1800、3600、10800、10800、10800、21600、21600秒
//
// 幂等性要求：
//
//	由于重试机制，商户系统可能会多次收到同一笔交易的通知。因此，商户的业务处理逻辑必须具备 幂等性（即多次处理同一通知，结果应与处理一次相同），通常是检查订单状态来避免重复处理。
func (s *orderArchiveProcessorService) getRetryDelay(retryCount int) time.Duration {
	delays := []time.Duration{
		15 * time.Second,    // 第1次重试
		15 * time.Second,    // 第2次重试
		30 * time.Second,    // 第3次重试
		180 * time.Second,   // 第4次重试
		600 * time.Second,   // 第5次重试
		1200 * time.Second,  // 第6次重试
		1800 * time.Second,  // 第7次重试
		1800 * time.Second,  // 第8次重试
		1800 * time.Second,  // 第9次重试
		3600 * time.Second,  // 第10次重试
		10800 * time.Second, // 第11次重试
		10800 * time.Second, // 第12次重试
		10800 * time.Second, // 第13次重试
		21600 * time.Second, // 第14次重试
		21600 * time.Second, // 第15次重试
	}

	if retryCount < len(delays) {
		return delays[retryCount]
	}
	// 超过最大重试次数，返回最后一次的延迟时间
	return delays[len(delays)-1]
}
