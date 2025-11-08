package dao

import (
	"context"
	"github.com/hashrace/bet-server/internal/model/entity"
	"gorm.io/gorm"
)

// ShareEventRepository 定义了份额事件仓库的接口
type ShareEventRepository interface {
	// IBaseRepository 继承了基础的 CRUD 方法
	IBaseRepository[entity.ShareEvent]

	// CreateInTransaction 在一个给定的数据库事务中创建一条新的份额事件记录。
	CreateInTransaction(ctx context.Context, tx *gorm.DB, event *entity.ShareEvent) (*entity.ShareEvent, error)
}

// shareEventRepository 是 ShareEventRepository 的具体实现
type shareEventRepository struct {
	*baseRepository[entity.ShareEvent]
	db *gorm.DB
}

// NewShareEventRepository 是 shareEventRepository 的构造函数
func NewShareEventRepository(db *gorm.DB) ShareEventRepository {
	return &shareEventRepository{
		baseRepository: &baseRepository[entity.ShareEvent]{db: db},
		db:             db,
	}
}

// CreateInTransaction 实现了在事务中创建记录的逻辑
func (r *shareEventRepository) CreateInTransaction(ctx context.Context, tx *gorm.DB, event *entity.ShareEvent) (*entity.ShareEvent, error) {
	if err := tx.WithContext(ctx).Create(event).Error; err != nil {
		return nil, err
	}
	return event, nil
}
