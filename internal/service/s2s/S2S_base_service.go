package s2s

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/hashrace/bet-server/internal/dao"
	"github.com/hashrace/bet-server/internal/model/entity"
	"github.com/hashrace/bet-server/internal/service/core"
	"github.com/hashrace/bet-server/pkg/crypto"
	"github.com/redis/go-redis/v9"
	"go.uber.org/zap"
	"time"
)

// ==============
// S2S 通用基础服务
// ===============

// S2SBaseService 封装了 S2S 接口通用的依赖和处理逻辑
type S2SBaseService struct {
	logger      *zap.Logger
	redis       redis.Cmdable
	apiKeyRepo  dao.PartnerAPIKeyRepository
	userService core.UserService
}

// NewS2SBaseService 构造 S2SBaseService
func NewS2SBaseService(
	logger *zap.Logger,
	redis redis.Cmdable,
	apiKeyRepo dao.PartnerAPIKeyRepository,
	userService core.UserService,
) S2SBaseService {
	return S2SBaseService{
		logger:      logger,
		redis:       redis,
		apiKeyRepo:  apiKeyRepo,
		userService: userService,
	}
}

// ProcessS2SRequest 是通用的 S2S 请求解密和验证方法
func (s *S2SBaseService) ProcessS2SRequest(ctx context.Context, req *S2SRequest, dataReq interface{}) (*entity.User, *entity.PartnerAPIKey, error) {
	apiKey, err := s.apiKeyRepo.FindByAPIKey(ctx, req.ApiKey)
	if err != nil {
		return nil, nil, errors.New("认证失败: apiKey 无效")
	}

	plaintext, err := crypto.DecryptWithAESGCM(req.Data, apiKey.APISecret)
	if err != nil {
		return nil, nil, errors.New("认证失败: 数据解密失败或被篡改")
	}

	if err := json.Unmarshal(plaintext, dataReq); err != nil {
		return nil, nil, errors.New("认证失败: 数据格式错误")
	}

	// 从解密后的数据中获取 timestamp 和 nonce 等公共字段进行校验
	var timestamp int64
	var nonce string
	var uid uint64

	switch r := dataReq.(type) {
	case *PartnerCreateOrderDataRequest:
		timestamp = r.Timestamp
		nonce = r.Nonce
		uid = r.Uid
	case *PartnerCancelOrderDataRequest:
		timestamp = r.Timestamp
		nonce = r.Nonce
		uid = r.Uid
	case *PartnerSplitSharesDataRequest:
		timestamp = r.Timestamp
		nonce = r.Nonce
		uid = r.Uid
	case *PartnerMergeSharesDataRequest:
		timestamp = r.Timestamp
		nonce = r.Nonce
		uid = r.Uid
	default:
		// 记录一下未知的类型，方便排查问题
		s.logger.Warn("未知的 S2S 请求类型", zap.Any("type", r))
		return nil, nil, errors.New("内部错误: 未知的 S2S 请求类型")
	}

	if time.Now().Unix()-timestamp > 60 {
		return nil, nil, errors.New("认证失败: 请求已过期")
	}

	nonceKey := fmt.Sprintf("s2s_nonce:%d:%s", apiKey.PartnerID, nonce)
	ok, err := s.redis.SetNX(ctx, nonceKey, 1, 90*time.Second).Result()
	if err != nil || !ok {
		return nil, nil, errors.New("认证失败: 无效的请求或重放攻击")
	}

	user, err := s.userService.LoginOrRegisterByPartner(ctx, &core.PartnerUserDTO{PartnerID: apiKey.PartnerID, UID: uid})
	if err != nil {
		return nil, nil, err
	}

	return user, apiKey, nil
}
