package memery

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/hashrace/bet-server/internal/trader/engine/core"
	"github.com/hashrace/bet-server/internal/trader/engine/locker"
	"github.com/hashrace/bet-server/internal/trader/engine/memery/skiplist"
	"github.com/shopspring/decimal"
	"go.uber.org/zap"
)

// Deletable 是一个接口，统一 Bids 和 Asks 的删除操作
type Deletable interface {
	Find(score decimal.Decimal) *skiplist.SkipListNode
	DeleteByScore(score decimal.Decimal)
}

type MemeryOrderBook struct {
	pair   string
	locker locker.Locker

	Bids   *skiplist.SkipListDesc
	Asks   *skiplist.SkipList
	orders map[uint64]*orderNode

	// lastTradePrice 存储最后一次成交的价格
	lastTradePrice decimal.Decimal

	logger *zap.Logger
}

func NewMemeryOrderBook(pair string, locker locker.Locker, logger *zap.Logger) *MemeryOrderBook {
	return &MemeryOrderBook{
		pair:   pair,
		locker: locker,
		Bids:   skiplist.NewSkipListDesc(),
		Asks:   skiplist.NewSkipList(),
		orders: make(map[uint64]*orderNode),
		logger: logger,
	}
}

func (mob *MemeryOrderBook) Pair() string {
	return mob.pair
}

// Submit 处理新订单的入口
// 注意：此方法直接使用传入的 order 指针，调用方需要确保传入的 order 已经是安全的副本
// （通常通过 Engine.SubmitOrder 传入，Engine 层会创建堆上的副本）
func (mob *MemeryOrderBook) Submit(ctx context.Context, order *core.Order) ([]core.Event, error) {
	lockKey := core.LockOrderBookKey(mob.pair)
	lockValue, err := mob.locker.Lock(ctx, lockKey, 5*time.Second)
	if err != nil {
		return nil, fmt.Errorf("获取订单簿锁失败: %w", err)
	}
	defer mob.locker.Unlock(ctx, lockKey, lockValue)

	m := newMatcher(mob, order)
	return m.Match(ctx), nil
}

// cancelUnlocked 取消订单簿中的指定订单，不获取锁（需要在已持有锁的情况下调用）
// 参数:
//
//	orderID - 需要取消的订单ID
//
// 返回值:
//
//	*core.Order - 被取消的订单信息
//	error - 取消过程中可能出现的错误
func (mob *MemeryOrderBook) cancelUnlocked(orderID uint64) (*core.Order, error) {
	// 校验订单是否存在
	node, exists := mob.orders[orderID]
	if !exists {
		return nil, errors.New("订单不存在或已成交")
	}
	originalOrder := node.order

	// 从订单簿中删除订单
	delete(mob.orders, orderID)

	var list Deletable
	var pl *priceLevel
	if originalOrder.Side == core.Buy {
		list = mob.Bids
		skiplistNode := list.Find(originalOrder.Price)
		if skiplistNode != nil {
			pl = skiplistNode.Value().(*priceLevel)
		}
	} else {
		list = mob.Asks
		skiplistNode := list.Find(originalOrder.Price)
		if skiplistNode != nil {
			pl = skiplistNode.Value().(*priceLevel)
		}
	}

	if pl != nil {
		pl.removeOrder(node)
		if pl.length == 0 {
			list.DeleteByScore(originalOrder.Price)
		}
	}

	return originalOrder, nil
}

// Cancel 取消订单簿中的指定订单，实现了 O(1) 性能。
// 参数:
//
//	ctx - 上下文，用于控制请求生命周期
//	orderID - 需要取消的订单ID
//
// 返回值:
//
//	*core.Order - 被取消的订单信息
//	error - 取消过程中可能出现的错误
func (mob *MemeryOrderBook) Cancel(ctx context.Context, orderID uint64) ([]core.Event, error) {
	// 1.创建一个pair锁
	lockKey := core.LockOrderBookKey(mob.pair)
	lockValue, err := mob.locker.Lock(ctx, lockKey, 5*time.Second)
	if err != nil {
		return nil, fmt.Errorf("获取订单簿锁失败: %w", err)
	}
	defer mob.locker.Unlock(ctx, lockKey, lockValue)

	// 2. 调用内部删除方法（已持有锁）
	originalOrder, err := mob.cancelUnlocked(orderID)
	if err != nil {
		return nil, err
	}
	// 成功撤单后，可以生成一个撤单事件
	events := []core.Event{core.OrderCancelledEvent{
		ID:     orderID,
		Pair:   mob.pair,
		Side:   originalOrder.Side,
		Amount: originalOrder.Amount,
		Price:  originalOrder.Price,
	}}

	return events, nil
}

