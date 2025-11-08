package dao

import (
	"context"
	"github.com/hashrace/bet-server/internal/model/entity"
	"gorm.io/gorm"
)

type TopicTemplateRepository interface {
	IBaseRepository[entity.TopicTemplate]
	FindRandom(ctx context.Context) (*entity.TopicTemplate, error)
	FindRandomParent(ctx context.Context) (*entity.TopicTemplate, error)
	FindChildrenByParentID(ctx context.Context, parentID uint64) ([]*entity.TopicTemplate, error)
	FindAllActiveParents(ctx context.Context) ([]*entity.TopicTemplate, error)
}

type topicTemplateRepository struct {
	*baseRepository[entity.TopicTemplate]
	db *gorm.DB
}

func NewTopicTemplateRepository(db *gorm.DB) TopicTemplateRepository {
	return &topicTemplateRepository{
		baseRepository: &baseRepository[entity.TopicTemplate]{db: db},
		db:             db,
	}
}

// FindRandom 随机获取一个启用的模板
func (r *topicTemplateRepository) FindRandom(ctx context.Context) (*entity.TopicTemplate, error) {
	var template entity.TopicTemplate
	err := r.db.WithContext(ctx).Where("status = ?", 1).Order("RAND()").First(&template).Error
	return &template, err
}

// FindRandomParent 随机获取一个启用的父模板
func (r *topicTemplateRepository) FindRandomParent(ctx context.Context) (*entity.TopicTemplate, error) {
	var template entity.TopicTemplate
	err := r.db.WithContext(ctx).
		Where("status = ? AND pid = ?", 1, 0).
		Order("RAND()").First(&template).Error
	return &template, err
}

// FindChildrenByParentID 获取父模板下的所有启用的子模板
func (r *topicTemplateRepository) FindChildrenByParentID(ctx context.Context, parentID uint64) ([]*entity.TopicTemplate, error) {
	var templates []*entity.TopicTemplate
	err := r.db.WithContext(ctx).
		Where("status = ? AND pid = ?", 1, parentID).
		Find(&templates).Error
	return templates, err
}

// FindAllActiveParents 的具体实现
func (r *topicTemplateRepository) FindAllActiveParents(ctx context.Context) ([]*entity.TopicTemplate, error) {
	var templates []*entity.TopicTemplate
	err := r.db.WithContext(ctx).
		Where("pid = ? AND status = ?", 0, 1). // pid=0 表示是父模板
		Find(&templates).Error
	return templates, err
}
