package core

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/hashrace/bet-server/internal/dao"
	"github.com/hashrace/bet-server/internal/model/entity"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

// PartnerConfigService 定义了配置服务的接口
type PartnerConfigService interface {
	GetTradeFeeRate(ctx context.Context, partnerID uint64) (decimal.Decimal, error)
}

type partnerConfigService struct {
	repo  dao.PartnerConfigRepository
	cache sync.Map // 使用 sync.Map 作为简单的并发安全缓存
}

// NewPartnerConfigService 的构造函数
func NewPartnerConfigService(repo dao.PartnerConfigRepository) PartnerConfigService {
	return &partnerConfigService{repo: repo}
}

// GetTradeFeeRate 根据接入商ID获取交易费率, 使用缓存优化性能
func (s *partnerConfigService) GetTradeFeeRate(ctx context.Context, partnerID uint64) (decimal.Decimal, error) {
	key := entity.PartnerConfigKeyFeeRate
	cacheKey := fmt.Sprintf("%d:%s", partnerID, key)

	// 尝试从缓存读取
	if val, ok := s.cache.Load(cacheKey); ok {
		return val.(decimal.Decimal), nil
	}

	// 缓存未命中，从数据库读取
	config, err := s.repo.FindByPartnerIDAndKey(ctx, partnerID, key)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			// 如果数据库没有配置，返回0费率，而不是错误
			return decimal.Zero, nil
		}
		return decimal.Zero, err
	}

	rate, err := decimal.NewFromString(config.ConfigValue)
	if err != nil {
		return decimal.Zero, fmt.Errorf("费率配置格式错误: %s", config.ConfigValue)
	}

	// 存入缓存
	s.cache.Store(cacheKey, rate)

	return rate, nil
}
