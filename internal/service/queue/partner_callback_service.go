package queue

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/hashrace/bet-server/internal/dao"
	"github.com/hashrace/bet-server/internal/model/entity"
	"github.com/hashrace/bet-server/pkg/crypto"
	"github.com/hashrace/bet-server/pkg/logger"
	"go.uber.org/zap"
)

// CallbackEventType 定义了回调事件的类型
type CallbackEventType string

const (
	EventTypeTradeExecuted    CallbackEventType = "TRADE_EXECUTED"
	EventTypeOrderCanceled    CallbackEventType = "ORDER_CANCELED"
	EventTypeSettlementPayout CallbackEventType = "SETTLEMENT_PAYOUT"
)

// EventPayload 定义了所有事件类型的聚合 payload
type EventPayload struct {
	TradeID      uint64 `json:"tradeId,omitempty"`
	OrderID      uint64 `json:"orderId,omitempty"`
	UID          uint64 `json:"uid,omitempty"`
	OrderType    string `json:"orderType,omitempty"`
	ActualAmount string `json:"actualAmount,omitempty"`
	Fee          string `json:"fee,omitempty"`
	Reason       string `json:"reason,omitempty"`
	PayoutAmount string `json:"payoutAmount,omitempty"`
	RefID        uint64 `json:"refId,omitempty"`
	RefType      string `json:"refType,omitempty"`
}

// CallbackRequest 是发送给接入商的最终请求体结构
type CallbackRequest struct {
	EventID   string            `json:"eventId"`
	EventType CallbackEventType `json:"eventType"`
	Payload   string            `json:"payload"`
}

// PartnerCallbackService 定义了 S2S 回调服务的接口
type PartnerCallbackService interface {
	// SendEvent 异步发送事件回调
	SendEvent(ctx context.Context, partnerID, userID uint64, eventType CallbackEventType, payload EventPayload)
}

// partnerCallbackService 是接口的实现
type partnerCallbackService struct {
	logger            *zap.Logger
	partnerRepo       dao.PartnerRepository
	partnerAPIKeyRepo dao.PartnerAPIKeyRepository
	userRepo          dao.UserRepository
	httpClient        *http.Client
}

// NewPartnerCallbackService 的构造函数
func NewPartnerCallbackService(
	logger *zap.Logger,
	partnerRepo dao.PartnerRepository,
	partnerAPIKeyRepo dao.PartnerAPIKeyRepository,
	userRepo dao.UserRepository,
) PartnerCallbackService {
	return &partnerCallbackService{
		logger:            logger,
		partnerRepo:       partnerRepo,
		partnerAPIKeyRepo: partnerAPIKeyRepo,
		userRepo:          userRepo,
		httpClient:        &http.Client{Timeout: 15 * time.Second}, // 设置合理的超时
	}
}

// SendEvent 实现了异步发送事件回调的逻辑
func (s *partnerCallbackService) SendEvent(ctx context.Context, partnerID, userID uint64, eventType CallbackEventType, payload EventPayload) {

	go func() {
		// 创建一个新的后台 context，并从原始 context 继承 trace_id，以便于日志追踪
		bgCtx := context.Background()
		if traceID, ok := ctx.Value(logger.TraceIDKey).(string); ok {
			bgCtx = context.WithValue(bgCtx, logger.TraceIDKey, traceID)
		}

		// 1. 获取接入商信息，检查回调 URL 是否已配置
		partner, err := s.partnerRepo.FindByID(bgCtx, partnerID)
		if err != nil {
			logger.Error(bgCtx, "S2S回调失败：找不到接入商", zap.Uint64("partnerId", partnerID), zap.Error(err))
			return
		}

		if partner.EventCallbackURL == nil || *partner.EventCallbackURL == "" {
			logger.Info(bgCtx, "接入商未配置回调URL，跳过发送", zap.Uint64("partnerId", partnerID))
			return
		}

		// 2. 获取用户的 UID (如果 payload 中没有提供)
		if payload.UID == 0 {
			user, err := s.userRepo.FindByID(bgCtx, userID)
			if err != nil {
				logger.Error(bgCtx, "S2S回调失败：找不到用户", zap.Uint64("userId", userID), zap.Error(err))
				return
			}
			payload.UID = user.UID
		}

		// 3. 获取接入商的有效 API Key 和 Secret
		apiKeys, err := s.partnerAPIKeyRepo.FindAllByPartnerID(bgCtx, partnerID)
		var activeKey *entity.PartnerAPIKey
		for _, key := range apiKeys {
			if key.Status == entity.APIKeyStatusActive {
				activeKey = key
				break
			}
		}

		if activeKey == nil {
			logger.Error(bgCtx, "S2S回调失败：找不到有效的API凭证", zap.Uint64("partnerId", partnerID))
			return
		}

		// 4. 加密 Payload
		payloadBytes, err := json.Marshal(payload)
		if err != nil {
			logger.Error(bgCtx, "S2S回调失败：序列化Payload失败", zap.Error(err))
			return
		}
		encryptedPayload, err := crypto.EncryptWithAESGCM(payloadBytes, activeKey.APISecret) //
		if err != nil {
			logger.Error(bgCtx, "S2S回调失败：加密Payload失败", zap.Error(err))
			return
		}

		// 5. 构建最终请求体
		requestBody := CallbackRequest{
			EventID:   fmt.Sprintf("evt_%s", uuid.New().String()),
			EventType: eventType,
			Payload:   encryptedPayload,
		}
		requestBodyBytes, _ := json.Marshal(requestBody)

		// 6. 发送 HTTP POST 请求
		req, err := http.NewRequestWithContext(bgCtx, http.MethodPost, *partner.EventCallbackURL, bytes.NewBuffer(requestBodyBytes))
		if err != nil {
			logger.Error(bgCtx, "S2S回调失败：创建请求失败", zap.Error(err))
			return
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-API-KEY", activeKey.APIKey) // 与接入商约定一个认证头

		resp, err := s.httpClient.Do(req)
		if err != nil {
			logger.Error(bgCtx, "S2S回调请求错误", zap.String("url", *partner.EventCallbackURL), zap.Error(err))
			// 可在此处加入重试逻辑，例如推送到一个 Redis 延迟队列
			return
		}
		defer resp.Body.Close()

		if resp.StatusCode >= http.StatusOK && resp.StatusCode < http.StatusMultipleChoices {
			logger.Info(bgCtx, "S2S回调发送成功", zap.String("eventType", string(eventType)), zap.Uint64("partnerId", partnerID))
		} else {
			logger.Warn(bgCtx, "S2S回调发送成功，但远端服务器返回非2xx状态码",
				zap.String("eventType", string(eventType)),
				zap.Int("statusCode", resp.StatusCode),
				zap.String("url", *partner.EventCallbackURL),
			)
		}
	}()
}
