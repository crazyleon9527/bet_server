package dao

import (
	"context"
	"github.com/hashrace/bet-server/internal/model/entity"
	"gorm.io/gorm"
)

// TopicSettlementHistoryRepository 定义了话题结算历史仓库的接口
type TopicSettlementHistoryRepository interface {
	IBaseRepository[entity.TopicSettlementHistory]

	// FindAllByTopicID 分页查询指定话题的所有结算历史
	FindAllByTopicID(ctx context.Context, topicID uint64, page, pageSize uint64) ([]*entity.TopicSettlementHistory, int64, error)
	// FindAllByAdminID 分页查询指定管理员的所有结算操作历史
	FindAllByAdminID(ctx context.Context, adminID uint64, page, pageSize uint64) ([]*entity.TopicSettlementHistory, int64, error)
}

// topicSettlementHistoryRepository 是 TopicSettlementHistoryRepository 的实现
type topicSettlementHistoryRepository struct {
	*baseRepository[entity.TopicSettlementHistory]
	db *gorm.DB
}

// NewTopicSettlementHistoryRepository 的构造函数
func NewTopicSettlementHistoryRepository(db *gorm.DB) TopicSettlementHistoryRepository {
	return &topicSettlementHistoryRepository{
		baseRepository: &baseRepository[entity.TopicSettlementHistory]{db: db},
		db:             db,
	}
}

// FindAllByTopicID 的具体实现
func (r *topicSettlementHistoryRepository) FindAllByTopicID(ctx context.Context, topicID uint64, page, pageSize uint64) ([]*entity.TopicSettlementHistory, int64, error) {
	var histories []*entity.TopicSettlementHistory
	var total int64

	query := r.db.WithContext(ctx).Model(&entity.TopicSettlementHistory{}).Where("topic_id = ?", topicID)

	err := query.Count(&total).Error
	if err != nil {
		return nil, 0, err
	}

	// 审计日志按时间倒序排列，最新的操作在最前面
	err = query.Scopes(Paginate(page, pageSize)).Order("id DESC").Find(&histories).Error
	if err != nil {
		return nil, 0, err
	}
	return histories, total, nil
}

// FindAllByAdminID 的具体实现
func (r *topicSettlementHistoryRepository) FindAllByAdminID(ctx context.Context, adminID uint64, page, pageSize uint64) ([]*entity.TopicSettlementHistory, int64, error) {
	var histories []*entity.TopicSettlementHistory
	var total int64

	query := r.db.WithContext(ctx).Model(&entity.TopicSettlementHistory{}).Where("settled_by_admin_id = ?", adminID)

	err := query.Count(&total).Error
	if err != nil {
		return nil, 0, err
	}

	err = query.Scopes(Paginate(page, pageSize)).Order("id DESC").Find(&histories).Error
	if err != nil {
		return nil, 0, err
	}
	return histories, total, nil
}
