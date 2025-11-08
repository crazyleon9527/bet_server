package query

import (
	"context"
	"github.com/hashrace/bet-server/internal/dao"
	"github.com/hashrace/bet-server/internal/model/entity"
)

// OrderQueryService 定义了订单查询服务的接口
type OrderQueryService interface {
	// ListOpenOrders 获取用户的当前委托
	ListOpenOrders(ctx context.Context, filter *dao.OpenOrderFilter) ([]*entity.Order, int64, error)
	// ListHistoryOrders 获取用户的历史订单
	ListHistoryOrders(ctx context.Context, filter *dao.OrderHistoryFilter) ([]*entity.OrderHistory, int64, error)
}

type orderQueryService struct {
	orderRepo        dao.OrderRepository
	orderHistoryRepo dao.OrderHistoryRepository
}

// NewOrderQueryService 的构造函数
func NewOrderQueryService(orderRepo dao.OrderRepository, orderHistoryRepo dao.OrderHistoryRepository) OrderQueryService {
	return &orderQueryService{
		orderRepo:        orderRepo,
		orderHistoryRepo: orderHistoryRepo,
	}
}

// ListOpenOrders 实现了获取当前委托的业务逻辑
func (s *orderQueryService) ListOpenOrders(ctx context.Context, filter *dao.OpenOrderFilter) ([]*entity.Order, int64, error) {
	return s.orderRepo.FindByFilters(ctx, filter)
}

// ListHistoryOrders 实现了获取历史订单的业务逻辑 (调用了新的 Repository 方法)
func (s *orderQueryService) ListHistoryOrders(ctx context.Context, filter *dao.OrderHistoryFilter) ([]*entity.OrderHistory, int64, error) {
	return s.orderHistoryRepo.FindByFilters(ctx, filter)
}