// GetLastTradePrice 获取最后一次成交的价格
func (mob *MemeryOrderBook) GetLastTradePrice(ctx context.Context) (decimal.Decimal, error) {
	// 如果从未有过成交记录，返回零值
	if mob.lastTradePrice.IsZero() {
		return decimal.Zero, errors.New("当前没有成交记录")
	}
	return mob.lastTradePrice, nil
}

// GetPriceLevels 获取买单和卖单的价格等级有序列表。
func (mob *MemeryOrderBook) GetPriceLevels(ctx context.Context, pair string) (*core.OrderBookLevels, error) {
	// 验证交易对是否匹配
	if mob.pair != pair {
		return nil, fmt.Errorf("交易对不匹配: 期望 %s, 实际 %s", mob.pair, pair)
	}

	result := &core.OrderBookLevels{
		Bids: make([]core.PriceLevel, 0),
		Asks: make([]core.PriceLevel, 0),
	}

	// 遍历买单（Bids），从高到低排序
	// SkipListDesc 的迭代器会按插入顺序遍历，由于插入时是从高到低，所以迭代器也是从高到低
	bidsIterator := mob.Bids.GetIterator()
	for bidsIterator.HasNext() {
		node := bidsIterator.Next()
		pl := node.Value().(*priceLevel)
		// 只返回总数量大于0的价格等级（过滤掉已完全成交的价格等级）
		if pl.total.GreaterThan(decimal.Zero) {
			result.Bids = append(result.Bids, core.PriceLevel{
				Price: pl.price,
				Total: pl.total,
			})
		}
	}

	// 遍历卖单（Asks），从低到高排序
	// SkipList 的迭代器会从小到大地遍历节点
	asksIterator := mob.Asks.GetIterator()
	for asksIterator.HasNext() {
		node := asksIterator.Next()
		pl := node.Value().(*priceLevel)
		// 只返回总数量大于0的价格等级（过滤掉已完全成交的价格等级）
		if pl.total.GreaterThan(decimal.Zero) {
			result.Asks = append(result.Asks, core.PriceLevel{
				Price: pl.price,
				Total: pl.total,
			})
		}
	}

	return result, nil
}

// updateLastTradePrice 更新最后一次成交价格（需要在锁保护下调用）
func (mob *MemeryOrderBook) updateLastTradePrice(price decimal.Decimal) {
	mob.lastTradePrice = price
}

// addOrder 将一个订单添加到订单簿中
// 注意：此方法直接存储传入的订单指针，调用方需要确保传入的订单已分配到堆上
// （通常通过 Submit 方法传入，Submit 会创建堆上的副本）
func (mob *MemeryOrderBook) addOrder(order *core.Order) {
	if order.Side == core.Buy {
		node := mob.Bids.Find(order.Price)
		if node != nil {
			pl := node.Value().(*priceLevel)
			orderNode := pl.addOrder(order)
			mob.orders[order.ID] = orderNode
		} else {
			pl := newPriceLevel(order.Price)
			orderNode := pl.addOrder(order)
			mob.orders[order.ID] = orderNode
			mob.Bids.Insert(order.Price, pl)
		}
	} else {
		node := mob.Asks.Find(order.Price)
		if node != nil {
			pl := node.Value().(*priceLevel)
			orderNode := pl.addOrder(order)
			mob.orders[order.ID] = orderNode
		} else {
			pl := newPriceLevel(order.Price)
			orderNode := pl.addOrder(order)
			mob.orders[order.ID] = orderNode
			mob.Asks.Insert(order.Price, pl)
		}
	}
}
