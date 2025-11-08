package s2s

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/hashrace/bet-server/internal/dao"
	"github.com/hashrace/bet-server/internal/service/core"
	"github.com/hashrace/bet-server/pkg/crypto"
	"github.com/redis/go-redis/v9"
	"github.com/shopspring/decimal"
	"go.uber.org/zap"
)

// PartnerSplitSharesDataRequest 定义了 S2S 拆分请求的加密数据结构
type PartnerSplitSharesDataRequest struct {
	Uid       uint64 `json:"uid"`
	TopicID   uint64 `json:"topicId"`
	Quantity  string `json:"quantity"` // 拆分数量
	RequestID string `json:"requestId"`
	Timestamp int64  `json:"timestamp"`
	Nonce     string `json:"nonce"`
}

// PartnerSplitSharesDataResponse 定义了 S2S 拆分响应的加密数据结构
type PartnerSplitSharesDataResponse struct {
	Success      bool   `json:"success"`
	ShareEventID uint64 `json:"shareEventId"`
	Quantity     uint64 `json:"quantity"`
	Message      string `json:"message"`
}

// PartnerMergeSharesDataRequest 定义了 S2S 合并请求的加密数据结构
type PartnerMergeSharesDataRequest struct {
	Uid       uint64 `json:"uid"`
	TopicID   uint64 `json:"topicId"`
	Quantity  string `json:"quantity"` // 合并数量
	RequestID string `json:"requestId"`
	Timestamp int64  `json:"timestamp"`
	Nonce     string `json:"nonce"`
}

// PartnerMergeSharesDataResponse 定义了 S2S 合并响应的加密数据结构
type PartnerMergeSharesDataResponse struct {
	Success      bool   `json:"success"`
	ShareEventID uint64 `json:"shareEventId"`
	Quantity     uint64 `json:"quantity"`
	Amount       string `json:"amount"` // 返还的金额
	Message      string `json:"message"`
}

// PartnerShareService 定义了 S2S 份额操作的接口
type PartnerShareService interface {
	SplitShares(ctx context.Context, req *S2SRequest) (*S2SResponse, error)
	MergeShares(ctx context.Context, req *S2SRequest) (*S2SResponse, error)
}

type partnerShareService struct {
	S2SBaseService
	userShareActionService core.UserShareActionService
	userShareMergeService  core.UserShareMergeService
}

func NewPartnerShareService(
	logger *zap.Logger,
	redis redis.Cmdable,
	apiKeyRepo dao.PartnerAPIKeyRepository,
	userService core.UserService,
	userShareActionService core.UserShareActionService,
	userShareMergeService core.UserShareMergeService,
) PartnerShareService {
	return &partnerShareService{
		S2SBaseService:         NewS2SBaseService(logger, redis, apiKeyRepo, userService),
		userShareActionService: userShareActionService,
		userShareMergeService:  userShareMergeService,
	}
}

// SplitShares S2S 拆分接口
func (s *partnerShareService) SplitShares(ctx context.Context, req *S2SRequest) (*S2SResponse, error) {
	var dataReq PartnerSplitSharesDataRequest
	user, apiKey, err := s.ProcessS2SRequest(ctx, req, &dataReq)
	if err != nil {
		return nil, err
	}

	log := s.logger.With(zap.Uint64("userId", user.ID), zap.String("requestId", dataReq.RequestID))

	// 校验和转换 Quantity
	quantityDecimal, err := decimal.NewFromString(dataReq.Quantity)
	if err != nil || quantityDecimal.IsNegative() || quantityDecimal.IsZero() || !quantityDecimal.IsInteger() {
		return nil, errors.New("数量格式无效，必须是大于 0 的整数")
	}

	quantity := uint64(quantityDecimal.IntPart())
	event, err := s.userShareActionService.SplitShares(ctx, user.ID, dataReq.TopicID, quantity, dataReq.RequestID)
	if err != nil {
		log.Error("S2S 拆分失败", zap.Error(err))
		return nil, err
	}

	// 准备并加密响应
	respData := PartnerSplitSharesDataResponse{
		Success:      true,
		ShareEventID: event.ID,
		Quantity:     event.Quantity,
		Message:      "拆分成功",
	}
	respPlaintext, _ := json.Marshal(respData)
	encryptedResp, err := crypto.EncryptWithAESGCM(respPlaintext, apiKey.APISecret)
	if err != nil {
		log.Error("S2S 拆分响应加密失败", zap.Error(err))
		return nil, errors.New("准备安全响应失败")
	}

	return &S2SResponse{EncryptedData: encryptedResp}, nil
}

// MergeShares S2S 合并接口
func (s *partnerShareService) MergeShares(ctx context.Context, req *S2SRequest) (*S2SResponse, error) {
	var dataReq PartnerMergeSharesDataRequest
	user, apiKey, err := s.ProcessS2SRequest(ctx, req, &dataReq)
	if err != nil {
		return nil, err
	}

	log := s.logger.With(zap.Uint64("userId", user.ID), zap.String("requestId", dataReq.RequestID))

	// 校验和转换 Quantity
	quantityDecimal, err := decimal.NewFromString(dataReq.Quantity)
	if err != nil || quantityDecimal.IsNegative() || quantityDecimal.IsZero() || !quantityDecimal.IsInteger() {
		return nil, errors.New("数量格式无效，必须是大于 0 的整数")
	}

	quantity := uint64(quantityDecimal.IntPart())
	event, err := s.userShareMergeService.MergeShares(ctx, user.ID, dataReq.TopicID, quantity, dataReq.RequestID)
	if err != nil {
		log.Error("S2S 合并失败", zap.Error(err))
		return nil, err
	}

	// 准备并加密响应
	respData := PartnerMergeSharesDataResponse{
		Success:      true,
		ShareEventID: event.ID,
		Quantity:     event.Quantity,
		Amount:       event.AmountReturned.String(),
		Message:      "合并成功",
	}
	respPlaintext, _ := json.Marshal(respData)
	encryptedResp, err := crypto.EncryptWithAESGCM(respPlaintext, apiKey.APISecret)
	if err != nil {
		log.Error("S2S 合并响应加密失败", zap.Error(err))
		return nil, errors.New("准备安全响应失败")
	}

	return &S2SResponse{EncryptedData: encryptedResp}, nil
}
