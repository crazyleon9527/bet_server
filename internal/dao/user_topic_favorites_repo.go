package dao

import (
	"context"

	"github.com/hashrace/bet-server/internal/model/entity"
	"gorm.io/gorm"
)

// UserTopicFavoriteRepository 定义了用户收藏仓库的接口
type UserTopicFavoriteRepository interface {
	IBaseRepository[entity.UserTopicFavorite]

	// Create 创建一条新的收藏记录
	Create(ctx context.Context, fav *entity.UserTopicFavorite) (*entity.UserTopicFavorite, error)
	// FindByUserAndTopic 根据用户ID和话题ID查找唯一的收藏记录
	FindByUserAndTopic(ctx context.Context, userID, topicID uint64) (*entity.UserTopicFavorite, error)
	// FindAllByUserID 分页查询指定用户的所有有效收藏
	FindAllByUserID(ctx context.Context, userID uint64, page, pageSize uint64) ([]*entity.UserTopicFavorite, int64, error)
	// FindFavoriteTopicIDsByUser 批量查找指定用户收藏的话题ID
	FindFavoriteTopicIDsByUser(ctx context.Context, userID uint64, topicIDs []uint64) (map[uint64]bool, error)
}

// userTopicFavoriteRepository 是 UserTopicFavoriteRepository 的实现
type userTopicFavoriteRepository struct {
	*baseRepository[entity.UserTopicFavorite]
	db *gorm.DB
}

// NewUserTopicFavoriteRepository 的构造函数
func NewUserTopicFavoriteRepository(db *gorm.DB) UserTopicFavoriteRepository {
	return &userTopicFavoriteRepository{
		baseRepository: &baseRepository[entity.UserTopicFavorite]{db: db},
		db:             db,
	}
}

// FindByUserAndTopic 的具体实现
func (r *userTopicFavoriteRepository) FindByUserAndTopic(ctx context.Context, userID, topicID uint64) (*entity.UserTopicFavorite, error) {
	var favorite entity.UserTopicFavorite
	err := r.db.WithContext(ctx).Where("user_id = ? AND topic_id = ?", userID, topicID).First(&favorite).Error
	if err != nil {
		return nil, err
	}
	return &favorite, nil
}

// FindAllByUserID 的具体实现
func (r *userTopicFavoriteRepository) FindAllByUserID(ctx context.Context, userID uint64, page, pageSize uint64) ([]*entity.UserTopicFavorite, int64, error) {
	var favorites []*entity.UserTopicFavorite
	var total int64

	// 只查询状态为有效的收藏
	query := r.db.WithContext(ctx).Model(&entity.UserTopicFavorite{}).Where("user_id = ? AND status = ?", userID, entity.FavoriteStatusActive)

	err := query.Count(&total).Error
	if err != nil {
		return nil, 0, err
	}

	// 按收藏时间倒序排列
	err = query.Scopes(Paginate(page, pageSize)).Order("id DESC").Find(&favorites).Error
	if err != nil {
		return nil, 0, err
	}
	return favorites, total, nil
}

// FindFavoriteTopicIDsByUser 的具体实现
func (r *userTopicFavoriteRepository) FindFavoriteTopicIDsByUser(ctx context.Context, userID uint64, topicIDs []uint64) (map[uint64]bool, error) {
	if len(topicIDs) == 0 {
		return make(map[uint64]bool), nil
	}

	var favoriteTopicIDs []uint64
	err := r.db.WithContext(ctx).Model(&entity.UserTopicFavorite{}).
		Where("user_id = ? AND topic_id IN ? AND status = ?", userID, topicIDs, entity.FavoriteStatusActive).
		Pluck("topic_id", &favoriteTopicIDs).Error

	if err != nil {
		return nil, err
	}

	result := make(map[uint64]bool, len(favoriteTopicIDs))
	for _, id := range favoriteTopicIDs {
		result[id] = true
	}

	return result, nil
}

// Create 的具体实现
func (r *userTopicFavoriteRepository) Create(ctx context.Context, fav *entity.UserTopicFavorite) (*entity.UserTopicFavorite, error) {
	err := r.db.WithContext(ctx).Create(fav).Error
	return fav, err
}
