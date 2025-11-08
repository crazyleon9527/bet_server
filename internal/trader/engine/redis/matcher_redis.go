package redis

import (
	"context"
	"time"

	"github.com/hashrace/bet-server/internal/trader/engine/core"
	"github.com/redis/go-redis/v9"
	"github.com/shopspring/decimal"
)

// redisMatcherProcessor 实现 MatcherProcessor 接口，提供 redis 版本的撮合处理逻辑
type redisMatcherProcessor struct {
	book        *RedisOrderBook
	makerOrders []*core.Order
	txPipe      redis.Pipeliner
	client      redis.Cmdable
}

// newMatcher 创建一个新的撮合器实例
func newMatcher(book *RedisOrderBook, order *core.Order, client redis.Cmdable) *core.BaseMatcher {
	processor := &redisMatcherProcessor{
		book:   book,
		txPipe: client.TxPipeline(),
		client: client,
	}
	return core.NewBaseMatcher(order, processor)
}

// ProcessMatch 是核心的循环撮合算法（redis 版本）
func (p *redisMatcherProcessor) ProcessMatch(ctx context.Context, taker *core.Order, events *[]core.Event) {
	// --- 阶段一：选择对手OrderBook
	// 批量拉取所有可能匹配的对手盘订单到内存
	// fetchAllOpponentOrders 会根据订单类型自动选择合适的方法（基于数量或基于总金额）
	makerOrders, err := p.book.fetchAllOpponentOrders(ctx, taker)
	if err != nil {
		//logger.Warn(err)
		return
	}

	// 返回一个标志：true表示使用Total判断（仅市价买单），false表示使用Amount判断
	useTotal := taker.Type == core.Market && taker.Side == core.Buy

	// --- 阶段二：再计算 (Process) ---
	// 在内存中进行完整的撮合计算，生成事件和 Redis 命令
	var lastTradePrice decimal.Decimal // 记录最后一次成交价格
	for _, makerOrder := range makerOrders {
		if useTotal && taker.Total.IsZero() {
			break
		} else if !useTotal && taker.Amount.IsZero() {
			break
		}

		// 价格匹配检查
		isPriceMatch := false
		if taker.Type == core.Market {
			isPriceMatch = true
		} else if taker.Side == core.Buy && taker.Price.GreaterThanOrEqual(makerOrder.Price) {
			isPriceMatch = true
		} else if taker.Side == core.Sell && taker.Price.LessThanOrEqual(makerOrder.Price) {
			isPriceMatch = true
		}

		if !isPriceMatch {
			break // 价格不匹配，后续的更差，无需继续
		}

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

		// 保存原始数量，用于完全成交时更新价格等级总量
		originalMakerAmount := makerOrder.Amount
		makerOrder.Amount = makerOrder.Amount.Sub(tradeAmount)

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

		if makerOrder.Amount.IsZero() {
			*events = append(*events, core.OrderCompleteEvent{
				ID:   makerOrder.ID,
				Pair: makerOrder.Pair,
			})
			// 完全成交：创建临时订单对象，使用原始数量用于更新总量
			// 因为完全成交时 makerOrder.Amount 为 0，但更新总量需要原始数量
			orderForRemoval := *makerOrder
			orderForRemoval.Amount = originalMakerAmount
			p.book.removeOrder(ctx, p.txPipe, &orderForRemoval)
		} else {
			// 部分成交：传入成交数量用于更新价格等级总量
			p.book.updateOrder(ctx, p.txPipe, makerOrder, tradeAmount)
		}
	}

	// 市价单始终会完成订单，其他订单必须满足条件才算完成订单
	if useTotal && taker.Total.IsZero() || !useTotal && taker.Amount.IsZero() || taker.Type == core.Market {
		*events = append(*events, core.OrderCompleteEvent{ID: taker.ID, Pair: taker.Pair})
	}

	// 如果有成交，统一更新最后一次成交价格（只执行一次）
	if !lastTradePrice.IsZero() {
		p.book.updateLastTradePrice(ctx, p.txPipe, lastTradePrice)
	}
}

// AddOrderToBook 将订单添加到订单簿中
func (p *redisMatcherProcessor) AddOrderToBook(ctx context.Context, taker *core.Order) []core.Event {
	p.book.addOrder(ctx, p.txPipe, taker)
	return []core.Event{core.OrderCreatedEvent{
		ID:     taker.ID,
		Pair:   taker.Pair,
		Side:   taker.Side,
		Price:  taker.Price,
		Amount: taker.Amount,
	}}
}

// Flush 执行 pipeline 提交所有待处理的 Redis 操作
func (p *redisMatcherProcessor) Flush(ctx context.Context) error {
	if p.txPipe == nil {
		return nil
	}
	_, err := p.txPipe.Exec(ctx)
	return err
}
