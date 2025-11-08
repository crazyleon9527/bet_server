package redis

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/hashrace/bet-server/internal/trader/engine/core"
	"github.com/hashrace/bet-server/internal/trader/engine/locker"
	"github.com/redis/go-redis/v9"
	"github.com/shopspring/decimal"
	"go.uber.org/zap"
)

// RedisOrderBook 是 OrderBooker 接口的 Redis 实现
type RedisOrderBook struct {
	pair   string
	locker locker.Locker

	client redis.Cmdable

	logger *zap.Logger
}

// NewRedisOrderBook 的构造函数，返回具体类型
func NewRedisOrderBook(pair string, client redis.Cmdable, locker locker.Locker, logger *zap.Logger) *RedisOrderBook {
	return &RedisOrderBook{
		pair:   pair,
		client: client,
		locker: locker,
		logger: logger,
	}
}
func (rob *RedisOrderBook) Pair() string {
	return rob.pair
}

// Submit 实现了订单的提交与撮合逻辑
// 注意：此方法直接使用传入的 order 指针，调用方需要确保传入的 order 已经是安全的副本
// （通常通过 Engine.SubmitOrder 传入，Engine 层会创建堆上的副本）
func (rob *RedisOrderBook) Submit(ctx context.Context, order *core.Order) ([]core.Event, error) {
	//获取该交易对的redis分佈式锁
	lockKey := core.LockOrderBookKey(rob.pair)
	lockValue, err := rob.locker.Lock(ctx, lockKey, 5*time.Second)
	if err != nil {
		return nil, fmt.Errorf("获取订单簿锁失败: %w", err)
	}
	defer rob.locker.Unlock(ctx, lockKey, lockValue)

	m := newMatcher(rob, order, rob.client)

	events := m.Match(ctx)
	return events, nil
}

// Cancel 实现了撤单逻辑
func (rob *RedisOrderBook) Cancel(ctx context.Context, orderID uint64) ([]core.Event, error) {
	// 1.创建一个pair 分布式锁
	lockKey := core.LockOrderBookKey(rob.pair)
	lockValue, err := rob.locker.Lock(ctx, lockKey, 5*time.Second)
	if err != nil {
		return nil, fmt.Errorf("获取订单簿锁失败: %w", err)
	}
	defer rob.locker.Unlock(ctx, lockKey, lockValue)

	// 2、校验订单是否存在
	ordersHashKey := core.OrdersHashKey(rob.pair)
	orderJSON, err := rob.client.HGet(ctx, ordersHashKey, strconv.FormatUint(orderID, 10)).Result()
	if errors.Is(err, redis.Nil) {
		return nil, errors.New("订单不存在或已成交")
	}
	if err != nil {
		return nil, fmt.Errorf("获取订单详情失败: %w", err)
	}

	var orderToCancel core.Order
	if err := json.Unmarshal([]byte(orderJSON), &orderToCancel); err != nil {
		return nil, fmt.Errorf("反序列化订单失败: %w", err)
	}

	// 3、从订单簿中删除订单，在一个事务中执行所有删除操作
	txPipe := rob.client.TxPipeline()
	rob.removeOrder(ctx, txPipe, &orderToCancel)
	if _, err := txPipe.Exec(ctx); err != nil {
		return nil, fmt.Errorf("执行撤单事务失败: %w", err)
	}

	// 成功撤单后，可以生成一个撤单事件
	events := []core.Event{core.OrderCancelledEvent{
		ID:     orderID,
		Pair:   rob.pair,
		Side:   orderToCancel.Side,
		Amount: orderToCancel.Amount,
		Price:  orderToCancel.Price,
	}}

	return events, nil
}

// GetLastTradePrice 获取最后一次成交的价格
func (rob *RedisOrderBook) GetLastTradePrice(ctx context.Context) (decimal.Decimal, error) {
	lastPriceKey := core.LastTradePriceKey(rob.pair)
	priceStr, err := rob.client.Get(ctx, lastPriceKey).Result()
	if errors.Is(err, redis.Nil) {
		return decimal.Zero, errors.New("当前没有成交记录")
	}
	if err != nil {
		return decimal.Zero, fmt.Errorf("查询最后一次成交价格失败: %w", err)
	}

	price, err := decimal.NewFromString(priceStr)
	if err != nil {
		return decimal.Zero, fmt.Errorf("解析成交价格失败: %w", err)
	}

	return price, nil
}

