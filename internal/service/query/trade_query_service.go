package query

import (
	"context"
	"errors"
	"github.com/hashrace/bet-server/internal/dao"
	"github.com/hashrace/bet-server/internal/model/entity"
	"gorm.io/gorm"
)

// TradeQueryService 定义了交易查询服务的接口
type TradeQueryService interface {
	ListByFilter(ctx context.Context, filter *dao.TradeFilter) ([]*entity.Trade, int64, error)
}

type tradeQueryService struct {
	tradeRepo dao.TradeRepository
	topicRepo dao.TopicRepository
}

// NewTradeQueryService 的构造函数
func NewTradeQueryService(tradeRepo dao.TradeRepository, topicRepo dao.TopicRepository) TradeQueryService {
	return &tradeQueryService{
		tradeRepo: tradeRepo,
		topicRepo: topicRepo,
	}
}

// ListByFilter 实现了获取历史成交的业务逻辑
func (s *tradeQueryService) ListByFilter(ctx context.Context, filter *dao.TradeFilter) ([]*entity.Trade, int64, error) {

	// 检查 TopicID 是否为父话题
	if filter.TopicID > 0 {
		// 1. 查询该话题的信息
		topic, err := s.topicRepo.FindByID(ctx, filter.TopicID)
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return []*entity.Trade{}, 0, nil
			}
			return nil, 0, err
		}

		// 2. 检查话题类型是否为 MULTIPLE
		if topic.Type == entity.TopicTypeMultiple {
			// 3. 如果是父话题，则获取所有子话题的ID
			children, err := s.topicRepo.FindChildrenWithOptionsByPID(ctx, topic.ID)
			if err != nil {
				return nil, 0, err
			}

			if len(children) == 0 {
				// 父话题下没有子话题，返回空
				return []*entity.Trade{}, 0, nil
			}

			childTopicIDs := make([]uint64, len(children))
			for i, child := range children {
				childTopicIDs[i] = child.ID
			}

			filter.TopicIDs = childTopicIDs
			filter.TopicID = 0
			filter.OptionID = 0
		}
	}

	// 调用 repo 层执行查询
	return s.tradeRepo.FindByFilter(ctx, filter)
}
