package dao

import (
	"context"
	"github.com/hashrace/bet-server/internal/model/entity"
	"gorm.io/gorm"
)

// PartnerRepository 定义了接入商仓库的接口
type PartnerRepository interface {
	IBaseRepository[entity.Partner]

	// FindByPartnerCode 根据接入商唯一代码查找记录
	FindByPartnerCode(ctx context.Context, partnerCode string) (*entity.Partner, error)
	// FindByApiKey 根据接入商的 API Key 查找记录
	FindByApiKey(ctx context.Context, apiKey string) (*entity.Partner, error)
	// FindAllByStatus 分页查询特定状态的所有接入商
	FindAllByStatus(ctx context.Context, status entity.PartnerStatus, page, pageSize uint64) ([]*entity.Partner, int64, error)
	// FindAllActive 获取所有激活的接入商
	FindAllActive(ctx context.Context) ([]*entity.Partner, error)
}

// partnerRepository 是 PartnerRepository 的实现
type partnerRepository struct {
	*baseRepository[entity.Partner]
	db *gorm.DB
}

// NewPartnerRepository 的构造函数
func NewPartnerRepository(db *gorm.DB) PartnerRepository {
	return &partnerRepository{
		baseRepository: &baseRepository[entity.Partner]{db: db},
		db:             db,
	}
}

// FindByApiKey 的具体实现
func (r *partnerRepository) FindByApiKey(ctx context.Context, apiKey string) (*entity.Partner, error) {
	var partner entity.Partner
	err := r.db.WithContext(ctx).Where("api_key = ?", apiKey).First(&partner).Error
	if err != nil {
		return nil, err
	}
	return &partner, nil
}

// FindByPartnerCode 的具体实现
func (r *partnerRepository) FindByPartnerCode(ctx context.Context, partnerCode string) (*entity.Partner, error) {
	var partner entity.Partner
	err := r.db.WithContext(ctx).Where("partner_code = ?", partnerCode).First(&partner).Error
	if err != nil {
		return nil, err
	}
	return &partner, nil
}

// FindAllByStatus 的具体实现
func (r *partnerRepository) FindAllByStatus(ctx context.Context, status entity.PartnerStatus, page, pageSize uint64) ([]*entity.Partner, int64, error) {
	var partners []*entity.Partner
	var total int64

	query := r.db.WithContext(ctx).Model(&entity.Partner{}).Where("status = ?", status)

	err := query.Count(&total).Error
	if err != nil {
		return nil, 0, err
	}

	err = query.Scopes(Paginate(page, pageSize)).Order("id DESC").Find(&partners).Error
	if err != nil {
		return nil, 0, err
	}
	return partners, total, nil
}

// FindAllActive 获取所有激活的接入商
func (r *partnerRepository) FindAllActive(ctx context.Context) ([]*entity.Partner, error) {
	var partners []*entity.Partner
	err := r.db.WithContext(ctx).Model(&entity.Partner{}).Order("id DESC").Find(&partners).Error
	if err != nil {
		return nil, err
	}

	return partners, nil
}