// GetPriceLevels 获取买单和卖单的价格等级有序列表。
func (rob *RedisOrderBook) GetPriceLevels(ctx context.Context, pair string) (*core.OrderBookLevels, error) {
	// 验证交易对是否匹配
	if rob.pair != pair {
		return nil, fmt.Errorf("交易对不匹配: 期望 %s, 实际 %s", rob.pair, pair)
	}

	result := &core.OrderBookLevels{
		Bids: make([]core.PriceLevel, 0),
		Asks: make([]core.PriceLevel, 0),
	}

	// 获取买单价格等级（从高到低排序）
	bidsBookKey := core.BidsZSetKey(pair)
	bidsPrices, err := rob.client.ZRevRange(ctx, bidsBookKey, 0, -1).Result()
	if err != nil && !errors.Is(err, redis.Nil) {
		return nil, fmt.Errorf("获取买单价格等级失败: %w", err)
	}

	if len(bidsPrices) > 0 {
		bidsLevels, err := rob.calculatePriceLevels(ctx, pair, "bid", bidsPrices)
		if err != nil {
			return nil, fmt.Errorf("计算买单价格等级失败: %w", err)
		}
		result.Bids = bidsLevels
	}

	// 获取卖单价格等级（从低到高排序）
	asksBookKey := core.AsksZSetKey(pair)
	asksPrices, err := rob.client.ZRange(ctx, asksBookKey, 0, -1).Result()
	if err != nil && !errors.Is(err, redis.Nil) {
		return nil, fmt.Errorf("获取卖单价格等级失败: %w", err)
	}

	if len(asksPrices) > 0 {
		asksLevels, err := rob.calculatePriceLevels(ctx, pair, "ask", asksPrices)
		if err != nil {
			return nil, fmt.Errorf("计算卖单价格等级失败: %w", err)
		}
		result.Asks = asksLevels
	}

	return result, nil
}

// calculatePriceLevels 计算指定价格等级列表的总订单量
// 优化版本：直接从 Redis Hash 中读取价格等级总量，避免遍历所有订单
func (rob *RedisOrderBook) calculatePriceLevels(ctx context.Context, pair, side string, prices []string) ([]core.PriceLevel, error) {
	levels := make([]core.PriceLevel, 0, len(prices))

	if len(prices) == 0 {
		return levels, nil
	}

	// 使用 Pipeline 批量从价格等级总量 Hash 中获取总量
	// Key: pricelevel_total:{pair}:{side}
	// Field: 价格字符串
	// Value: 总量字符串
	priceLevelTotalKey := core.PriceLevelTotalHashKey(pair, side)
	pipe := rob.client.Pipeline()
	totalCmds := make(map[string]*redis.StringCmd)

	for _, priceStr := range prices {
		totalCmds[priceStr] = pipe.HGet(ctx, priceLevelTotalKey, priceStr)
	}

	_, err := pipe.Exec(ctx)
	if err != nil && !errors.Is(err, redis.Nil) {
		return nil, err
	}

	// 解析总量并构建结果
	for _, priceStr := range prices {
		cmd, ok := totalCmds[priceStr]
		if !ok {
			continue
		}

		totalStr, err := cmd.Result()
		if err != nil {
			if errors.Is(err, redis.Nil) {
				// 如果 Hash 中没有该价格等级的总量，说明该价格等级没有订单或已完全成交
				continue
			}
			return nil, err
		}

		// 解析价格和总量
		price, err := decimal.NewFromString(priceStr)
		if err != nil {
			continue
		}

		total, err := decimal.NewFromString(totalStr)
		if err != nil {
			continue
		}

		// 只返回总数量大于0的价格等级（过滤掉已完全成交的价格等级）
		if total.GreaterThan(decimal.Zero) {
			levels = append(levels, core.PriceLevel{
				Price: price,
				Total: total,
			})
		}
	}

	return levels, nil
}

// updateLastTradePrice 更新最后一次成交价格（需要在事务管道中调用）
func (rob *RedisOrderBook) updateLastTradePrice(ctx context.Context, pipe redis.Pipeliner, price decimal.Decimal) {
	lastPriceKey := core.LastTradePriceKey(rob.pair)
	pipe.Set(ctx, lastPriceKey, price.String(), 0)
}

