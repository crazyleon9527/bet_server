package dao

import (
	"context"
	"time"

	"github.com/hashrace/bet-server/internal/model/entity"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// TopicOptionKlineRepository 定义了K线数据仓库的接口
type TopicOptionKlineRepository interface {
	IBaseRepository[entity.TopicOptionKline]

	// UpsertBatch 批量插入或更新K线数据
	UpsertBatch(ctx context.Context, klines []*entity.TopicOptionKline) error
	// FindByOptions 根据条件查询K线数据
	FindByOptions(ctx context.Context, topicOptionIDs []uint64, period string, startTime, endTime *time.Time, limit int) ([]*entity.TopicOptionKline, error)
}

// topicOptionKlineRepository 是 TopicOptionKlineRepository 的GORM实现
type topicOptionKlineRepository struct {
	*baseRepository[entity.TopicOptionKline]
	db *gorm.DB
}

// NewTopicOptionKlineRepository 创建一个新的 TopicOptionKlineRepository 实例
func NewTopicOptionKlineRepository(db *gorm.DB) TopicOptionKlineRepository {
	return &topicOptionKlineRepository{
		baseRepository: &baseRepository[entity.TopicOptionKline]{db: db},
		db:             db,
	}
}

// UpsertBatch 实现了批量插入或更新K线数据的功能
// 它利用了 MySQL 的 `INSERT ... ON DUPLICATE KEY UPDATE` 特性
func (r *topicOptionKlineRepository) UpsertBatch(ctx context.Context, klines []*entity.TopicOptionKline) error {
	if len(klines) == 0 {
		return nil
	}

	// OnConflict 指定了当唯一索引 `uk_option_period_time` 冲突时要执行的动作
	// DoUpdates 指定了需要更新的字段，这里我们更新除了主键和创建时间外的所有字段
	return r.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "topic_option_id"}, {Name: "period"}, {Name: "start_time"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"open", "high", "low", "close", "volume",
			"turnover", "trade_count", "vwap", "topic_id",
		}),
	}).Create(&klines).Error
}

// FindByOptions 实现了根据条件查询K线数据的功能
func (r *topicOptionKlineRepository) FindByOptions(ctx context.Context, topicOptionIDs []uint64, period string, startTime, endTime *time.Time, limit int) ([]*entity.TopicOptionKline, error) {
	var kLines []*entity.TopicOptionKline

	if len(topicOptionIDs) == 0 {
		return kLines, nil
	}

	query := r.db.WithContext(ctx).
		Where("topic_option_id IN ?", topicOptionIDs).
		Where("period = ?", period)

	if startTime != nil {
		query = query.Where("start_time >= ?", *startTime)
	}
	if endTime != nil {
		query = query.Where("start_time <= ?", *endTime)
	}

	// K线数据通常按时间升序返回给前端进行渲染
	query = query.Order("start_time ASC")

	if limit > 0 {
		query = query.Limit(limit)
	}

	err := query.Find(&kLines).Error
	return kLines, err
}
