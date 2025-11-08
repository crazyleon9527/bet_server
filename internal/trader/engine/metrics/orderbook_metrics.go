package metrics

import (
	"context"
	"time"

	"github.com/shopspring/decimal"

	"github.com/hashrace/bet-server/internal/trader/engine/core"
)

// MetricsOrderBooker 是一个装饰器，用于为任何 OrderBooker 实现添加 Prometheus 监控
type MetricsOrderBooker struct {
	wrapped core.OrderBooker
}

// NewMetricsOrderBooker 接收具体的 orderBook，返回具体的装饰器类型
func NewMetricsOrderBooker(booker core.OrderBooker) *MetricsOrderBooker {
	return &MetricsOrderBooker{wrapped: booker}
}

func (m *MetricsOrderBooker) Pair() string {
	return m.wrapped.Pair()
}

// Submit 在调用真实的 Submit 方法前后，记录相关监控指标
func (m *MetricsOrderBooker) Submit(ctx context.Context, order *core.Order) (events []core.Event, err error) {
	// 1. 记录操作开始时间
	start := time.Now()

	// 2. 调用被包装的、真实的 Submit 方法
	events, err = m.wrapped.Submit(ctx, order)

	// 3. 计算延迟并更新 Histogram
	duration := time.Since(start).Seconds()
	MatchingLatencySeconds.WithLabelValues(order.Pair, "submit").Observe(duration)

	// 4. 更新 Counter
	OrdersProcessedTotal.WithLabelValues(order.Pair, string(order.Side)).Inc()
	for _, e := range events {
		if _, ok := e.(core.TradeEvent); ok {
			TradesTotal.WithLabelValues(order.Pair).Inc()
		}
	}

	return events, err
}

// Cancel 在调用真实的 Cancel 方法前后，记录相关监控指标
func (m *MetricsOrderBooker) Cancel(ctx context.Context, orderID uint64) ([]core.Event, error) {
	start := time.Now()
	events, err := m.wrapped.Cancel(ctx, orderID)
	duration := time.Since(start).Seconds()
	// 如果取消成功，从订单中获取 pair 信息用于记录指标
	if events != nil {
		MatchingLatencySeconds.WithLabelValues(m.wrapped.Pair(), "cancel").Observe(duration)
	}
	return events, err
}

// GetLastTradePrice 加上监控
func (m *MetricsOrderBooker) GetLastTradePrice(ctx context.Context) (price decimal.Decimal, err error) {
	return m.wrapped.GetLastTradePrice(ctx)
}

// GetPriceLevels 加上监控
func (m *MetricsOrderBooker) GetPriceLevels(ctx context.Context, pair string) (levels *core.OrderBookLevels, err error) {
	start := time.Now()
	levels, err = m.wrapped.GetPriceLevels(ctx, pair)
	duration := time.Since(start).Seconds()
	MatchingLatencySeconds.WithLabelValues(m.wrapped.Pair(), "get_price_levels").Observe(duration)
	return levels, err
}