// removeOrder 从订单簿中移除一个已完全成交或被撤销的订单
func (rob *RedisOrderBook) removeOrder(ctx context.Context, pipe redis.Pipeliner, order *core.Order) {
	var bookKey, sideStr string
	if order.Side == core.Buy {
		bookKey, sideStr = core.BidsZSetKey(order.Pair), "bid"
	} else {
		bookKey, sideStr = core.AsksZSetKey(order.Pair), "ask"
	}

	priceLevelKey := core.PriceLevelListKey(order.Pair, sideStr, order.Price)
	ordersHashKey := core.OrdersHashKey(order.Pair)
	orderIDStr := strconv.FormatUint(order.ID, 10)
	priceStr := order.Price.String()

	// 定义 Lua 脚本
	// KEYS[1]: 价格队列 List Key (e.g., trader:pricelevel:{pair}:bid:123.45)
	// KEYS[2]: 订单详情 Hash Key (e.g., trader:orders:{pair})
	// KEYS[3]: 买/卖盘 Sorted Set Key (e.g., trader:orderbook:{pair}:bids)
	// KEYS[4]: 价格等级总量 Hash Key (e.g., trader:pricelevel_total:{pair}:bid)
	// ARGV[1]: 订单ID (e.g., "1001")
	// ARGV[2]: 价格 (e.g., "123.45")
	// ARGV[3]: 订单数量 (用于更新价格等级总量)
	script := `
		-- 从订单详情 Hash 中删除订单
		redis.call("HDEL", KEYS[2], ARGV[1])

		-- 从价格队列 List 中移除订单 ID
		redis.call("LREM", KEYS[1], 1, ARGV[1])

		-- 更新价格等级总量：减少订单数量
		local currentTotal = redis.call("HGET", KEYS[4], ARGV[2])
		if currentTotal then
			local newTotal = tonumber(currentTotal) - tonumber(ARGV[3])
			if newTotal > 0 then
				redis.call("HSET", KEYS[4], ARGV[2], tostring(newTotal))
			else
				-- 如果总量小于等于0，删除该字段
				redis.call("HDEL", KEYS[4], ARGV[2])
			end
		end

		-- 检查价格队列是否为空
		local len = redis.call("LLEN", KEYS[1])
		if len == 0 then
			-- 如果为空，则从 Sorted Set 中移除该价格水平
			redis.call("ZREM", KEYS[3], ARGV[2])
		end
		return 1
	`
	priceLevelTotalKey := core.PriceLevelTotalHashKey(order.Pair, sideStr)
	// 获取订单数量用于更新总量（订单在删除前必须存在）
	orderAmountStr := order.Amount.String()
	// 将脚本执行命令添加到事务管道中
	pipe.Eval(ctx, script, []string{priceLevelKey, ordersHashKey, bookKey, priceLevelTotalKey}, orderIDStr, priceStr, orderAmountStr)
}

// updateOrder 更新部分成交的订单信息到事务管道
// filledAmount: 订单已成交的数量（用于更新价格等级总量）
func (rob *RedisOrderBook) updateOrder(ctx context.Context, pipe redis.Pipeliner, order *core.Order, filledAmount decimal.Decimal) {
	ordersHashKey := core.OrdersHashKey(order.Pair)
	orderJSON, _ := json.Marshal(order)
	orderIDStr := strconv.FormatUint(order.ID, 10)

	pipe.HSet(ctx, ordersHashKey, orderIDStr, orderJSON)

	// 如果有成交，更新价格等级总量：减少成交数量
	if filledAmount.GreaterThan(decimal.Zero) {
		var sideStr string
		if order.Side == core.Buy {
			sideStr = "bid"
		} else {
			sideStr = "ask"
		}
		priceLevelTotalKey := core.PriceLevelTotalHashKey(order.Pair, sideStr)
		priceStr := order.Price.String()
		// 使用 Lua 脚本原子性更新总量，避免并发问题
		// KEYS[1]: 价格等级总量 Hash Key
		// ARGV[1]: 价格字符串
		// ARGV[2]: 减少的数量字符串
		script := `
			local currentTotal = redis.call("HGET", KEYS[1], ARGV[1])
			if currentTotal then
				local newTotal = tonumber(currentTotal) - tonumber(ARGV[2])
				if newTotal > 0 then
					redis.call("HSET", KEYS[1], ARGV[1], tostring(newTotal))
				else
					-- 如果总量小于等于0，删除该字段
					redis.call("HDEL", KEYS[1], ARGV[1])
				end
			end
			return 1
		`
		pipe.Eval(ctx, script, []string{priceLevelTotalKey}, priceStr, filledAmount.String())
	}
}

