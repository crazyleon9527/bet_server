package dao

import (
	"context"
	"github.com/hashrace/bet-server/internal/model/entity"
	"gorm.io/gorm"
)

// UserRepository 在通用 Repository 的基础上，增加了 User 模型特有的查询方法
type UserRepository interface {
	IBaseRepository[entity.User]

	// Create 创建一个新用户
	Create(ctx context.Context, user *entity.User) (*entity.User, error)
	// FindByID 根据主键ID查找唯一的用户
	FindByID(ctx context.Context, id uint64) (*entity.User, error)
	// FindByUsername 根据用户名查找唯一的用户
	FindByUsername(ctx context.Context, username string) (*entity.User, error)
	// FindAllByPartnerID 分页查询指定接入商的所有用户
	FindAllByPartnerID(ctx context.Context, partnerID uint64, page, pageSize uint64) ([]*entity.User, int64, error)
	// GetByPartnerAndUID 根据接入商ID和接入商端的用户唯一ID查找用户
	GetByPartnerAndUID(ctx context.Context, partnerID uint64, uid uint64) (*entity.User, error)
}

// userRepository 是 UserRepository 的具体实现
type userRepository struct {
	*baseRepository[entity.User]
	db *gorm.DB
}

// NewUserRepository 是 userRepository 的构造函数
func NewUserRepository(db *gorm.DB) UserRepository {
	return &userRepository{
		baseRepository: &baseRepository[entity.User]{db: db},
		db:             db,
	}
}

// Create 的具体实现
func (r *userRepository) Create(ctx context.Context, user *entity.User) (*entity.User, error) {
	err := r.db.WithContext(ctx).Create(user).Error
	if err != nil {
		return nil, err
	}
	return user, nil
}

// FindByID 的具体实现
func (r *userRepository) FindByID(ctx context.Context, id uint64) (*entity.User, error) {
	var user entity.User
	err := r.db.WithContext(ctx).First(&user, id).Error
	if err != nil {
		return nil, err
	}
	return &user, nil
}

// FindByUsername 的具体实现
func (r *userRepository) FindByUsername(ctx context.Context, username string) (*entity.User, error) {
	var user entity.User
	err := r.db.WithContext(ctx).Where("username = ?", username).First(&user).Error
	if err != nil {
		return nil, err
	}
	return &user, nil
}

// FindAllByPartnerID 的具体实现
func (r *userRepository) FindAllByPartnerID(ctx context.Context, partnerID uint64, page, pageSize uint64) ([]*entity.User, int64, error) {
	var users []*entity.User
	var total int64

	query := r.db.WithContext(ctx).Model(&entity.User{}).Where("partner_id = ?", partnerID)

	err := query.Count(&total).Error
	if err != nil {
		return nil, 0, err
	}

	err = query.Scopes(Paginate(page, pageSize)).Order("id DESC").Find(&users).Error
	if err != nil {
		return nil, 0, err
	}
	return users, total, nil
}

// GetByPartnerAndUID 的具体实现
// 这个方法是认证逻辑的核心，用于确定一个来自特定接入商的用户是否已经存在于我们的系统中
func (r *userRepository) GetByPartnerAndUID(ctx context.Context, partnerID uint64, uid uint64) (*entity.User, error) {
	var user entity.User
	// 查询条件是 partner_id 和 uid 的组合，这能确保用户的唯一性
	err := r.db.WithContext(ctx).Where("partner_id = ? AND uid = ?", partnerID, uid).First(&user).Error
	if err != nil {
		return nil, err
	}
	return &user, nil
}
