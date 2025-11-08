package memery

import (
	"context"
	"time"

	"github.com/hashrace/bet-server/internal/trader/engine/core"
	"github.com/hashrace/bet-server/internal/trader/engine/memery/skiplist"
	"github.com/shopspring/decimal"
)

// Iterable 是一个接口，统一 Bids 和 Asks 的遍历操作
type Iterable interface {
	GetIterator() *skiplist.Iterator
}

// memoryMatcherProcessor 实现 MatcherProcessor 接口，提供 memory 版本的撮合处理逻辑
type memoryMatcherProcessor struct {
	book *MemeryOrderBook
}

// newMatcher 创建一个新的撮合器实例
func newMatcher(book *MemeryOrderBook, order *core.Order) *core.BaseMatcher {
	processor := &memoryMatcherProcessor{book: book}
	return core.NewBaseMatcher(order, processor)
}

// ProcessMatch 是核心的循环撮合算法（memory 版本）
func (p *memoryMatcherProcessor) ProcessMatch(ctx context.Context, taker *core.Order, events *[]core.Event) {
	// 选择对手OrderBook
	var opponentBook Iterable
	if taker.Side == core.Buy {
		opponentBook = p.book.Asks
	} else {
		opponentBook = p.book.Bids
	}

	// 返回一个标志：true表示使用Total判断（仅市价买单），false表示使用Amount判断
	useTotal := taker.Type == core.Market && taker.Side == core.Buy

	var lastTradePrice decimal.Decimal // 记录最后一次成交价格
	iterator := opponentBook.GetIterator()
	for iterator.HasNext() {
		if useTotal && taker.Total.IsZero() {
			break
		} else if !useTotal && taker.Amount.IsZero() {
			break
		}

		makerNode := iterator.Next()
		priceLevel := makerNode.Value().(*priceLevel)

		isPriceMatch := false
		if taker.Type == core.Market {
			isPriceMatch = true
		} else if taker.Side == core.Buy && taker.Price.GreaterThanOrEqual(priceLevel.price) {
			isPriceMatch = true
		} else if taker.Side == core.Sell && taker.Price.LessThanOrEqual(priceLevel.price) {
			isPriceMatch = true
		}

		if !isPriceMatch {
			break
		}

		currentOrderNode := priceLevel.head
		for currentOrderNode != nil {
			if useTotal && taker.Total.IsZero() {
				break
			} else if !useTotal && taker.Amount.IsZero() {
				break
			}
			makerOrder := currentOrderNode.order
			var tradeAmount decimal.Decimal
			if useTotal {
				// 使用总金额除以价格，得到最大可成交数量
				maxMatchAmount := taker.Total.Div(makerOrder.Price).Truncate(0)
				tradeAmount = decimal.Min(maxMatchAmount, makerOrder.Amount)
				taker.Total = taker.Total.Sub(tradeAmount.Mul(makerOrder.Price))
			} else {
				// 使用剩余数量
				tradeAmount = decimal.Min(taker.Amount, makerOrder.Amount)
				taker.Amount = taker.Amount.Sub(tradeAmount)
			}
			makerOrder.Amount = makerOrder.Amount.Sub(tradeAmount)
			// 更新价格等级的总数量
			priceLevel.total = priceLevel.total.Sub(tradeAmount)

			tradePrice := makerOrder.Price
			// 记录最后一次成交价格（循环结束后统一更新）
			lastTradePrice = tradePrice

			*events = append(*events, core.TradeEvent{
				Pair:      taker.Pair,
				MakerID:   makerOrder.ID,
				TakerID:   taker.ID,
				Price:     tradePrice,
				Amount:    tradeAmount,
				Timestamp: uint64(time.Now().UnixMilli()),
			})

			nextNode := currentOrderNode.next
			if makerOrder.Amount.IsZero() {
				*events = append(*events, core.OrderCompleteEvent{
					ID:   makerOrder.ID,
					Pair: makerOrder.Pair,
				})
				// 使用内部删除方法，因为已经持有锁（在Submit方法中获取的）
				p.book.cancelUnlocked(makerOrder.ID)
			}
			currentOrderNode = nextNode
		}
	}

	if useTotal && taker.Total.IsZero() || !useTotal && taker.Amount.IsZero() {
		*events = append(*events, core.OrderCompleteEvent{ID: taker.ID, Pair: taker.Pair})
	}

	// 如果有成交，统一更新最后一次成交价格（只执行一次）
	if !lastTradePrice.IsZero() {
		p.book.updateLastTradePrice(lastTradePrice)
	}
}

// AddOrderToBook 将订单添加到订单簿中
func (p *memoryMatcherProcessor) AddOrderToBook(ctx context.Context, taker *core.Order) []core.Event {
	p.book.addOrder(taker)
	return []core.Event{core.OrderCreatedEvent{
		ID:     taker.ID,
		Pair:   taker.Pair,
		Side:   taker.Side,
		Price:  taker.Price,
		Amount: taker.Amount,
	}}
}

// Flush 对于 memory 实现是空操作，因为所有操作都是立即执行的
func (p *memoryMatcherProcessor) Flush(ctx context.Context) error {
	return nil
}