func (rob *RedisOrderBook) addOrder(ctx context.Context, pipe redis.Pipeliner, taker *core.Order) {
	if taker.Amount.IsZero() {
		return // 数量为0的订单不挂单
	}
	var bookKey, sideStr string
	if taker.Side == core.Buy {
		bookKey = core.BidsZSetKey(taker.Pair)
		sideStr = "bid"
	} else {
		bookKey = core.AsksZSetKey(taker.Pair)
		sideStr = "ask"
	}

	priceLevelKey := core.PriceLevelListKey(taker.Pair, sideStr, taker.Price)
	ordersHashKey := core.OrdersHashKey(taker.Pair)
	priceLevelTotalKey := core.PriceLevelTotalHashKey(taker.Pair, sideStr)
	orderJSON, _ := json.Marshal(taker)
	priceStr := taker.Price.String()

	pipe.HSet(ctx, ordersHashKey, strconv.FormatUint(taker.ID, 10), orderJSON)
	pipe.RPush(ctx, priceLevelKey, taker.ID)
	priceFloat, _ := taker.Price.Float64()
	pipe.ZAdd(ctx, bookKey, redis.Z{Score: priceFloat, Member: priceStr})
	// 更新价格等级总量：增加订单数量
	pipe.HIncrByFloat(ctx, priceLevelTotalKey, priceStr, taker.Amount.InexactFloat64())
}

// fetchAllOpponentOrders 用于批量拉取所有对手盘订单（统一入口）
// 根据订单类型自动选择合适的方法
func (rob *RedisOrderBook) fetchAllOpponentOrders(ctx context.Context, taker *core.Order) ([]*core.Order, error) {
	// 市价买单使用基于总金额的获取方法
	if taker.Type == core.Market && taker.Side == core.Buy {
		return rob.fetchOpponentOrdersByTotal(ctx, taker.Pair, taker.Total)
	}

	// 其他情况使用基于数量的获取方法
	var maxPrice *decimal.Decimal
	if taker.Type == core.Limit {
		maxPrice = &taker.Price
	}
	if taker.Side == core.Buy {
		return rob.fetchOpponentOrdersByAmount(ctx, taker.Pair, "ask", taker.Amount, maxPrice)
	} else {
		return rob.fetchOpponentOrdersByAmount(ctx, taker.Pair, "bid", taker.Amount, maxPrice)
	}
}

// fetchOpponentOrdersByAmount 基于数量需求获取对手盘订单（用于限价单和市价卖单）
// pair: 交易对
// side: "ask" 或 "bid"
// requiredAmount: 需要的订单数量
// maxPrice: 最大价格限制（限价单时传入，市价单时传入 nil）
func (rob *RedisOrderBook) fetchOpponentOrdersByAmount(ctx context.Context, pair, side string, requiredAmount decimal.Decimal, maxPrice *decimal.Decimal) ([]*core.Order, error) {
	var opponentBookKey string
	var priceLevelsCmd *redis.StringSliceCmd

	if side == "ask" {
		opponentBookKey = core.AsksZSetKey(pair)
		if maxPrice != nil {
			// 限价买单：获取价格 <= maxPrice 的卖单
			priceLevelsCmd = rob.client.ZRangeByScore(ctx, opponentBookKey, &redis.ZRangeBy{Min: "0", Max: maxPrice.String()})
		} else {
			// 市价买单：获取所有卖单（从低到高）
			priceLevelsCmd = rob.client.ZRange(ctx, opponentBookKey, 0, -1)
		}
	} else {
		opponentBookKey = core.BidsZSetKey(pair)
		if maxPrice != nil {
			// 限价卖单：获取价格 >= maxPrice 的买单
			priceLevelsCmd = rob.client.ZRevRangeByScore(ctx, opponentBookKey, &redis.ZRangeBy{Min: maxPrice.String(), Max: "+inf"})
		} else {
			// 市价卖单：获取所有买单（从高到低）
			priceLevelsCmd = rob.client.ZRevRange(ctx, opponentBookKey, 0, -1)
		}
	}

	priceLevelsStr, err := priceLevelsCmd.Result()
	if err != nil && !errors.Is(err, redis.Nil) {
		return nil, err
	}
	if len(priceLevelsStr) == 0 {
		return nil, redis.Nil
	}

	// 获取价格等级总量，用于按需选择价格等级
	neededPriceLevels, err := rob.selectPriceLevelsByAmount(ctx, pair, side, priceLevelsStr, requiredAmount)
	if err != nil {
		return nil, err
	}
	if len(neededPriceLevels) == 0 {
		return nil, redis.Nil
	}

	// 获取订单详情
	return rob.fetchOrdersByPriceLevels(ctx, pair, side, neededPriceLevels)
}

