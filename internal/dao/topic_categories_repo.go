package dao

import (
	"context"
	"github.com/hashrace/bet-server/internal/model/entity"
	"gorm.io/gorm"
)

// TopicCategoryRepository 定义了话题分类仓库的接口
type TopicCategoryRepository interface {
	IBaseRepository[entity.TopicCategory]

	// FindAllActive 获取所有已激活的分类，按排序值升序排列
	FindAllActive(ctx context.Context) ([]*entity.TopicCategory, error)
	// FindAllByParentID 获取指定父分类下的所有子分类，按排序值升序排列
	FindAllByParentID(ctx context.Context, parentID uint64) ([]*entity.TopicCategory, error)
}

// topicCategoryRepository 是 TopicCategoryRepository 的实现
type topicCategoryRepository struct {
	*baseRepository[entity.TopicCategory]
	db *gorm.DB
}

// NewTopicCategoryRepository 的构造函数
func NewTopicCategoryRepository(db *gorm.DB) TopicCategoryRepository {
	return &topicCategoryRepository{
		baseRepository: &baseRepository[entity.TopicCategory]{db: db},
		db:             db,
	}
}

// FindAllActive 的具体实现
func (r *topicCategoryRepository) FindAllActive(ctx context.Context) ([]*entity.TopicCategory, error) {
	var categories []*entity.TopicCategory
	err := r.db.WithContext(ctx).Model(&entity.TopicCategory{}).
		Where("status = ?", entity.CategoryStatusActive).
		Order("sort ASC, id ASC").
		Find(&categories).Error
	if err != nil {
		return nil, err
	}
	return categories, nil
}

// FindAllByParentID 的具体实现
func (r *topicCategoryRepository) FindAllByParentID(ctx context.Context, parentID uint64) ([]*entity.TopicCategory, error) {
	var categories []*entity.TopicCategory
	err := r.db.WithContext(ctx).Model(&entity.TopicCategory{}).
		Where("parent_id = ?", parentID).
		Order("sort ASC, id ASC").
		Find(&categories).Error
	if err != nil {
		return nil, err
	}
	return categories, nil
}
