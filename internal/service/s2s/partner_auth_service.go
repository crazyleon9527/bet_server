package s2s

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/hashrace/bet-server/internal/service/core"
	"github.com/redis/go-redis/v9"
	"time"

	"github.com/hashrace/bet-server/internal/dao"
	"github.com/hashrace/bet-server/pkg/crypto"
	"github.com/hashrace/bet-server/pkg/jwt"
	"go.uber.org/zap"
)

// PartnerAuthDataRequest 对应解密后的业务数据
type PartnerAuthDataRequest struct {
	Uid       uint64 `json:"uid" binding:"required"`
	Username  string `json:"username" binding:"required"`
	Nickname  string `json:"nickname"`
	Avatar    string `json:"avatar"`
	Timestamp int64  `json:"timestamp" binding:"required"`
	Nonce     string `json:"nonce" binding:"required"`
}

// PartnerAuthDataResponse 对应加密前的响应数据
type PartnerAuthDataResponse struct {
	Token     string `json:"token"`
	ExpiresAt int64  `json:"expiresAt"`
	UserID    uint64 `json:"userId"`
}

// PartnerAuthService 定义了S2S认证服务的接口
type PartnerAuthService interface {
	Authenticate(ctx context.Context, req *S2SRequest) (*S2SResponse, error)
}

// partnerAuthService 是接口的实现
type partnerAuthService struct {
	logger        *zap.Logger
	redis         redis.Cmdable
	apiKeyRepo    dao.PartnerAPIKeyRepository
	userService   core.UserService
	jwt           *jwt.JWT
	tokenDuration time.Duration
}

// NewPartnerAuthService 的构造函数
func NewPartnerAuthService(
	logger *zap.Logger,
	redis redis.Cmdable,
	apiKeyRepo dao.PartnerAPIKeyRepository,
	userService core.UserService,
	jwt *jwt.JWT,
) PartnerAuthService {
	return &partnerAuthService{
		logger:        logger,
		redis:         redis,
		apiKeyRepo:    apiKeyRepo,
		userService:   userService,
		jwt:           jwt,
		tokenDuration: 24 * time.Hour,
	}
}

// Authenticate 是接入商获取证书核心的认证方法
func (s *partnerAuthService) Authenticate(ctx context.Context, req *S2SRequest) (*S2SResponse, error) {
	// 1. 根据 apiKey 查找接入商信息
	apiKey, err := s.apiKeyRepo.FindByAPIKey(ctx, req.ApiKey)
	if err != nil {
		s.logger.Warn("S2S认证失败：无效的 apiKey", zap.String("apiKey", req.ApiKey))
		return nil, errors.New("认证失败: apiKey 无效")
	}

	// 2. 使用 apiSecret 解密数据
	plaintext, err := crypto.DecryptWithAESGCM(req.Data, apiKey.APISecret)
	if err != nil {
		s.logger.Warn("S2S认证失败：解密数据失败", zap.Error(err), zap.String("apiKey", req.ApiKey))
		return nil, errors.New("认证失败: 数据解密失败或被篡改")
	}

	// 3. 反序列化并校验解密后的数据
	var dataReq PartnerAuthDataRequest
	if err := json.Unmarshal(plaintext, &dataReq); err != nil {
		return nil, errors.New("认证失败: 解密后的数据格式错误")
	}

	// 校验时间戳 (例如，允许60秒的误差)
	if time.Now().Unix()-dataReq.Timestamp > 60 {
		return nil, errors.New("认证失败: 请求已过期")
	}

	//4. 防重放攻击 (Nonce 校验)
	// 构造一个与接入商和 Nonce 相关的唯一 Key
	nonceKey := fmt.Sprintf("s2s_nonce:%d:%s", apiKey.PartnerID, dataReq.Nonce)
	// 设置一个比时间戳窗口稍长的过期时间，确保覆盖
	nonceTTL := 90 * time.Second

	// 使用 SetNX 原子地设置 Key。如果 Key 已存在，SetNX 会失败并返回 false。
	ok, err := s.redis.SetNX(ctx, nonceKey, 1, nonceTTL).Result()
	if err != nil {
		s.logger.Error("S2S认证时 Nonce 校验 Redis 出错", zap.Error(err))
		return nil, errors.New("服务暂时不可用，请稍后重试")
	}

	// 如果 ok 为 false，说明这个 Nonce 在 90 秒内已经被使用过，判定为重放攻击。
	if !ok {
		s.logger.Warn("S2S认证失败：检测到重放攻击",
			zap.String("apiKey", req.ApiKey),
			zap.String("nonce", dataReq.Nonce),
		)
		return nil, errors.New("认证失败: 无效的请求或重放攻击")
	}

	// 5. 调用 UserService 处理用户登录或注册
	user, err := s.userService.LoginOrRegisterByPartner(ctx, &core.PartnerUserDTO{
		PartnerID: apiKey.PartnerID,
		UID:       dataReq.Uid,
		Username:  dataReq.Username,
		Nickname:  dataReq.Nickname,
		Avatar:    dataReq.Avatar,
	})
	if err != nil {
		s.logger.Error("S2S认证时用户登录或注册失败", zap.Error(err))
		return nil, fmt.Errorf("用户处理失败: %w", err)
	}

	// 6. 为用户生成 JWT Token
	token, err := s.jwt.GenerateToken(user.ID, user.Username, s.tokenDuration)
	if err != nil {
		s.logger.Error("S2S认证时生成JWT失败", zap.Error(err))
		return nil, errors.New("生成用户凭证失败")
	}

	// 7. 准备加密返回的数据
	expiresAt := time.Now().Add(s.tokenDuration).Unix()
	respData := PartnerAuthDataResponse{
		Token:     token,
		ExpiresAt: expiresAt,
		UserID:    user.ID,
	}
	respPlaintext, _ := json.Marshal(respData)

	// 8. 加密响应数据
	encryptedResp, err := crypto.EncryptWithAESGCM(respPlaintext, apiKey.APISecret)
	if err != nil {
		s.logger.Error("S2S认证时加密响应失败", zap.Error(err))
		return nil, errors.New("准备安全响应失败")
	}

	// 9. 返回最终的加密结果
	return &S2SResponse{EncryptedData: encryptedResp}, nil
}
