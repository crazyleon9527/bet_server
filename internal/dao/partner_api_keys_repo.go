package dao

import (
	"context"
	"github.com/hashrace/bet-server/internal/model/entity"
	"gorm.io/gorm"
)

// PartnerAPIKeyRepository 定义了API凭证仓库的接口
type PartnerAPIKeyRepository interface {
	IBaseRepository[entity.PartnerAPIKey]

	// FindByAPIKey 根据 API Key 字符串查找有效凭证
	FindByAPIKey(ctx context.Context, apiKey string) (*entity.PartnerAPIKey, error)
	// FindAllByPartnerID 查找某个接入商的所有凭证
	FindAllByPartnerID(ctx context.Context, partnerID uint64) ([]*entity.PartnerAPIKey, error)
}

// partnerAPIKeyRepository 是 PartnerAPIKeyRepository 的实现
type partnerAPIKeyRepository struct {
	*baseRepository[entity.PartnerAPIKey]
	db *gorm.DB
}

// NewPartnerAPIKeyRepository 的构造函数
func NewPartnerAPIKeyRepository(db *gorm.DB) PartnerAPIKeyRepository {
	return &partnerAPIKeyRepository{
		baseRepository: &baseRepository[entity.PartnerAPIKey]{db: db},
		db:             db,
	}
}

// FindByAPIKey 的具体实现
func (r *partnerAPIKeyRepository) FindByAPIKey(ctx context.Context, apiKey string) (*entity.PartnerAPIKey, error) {
	var key entity.PartnerAPIKey
	// 查询时，只查找状态为 "ACTIVE" 的有效密钥
	err := r.db.WithContext(ctx).Where("api_key = ? AND status = ?", apiKey, entity.APIKeyStatusActive).First(&key).Error
	if err != nil {
		return nil, err
	}
	return &key, nil
}

// FindAllByPartnerID 的具体实现
func (r *partnerAPIKeyRepository) FindAllByPartnerID(ctx context.Context, partnerID uint64) ([]*entity.PartnerAPIKey, error) {
	var keys []*entity.PartnerAPIKey
	err := r.db.WithContext(ctx).Where("partner_id = ?", partnerID).Find(&keys).Error
	if err != nil {
		return nil, err
	}
	return keys, nil
}
