package dao

import (
	"context"
	"github.com/hashrace/bet-server/internal/model/entity"
	"gorm.io/gorm"
	"time"
)

// TopicVolumeHistoryRepository 定义了话题成交量历史仓库的接口
type TopicVolumeHistoryRepository interface {
	IBaseRepository[entity.TopicVolumeHistory]

	// FindAllByTopicIDAndRange 获取指定话题在特定时间范围内的所有成交量历史记录
	FindAllByTopicIDAndRange(ctx context.Context, topicID uint64, startTime, endTime time.Time) ([]*entity.TopicVolumeHistory, error)
}

// topicVolumeHistoryRepository 是 TopicVolumeHistoryRepository 的实现
type topicVolumeHistoryRepository struct {
	*baseRepository[entity.TopicVolumeHistory]
	db *gorm.DB
}

// NewTopicVolumeHistoryRepository 的构造函数
func NewTopicVolumeHistoryRepository(db *gorm.DB) TopicVolumeHistoryRepository {
	return &topicVolumeHistoryRepository{
		baseRepository: &baseRepository[entity.TopicVolumeHistory]{db: db},
		db:             db,
	}
}

// FindAllByTopicIDAndRange 的具体实现
func (r *topicVolumeHistoryRepository) FindAllByTopicIDAndRange(ctx context.Context, topicID uint64, startTime, endTime time.Time) ([]*entity.TopicVolumeHistory, error) {
	var histories []*entity.TopicVolumeHistory
	err := r.db.Model(&entity.TopicVolumeHistory{}).WithContext(ctx).
		Where("topic_id = ? AND start < ? AND end > ?", topicID, endTime, startTime).
		Order("start ASC").
		Find(&histories).Error

	if err != nil {
		return nil, err
	}
	return histories, nil
}
