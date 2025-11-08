package cmdutil

import (
	"context"
	"fmt"

	"github.com/hashrace/bet-server/internal/dao"
	"github.com/hashrace/bet-server/internal/trader/engine"
	"github.com/hashrace/bet-server/internal/trader/engine/core"
	"github.com/shopspring/decimal"
	"go.uber.org/zap"
)

// RecoveryService 定义了数据恢复服务的接口
type RecoveryService interface {
	// RestoreOrderBook 从 MySQL 数据库恢复 Redis 中的完整订单簿
	// 负责从数据库查询订单并转换为 core.Order，然后调用 Engine 重建
	RestoreOrderBook(ctx context.Context) error
}

type recoveryService struct {
	logger          *zap.Logger
	traderEngine    *engine.Engine
	orderRepo       dao.OrderRepository
	topicOptionRepo dao.TopicOptionRepository
}

// NewRecoveryService 的构造函数
func NewRecoveryService(
	logger *zap.Logger,
	traderEngine *engine.Engine,
	orderRepo dao.OrderRepository,
	topicOptionRepo dao.TopicOptionRepository,
) RecoveryService {
	return &recoveryService{
		logger:          logger,
		traderEngine:    traderEngine,
		orderRepo:       orderRepo,
		topicOptionRepo: topicOptionRepo,
	}
}

// RestoreOrderBook 从数据库恢复订单簿
// 负责从数据库查询订单，转换为 core.Order，然后调用 Engine 重建
func (s *recoveryService) RestoreOrderBook(ctx context.Context) error {
	s.logger.Info("开始执行订单簿冷启动恢复...")

	// 1. 从数据库查询所有活动订单
	var page uint64 = 1
	const pageSize uint64 = 1000
	symbolCache := make(map[uint64]string)
	var allCoreOrders []*core.Order

	for {
		// 查询所有“限价单”
		orders, err := s.orderRepo.FindAllOpenLimitOrdersInBatch(ctx, page, pageSize)
		if err != nil {
			return fmt.Errorf("分批加载活动订单失败: %w", err)
		}

		if len(orders) == 0 {
			break
		}

		s.logger.Info("成功加载一批订单", zap.Int("count", len(orders)), zap.Uint64("page", page))

		// 2. 转换为 core.Order
		for _, order := range orders {
			// 获取交易对
			symbol, ok := symbolCache[order.OptionID]
			if !ok {
				option, err := s.topicOptionRepo.FindByID(ctx, order.OptionID)
				if err != nil {
					s.logger.Warn("找不到订单关联的话题选项，跳过该订单",
						zap.Uint64("orderId", order.ID),
						zap.Uint64("optionId", order.OptionID))
					continue
				}
				symbol = option.MarketSymbol
				symbolCache[order.OptionID] = symbol
			}

			if symbol == "" {
				s.logger.Warn("话题选项的 market_symbol 为空，跳过该订单", zap.Uint64("orderId", order.ID))
				continue
			}

			// 转换为 core.Order
			coreOrder := &core.Order{
				ID:     order.ID,
				Pair:   symbol,
				Side:   core.OrderSide(order.OrderSide),
				Type:   core.Limit, // 所有挂单都是限价单
				Price:  order.Price,
				Amount: decimal.NewFromInt(int64(order.UnfilledQuantity)),
			}
			allCoreOrders = append(allCoreOrders, coreOrder)
		}

		page++
	}

	s.logger.Info("成功加载所有订单", zap.Int("totalOrders", len(allCoreOrders)))

	// 3. 调用 Engine 重建订单簿
	if err := s.traderEngine.RebuildOrderBook(ctx, allCoreOrders); err != nil {
		return fmt.Errorf("Engine 重建订单簿失败: %w", err)
	}

	s.logger.Info("订单簿冷启动恢复成功完成！", zap.Int("totalRebuiltOrders", len(allCoreOrders)))
	return nil
}
