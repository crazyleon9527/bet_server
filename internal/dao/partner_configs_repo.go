package dao

import (
	"context"
	"github.com/hashrace/bet-server/internal/model/entity"
	"gorm.io/gorm"
)

// PartnerConfigRepository 定义了接入商配置仓库的接口
type PartnerConfigRepository interface {
	IBaseRepository[entity.PartnerConfig]

	// FindByPartnerIDAndKey 获取指定接入商的单个配置项
	FindByPartnerIDAndKey(ctx context.Context, partnerID uint64, key entity.PartnerConfigKey) (*entity.PartnerConfig, error)
	// FindAllByPartnerID 获取指定接入商的所有配置项
	FindAllByPartnerID(ctx context.Context, partnerID uint64) ([]*entity.PartnerConfig, error)
}

// partnerConfigRepository 是 PartnerConfigRepository 的实现
type partnerConfigRepository struct {
	*baseRepository[entity.PartnerConfig]
	db *gorm.DB
}

// NewPartnerConfigRepository 的构造函数
func NewPartnerConfigRepository(db *gorm.DB) PartnerConfigRepository {
	return &partnerConfigRepository{
		baseRepository: &baseRepository[entity.PartnerConfig]{db: db},
		db:             db,
	}
}

// FindByPartnerIDAndKey 的具体实现
func (r *partnerConfigRepository) FindByPartnerIDAndKey(ctx context.Context, partnerID uint64, key entity.PartnerConfigKey) (*entity.PartnerConfig, error) {
	var config entity.PartnerConfig
	err := r.db.WithContext(ctx).Where("partner_id = ? AND config_key = ?", partnerID, key).First(&config).Error
	if err != nil {
		return nil, err
	}
	return &config, nil
}

// FindAllByPartnerID 的具体实现
func (r *partnerConfigRepository) FindAllByPartnerID(ctx context.Context, partnerID uint64) ([]*entity.PartnerConfig, error) {
	var configs []*entity.PartnerConfig
	err := r.db.WithContext(ctx).Where("partner_id = ?", partnerID).Find(&configs).Error
	if err != nil {
		return nil, err
	}
	return configs, nil
}
