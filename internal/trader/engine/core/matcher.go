package core

import (
	"context"

	"github.com/shopspring/decimal"
)

// MatcherProcessor 定义了不同实现（memory/redis）各自需要实现的撮合处理接口
type MatcherProcessor interface {
	// ProcessMatch 执行核心的撮合逻辑，返回撮合后的事件列表
	// 这个方法需要遍历对手盘订单簿，进行撮合计算
	// 注意：对于 Redis 实现，这个方法不应该执行 pipeline，而应该在 Flush 中统一执行
	ProcessMatch(ctx context.Context, taker *Order, events *[]Event)

	// AddOrderToBook 将订单添加到订单簿中，返回创建事件
	// 注意：对于 Redis 实现，这个方法只是将命令添加到 pipeline，不会立即执行
	AddOrderToBook(ctx context.Context, taker *Order) []Event

	// Flush 刷新并提交所有待处理的操作
	// 对于 Redis 实现，这会执行 pipeline；对于 memory 实现，可以是空实现
	Flush(ctx context.Context) error
}

// BaseMatcher 封装了撮合逻辑的公共部分
type BaseMatcher struct {
	taker     *Order
	events    []Event
	processor MatcherProcessor
}

// NewBaseMatcher 创建一个新的基础撮合器
func NewBaseMatcher(taker *Order, processor MatcherProcessor) *BaseMatcher {
	return &BaseMatcher{
		taker:     taker,
		events:    make([]Event, 0, 1),
		processor: processor,
	}
}

// Match 是撮合逻辑的统一入口
func (m *BaseMatcher) Match(ctx context.Context) []Event {
	switch m.taker.Type {
	case Limit:
		m.matchGTC(ctx)
	case Market:
		m.matchIOC(ctx)
	}

	// 在所有撮合操作完成后，统一刷新提交（对于 Redis 实现，这会执行 pipeline）
	_ = m.processor.Flush(ctx)

	return m.events
}

func (m *BaseMatcher) matchGTC(ctx context.Context) {
	m.processor.ProcessMatch(ctx, m.taker, &m.events)
	if m.taker.Amount.GreaterThan(decimal.Zero) {
		events := m.processor.AddOrderToBook(ctx, m.taker)
		m.events = append(m.events, events...)
	}
}

func (m *BaseMatcher) matchIOC(ctx context.Context) {
	m.processor.ProcessMatch(ctx, m.taker, &m.events)
}
