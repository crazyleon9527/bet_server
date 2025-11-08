package dao

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/hashrace/bet-server/internal/model/entity"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"
	"time"
)

// PartnerCachedRepository 接口定义
type PartnerCachedRepository interface {
	FindPartnerByID(ctx context.Context, partnerID uint64) (*entity.Partner, error)
	FindActiveAPIKeyByPartnerID(ctx context.Context, partnerID uint64) (*entity.PartnerAPIKey, error)
}

type partnerCachedRepository struct {
	partnerRepo       PartnerRepository
	partnerAPIKeyRepo PartnerAPIKeyRepository
	redisClient       redis.Cmdable
	cacheDuration     time.Duration
}

// NewPartnerCachedRepository 构造函数
func NewPartnerCachedRepository(
	partnerRepo PartnerRepository,
	partnerAPIKeyRepo PartnerAPIKeyRepository,
	redisClient redis.Cmdable,
) PartnerCachedRepository {
	return &partnerCachedRepository{
		partnerRepo:       partnerRepo,
		partnerAPIKeyRepo: partnerAPIKeyRepo,
		redisClient:       redisClient,
		cacheDuration:     5 * time.Minute,
	}
}

// FindPartnerByID 从缓存或数据库中获取接入商信息
func (r *partnerCachedRepository) FindPartnerByID(ctx context.Context, partnerID uint64) (*entity.Partner, error) {
	cacheKey := fmt.Sprintf("cache:partner:%d", partnerID)

	// 1. 尝试从缓存读取
	data, err := r.redisClient.Get(ctx, cacheKey).Result()
	if err == nil {
		var partner entity.Partner
		if json.Unmarshal([]byte(data), &partner) == nil {
			return &partner, nil
		}
	}

	// 2. 缓存未命中，查询数据库
	partner, err := r.partnerRepo.FindByID(ctx, partnerID)
	if err != nil {
		return nil, err
	}

	// 3. 写回缓存
	jsonData, _ := json.Marshal(partner)
	r.redisClient.Set(ctx, cacheKey, jsonData, r.cacheDuration)
	return partner, nil
}

// FindActiveAPIKeyByPartnerID 从缓存或数据库获取接入商的活跃 API Key
func (r *partnerCachedRepository) FindActiveAPIKeyByPartnerID(ctx context.Context, partnerID uint64) (*entity.PartnerAPIKey, error) {
	cacheKey := fmt.Sprintf("cache:partner_active_key:%d", partnerID)

	// 1. 尝试从缓存读取
	data, err := r.redisClient.Get(ctx, cacheKey).Result()
	if err == nil {
		var key entity.PartnerAPIKey
		if json.Unmarshal([]byte(data), &key) == nil {
			return &key, nil
		}
	}

	// 2. 缓存未命中，查询数据库
	var activeKey *entity.PartnerAPIKey
	keys, err := r.partnerAPIKeyRepo.FindAllByPartnerID(ctx, partnerID)
	if err != nil {
		return nil, err
	}
	for _, key := range keys {
		if key.Status == entity.APIKeyStatusActive {
			activeKey = key
			break
		}
	}

	if activeKey == nil {
		return nil, gorm.ErrRecordNotFound // 使用标准错误
	}

	// 3. 写回缓存
	jsonData, _ := json.Marshal(activeKey)
	r.redisClient.Set(ctx, cacheKey, jsonData, r.cacheDuration)
	return activeKey, nil
}