// fetchOpponentOrdersByTotal 基于总金额需求获取对手盘订单（用于市价买单）
// pair: 交易对
// requiredTotal: 需要的总金额
func (rob *RedisOrderBook) fetchOpponentOrdersByTotal(ctx context.Context, pair string, requiredTotal decimal.Decimal) ([]*core.Order, error) {
	opponentBookKey := core.AsksZSetKey(pair)
	// 市价买单：获取所有卖单（从低到高）
	priceLevelsCmd := rob.client.ZRange(ctx, opponentBookKey, 0, -1)

	priceLevelsStr, err := priceLevelsCmd.Result()
	if err != nil && !errors.Is(err, redis.Nil) {
		return nil, err
	}
	if len(priceLevelsStr) == 0 {
		return nil, redis.Nil
	}

	// 获取价格等级总量，用于按需选择价格等级
	neededPriceLevels, err := rob.selectPriceLevelsByTotal(ctx, pair, "ask", priceLevelsStr, requiredTotal)
	if err != nil {
		return nil, err
	}
	if len(neededPriceLevels) == 0 {
		return nil, redis.Nil
	}

	// 获取订单详情
	return rob.fetchOrdersByPriceLevels(ctx, pair, "ask", neededPriceLevels)
}

// selectPriceLevelsByAmount 根据数量需求选择需要的价格等级
func (rob *RedisOrderBook) selectPriceLevelsByAmount(ctx context.Context, pair, side string, priceLevelsStr []string, requiredAmount decimal.Decimal) ([]string, error) {
	priceLevelTotalKey := core.PriceLevelTotalHashKey(pair, side)

	// 使用 Pipeline 批量获取价格等级总量
	pipe := rob.client.Pipeline()
	totalCmds := make(map[string]*redis.StringCmd)
	for _, priceStr := range priceLevelsStr {
		totalCmds[priceStr] = pipe.HGet(ctx, priceLevelTotalKey, priceStr)
	}

	_, err := pipe.Exec(ctx)
	if err != nil && !errors.Is(err, redis.Nil) {
		return nil, err
	}

	// 按价格顺序遍历，累计数量，当累计数量满足需求时停止
	var accumulatedTotal decimal.Decimal
	neededPriceLevels := make([]string, 0)

	for _, priceStr := range priceLevelsStr {
		cmd, ok := totalCmds[priceStr]
		if !ok {
			continue
		}

		totalStr, err := cmd.Result()
		if err != nil {
			if errors.Is(err, redis.Nil) {
				continue
			}
			return nil, err
		}

		priceTotal, err := decimal.NewFromString(totalStr)
		if err != nil || !priceTotal.GreaterThan(decimal.Zero) {
			continue
		}

		neededPriceLevels = append(neededPriceLevels, priceStr)
		accumulatedTotal = accumulatedTotal.Add(priceTotal)

		// 当累计数量满足需求时，可以停止获取更多价格等级
		// 预留 1.5 倍的余量，避免边界情况
		if accumulatedTotal.GreaterThanOrEqual(requiredAmount.Mul(decimal.NewFromFloat(1.5))) {
			break
		}
	}

	// 兜底策略：如果没有找到足够的价格等级，使用所有价格等级
	if len(neededPriceLevels) == 0 {
		neededPriceLevels = priceLevelsStr
	}

	return neededPriceLevels, nil
}

