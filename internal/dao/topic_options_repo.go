package dao

import (
	"context"
	"errors"
	"github.com/hashrace/bet-server/internal/model/entity"
	"gorm.io/gorm"
)

// TopicOptionRepository 定义了话题选项仓库的接口
type TopicOptionRepository interface {
	IBaseRepository[entity.TopicOption]

	// FindAllByTopicID 获取指定话题下的所有选项
	FindAllByTopicID(ctx context.Context, topicID uint64) ([]*entity.TopicOption, error)
	// FindByMarketSymbol 根据交易对代码查找唯一的选项
	FindByMarketSymbol(ctx context.Context, symbol string) (*entity.TopicOption, error)
	// FindAllPairs 查询所有交易对
	FindAllPairs(ctx context.Context) ([]string, error)
	// FindOppositeOption 查找某个选项在同一个话题下的对立选项
	FindOppositeOption(ctx context.Context, topicID uint64, optionID uint64) (*entity.TopicOption, error)
}

// topicOptionRepository 是 TopicOptionRepository 的实现
type topicOptionRepository struct {
	*baseRepository[entity.TopicOption]
	db *gorm.DB
}

// NewTopicOptionRepository 的构造函数
func NewTopicOptionRepository(db *gorm.DB) TopicOptionRepository {
	return &topicOptionRepository{
		baseRepository: &baseRepository[entity.TopicOption]{db: db},
		db:             db,
	}
}

// FindAllByTopicID 的具体实现
func (r *topicOptionRepository) FindAllByTopicID(ctx context.Context, topicID uint64) ([]*entity.TopicOption, error) {
	var options []*entity.TopicOption
	err := r.db.WithContext(ctx).Model(&entity.TopicOption{}).Where("topic_id = ?", topicID).Find(&options).Error
	if err != nil {
		return nil, err
	}
	return options, nil
}

// FindByMarketSymbol 的具体实现
func (r *topicOptionRepository) FindByMarketSymbol(ctx context.Context, symbol string) (*entity.TopicOption, error) {
	var option entity.TopicOption
	err := r.db.WithContext(ctx).Where("market_symbol = ?", symbol).First(&option).Error
	if err != nil {
		return nil, err
	}
	return &option, nil
}

// FindAllPairs 查询所有交易对
func (r *topicOptionRepository) FindAllPairs(ctx context.Context) ([]string, error) {
	var pairs []string
	err := r.db.WithContext(ctx).Model(&entity.TopicOption{}).
		Where("market_symbol IS NOT NULL AND market_symbol != ''").
		Pluck("market_symbol", &pairs).Error
	if err != nil {
		return nil, err
	}
	return pairs, nil
}

// FindOppositeOption 实现了查找对立选项的逻辑
func (r *topicOptionRepository) FindOppositeOption(ctx context.Context, topicID uint64, optionID uint64) (*entity.TopicOption, error) {
	var oppositeOption entity.TopicOption

	// 在同一个 topic_id 下，找到 ID 不是当前 optionID 的那一个
	err := r.db.WithContext(ctx).
		Where("topic_id = ? AND id != ?", topicID, optionID).
		First(&oppositeOption).Error

	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, errors.New("未找到对立选项，请检查话题数据是否完整")
		}
		return nil, err
	}

	return &oppositeOption, nil
}