// selectPriceLevelsByTotal 根据总金额需求选择需要的价格等级
func (rob *RedisOrderBook) selectPriceLevelsByTotal(ctx context.Context, pair, side string, priceLevelsStr []string, requiredTotal decimal.Decimal) ([]string, error) {
	priceLevelTotalKey := core.PriceLevelTotalHashKey(pair, side)

	// 使用 Pipeline 批量获取价格等级总量
	pipe := rob.client.Pipeline()
	totalCmds := make(map[string]*redis.StringCmd)
	for _, priceStr := range priceLevelsStr {
		totalCmds[priceStr] = pipe.HGet(ctx, priceLevelTotalKey, priceStr)
	}

	_, err := pipe.Exec(ctx)
	if err != nil && !errors.Is(err, redis.Nil) {
		return nil, err
	}

	// 按价格顺序遍历，累计总金额，当累计总金额满足需求时停止
	var accumulatedTotal decimal.Decimal
	neededPriceLevels := make([]string, 0)

	for _, priceStr := range priceLevelsStr {
		cmd, ok := totalCmds[priceStr]
		if !ok {
			continue
		}

		totalStr, err := cmd.Result()
		if err != nil {
			if errors.Is(err, redis.Nil) {
				continue
			}
			return nil, err
		}

		priceTotal, err := decimal.NewFromString(totalStr)
		if err != nil || !priceTotal.GreaterThan(decimal.Zero) {
			continue
		}

		price, err := decimal.NewFromString(priceStr)
		if err != nil {
			continue
		}

		neededPriceLevels = append(neededPriceLevels, priceStr)
		// 价格等级的总金额 = 价格 * 数量
		priceLevelTotalValue := price.Mul(priceTotal)
		accumulatedTotal = accumulatedTotal.Add(priceLevelTotalValue)

		// 当累计总金额满足需求时，可以停止获取更多价格等级
		// 预留 1.5 倍的余量，避免边界情况（比如价格变化）
		if accumulatedTotal.GreaterThanOrEqual(requiredTotal.Mul(decimal.NewFromFloat(1.5))) {
			break
		}
	}

	// 兜底策略：如果没有找到足够的价格等级，使用所有价格等级
	if len(neededPriceLevels) == 0 {
		neededPriceLevels = priceLevelsStr
	}

	return neededPriceLevels, nil
}

// fetchOrdersByPriceLevels 根据价格等级列表获取订单详情
func (rob *RedisOrderBook) fetchOrdersByPriceLevels(ctx context.Context, pair, side string, priceLevelsStr []string) ([]*core.Order, error) {
	// 使用 Pipeline 批量获取订单ID
	orderIDCmds := make(map[string]*redis.StringSliceCmd)
	pipe := rob.client.Pipeline()
	for _, priceStr := range priceLevelsStr {
		price, _ := decimal.NewFromString(priceStr)
		priceLevelKey := core.PriceLevelListKey(pair, side, price)
		orderIDCmds[priceStr] = pipe.LRange(ctx, priceLevelKey, 0, -1)
	}

	_, err := pipe.Exec(ctx)
	if err != nil {
		return nil, err
	}

	var allOrderIDs []string
	// 按照 priceLevelsStr 的顺序遍历，确保订单按价格正确排序
	for _, priceStr := range priceLevelsStr {
		if cmd, ok := orderIDCmds[priceStr]; ok {
			ids, _ := cmd.Result()
			allOrderIDs = append(allOrderIDs, ids...)
		}
	}
	if len(allOrderIDs) == 0 {
		return nil, redis.Nil
	}

	// 使用 HMGet 批量获取所有订单的详情
	ordersHashKey := core.OrdersHashKey(pair)
	orderJSONs, err := rob.client.HMGet(ctx, ordersHashKey, allOrderIDs...).Result()
	if err != nil {
		return nil, err
	}

	// 按照 allOrderIDs 的顺序构建最终结果，确保订单按价格正确排序
	makerOrders := make([]*core.Order, 0, len(orderJSONs))
	for i := 0; i < len(allOrderIDs) && i < len(orderJSONs); i++ {
		orderJSON := orderJSONs[i]
		if orderJSON == nil {
			continue
		}
		var makerOrder core.Order
		if err := json.Unmarshal([]byte(orderJSON.(string)), &makerOrder); err == nil {
			makerOrders = append(makerOrders, &makerOrder)
		}
	}
	return makerOrders, nil
}
