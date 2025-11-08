package redis

import (
	"context"
	"encoding/json"
	"strconv"
	"testing"

	"github.com/hashrace/bet-server/internal/trader/engine/core"
	locker2 "github.com/hashrace/bet-server/internal/trader/engine/locker"
	"github.com/redis/go-redis/v9"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

// setupOrderBooker 是一个测试辅助函数，用于初始化测试所需的环境。
// 它会创建一个连接到测试 Redis 数据库的 orderBooker 实例，
// 并返回一个 teardown 函数，用于在测试结束后清理数据。
func setupOrderBooker(t *testing.T, pair string) (core.OrderBooker, *redis.Client, func()) {
	testRedisDB := 9
	redisClient := redis.NewClient(&redis.Options{
		Addr: "127.0.0.1:6379",
		DB:   testRedisDB,
	})

	// 确认 Redis 连接正常
	err := redisClient.Ping(context.Background()).Err()
	require.NoError(t, err, "无法连接到测试 Redis 数据库")

	// 创建测试所需的依赖
	logger, _ := zap.NewDevelopment()
	locker := locker2.NewRedisLocker(redisClient)
	orderBooker := NewRedisOrderBook(pair, redisClient, locker, logger)

	// teardown 函数会在每个测试执行完毕后被调用
	teardown := func() {
		// 清空当前测试使用的 Redis 库（仅DB testRedisDB，不会影响其他库）
		err := redisClient.FlushDB(context.Background()).Err()
		require.NoError(t, err, "只清理当前测试数据库(DB %d)失败", testRedisDB)
		redisClient.Close()
	}

	return orderBooker, redisClient, teardown
}

// TestRedisOrderBook_Submit_NewBuyOrder 测试向一个空的订单簿提交一个新的限价买单的场景
func TestRedisOrderBook_Submit_NewBuyOrder(t *testing.T) {
	// --- 1. Arrange (设置) ---
	// 初始化测试环境，并注册清理函数
	ctx := context.Background()
	pair := "PAIR1"
	orderBooker, redisClient, teardown := setupOrderBooker(t, pair)
	t.Cleanup(teardown)

	// 定义一个要提交的订单
	order := &core.Order{
		ID:     1001,
		Pair:   pair,
		Side:   core.Buy,
		Type:   core.Limit,
		Price:  decimal.NewFromFloat(50000.50),
		Amount: decimal.NewFromFloat(1.5),
	}

	// --- 2. Act (执行) ---
	// 执行我们想要测试的核心逻辑：提交订单
	events, err := orderBooker.Submit(ctx, order)

	// --- 3. Assert (验证) ---
	// 验证 Go 代码的返回结果
	require.NoError(t, err, "提交订单时不应产生错误")
	require.Len(t, events, 1, "应返回一个订单创建事件")

	createdEvent, ok := events[0].(core.OrderCreatedEvent)
	require.True(t, ok, "返回的事件类型应为 OrderCreatedEvent")
	require.Equal(t, order.ID, createdEvent.ID, "事件中的订单ID应匹配")
	require.Equal(t, order.Amount, createdEvent.Amount, "事件中的订单数量应匹配")
	require.Equal(t, order.Price, createdEvent.Price, "事件中的订单价格应匹配")

	// 验证 Redis 中的状态是否正确
	t.Run("验证 Redis 状态", func(t *testing.T) {
		// 验证 1: 订单详情是否存在于 Hash 中
		ordersHashKey := core.OrdersHashKey(pair)
		orderIDStr := strconv.FormatUint(order.ID, 10)
		orderJSON, err := redisClient.HGet(ctx, ordersHashKey, orderIDStr).Result()
		require.NoError(t, err)
		var storedOrder core.Order
		err = json.Unmarshal([]byte(orderJSON), &storedOrder)
		require.NoError(t, err)
		require.Equal(t, order.Amount, storedOrder.Amount, "Hash 中存储的订单数量应正确")

		// 验证 2: 订单 ID 是否存在于正确的价格队列 List 中
		priceLevelKey := core.PriceLevelListKey(pair, "bid", order.Price)
		orderIDs, err := redisClient.LRange(ctx, priceLevelKey, 0, -1).Result()
		require.NoError(t, err)
		require.Len(t, orderIDs, 1, "价格队列中应只有一个订单")
		require.Equal(t, orderIDStr, orderIDs[0], "价格队列中的订单ID应正确")

		// 验证 3: 价格是否存在于买盘 Sorted Set 中
		bidsZSetKey := core.BidsZSetKey(pair)
		priceStr := order.Price.String()
		score, err := redisClient.ZScore(ctx, bidsZSetKey, priceStr).Result()
		require.NoError(t, err, "买盘中应能找到该价格")
		expectedScore, _ := order.Price.Float64()
		require.Equal(t, expectedScore, score, "买盘中该价格的分数应正确")
	})
}

// TestRedisOrderBook_Submit_FullMatch 测试一个限价单卖单与一个已存在的订单完全成交的场景
func TestRedisOrderBook_Submit_FullMatch(t *testing.T) {
	// --- 1. Arrange (设置) ---
	ctx := context.Background()
	pair := "PAIR1"
	orderBooker, redisClient, teardown := setupOrderBooker(t, pair)
	t.Cleanup(teardown)

	// 步骤 A: 先提交一个买单 (订单1)，为撮合做准备
	makerOrder := &core.Order{
		ID:     1001,
		Pair:   pair,
		Side:   core.Buy,
		Type:   core.Limit,
		Price:  decimal.NewFromFloat(50000.50),
		Amount: decimal.NewFromFloat(1.5),
	}
	_, err := orderBooker.Submit(ctx, makerOrder)
	require.NoError(t, err, "准备 订单1 时不应出错")

	// 步骤 B: 定义一个将要提交的、与 订单1 完全匹配的卖单 (Taker 订单)
	takerOrder := &core.Order{
		ID:     1002,
		Pair:   pair,
		Side:   core.Sell,
		Type:   core.Limit,
		Price:  decimal.NewFromFloat(50000.50), // 价格匹配
		Amount: decimal.NewFromFloat(1.5),      // 数量匹配
	}

	// --- 2. Act (执行) ---
	// 执行核心逻辑：提交 Taker 订单，触发撮合
	events, err := orderBooker.Submit(ctx, takerOrder)

	// --- 3. Assert (验证) ---
	// 验证 Go 代码的返回结果
	require.NoError(t, err, "提交 Taker 订单进行撮合时不应出错")
	require.Len(t, events, 3, "完全撮合应返回3个事件 (Trade, Maker Filled, Taker Filled)")

	// 验证事件 1: TradeEvent
	tradeEvent, ok := events[0].(core.TradeEvent)
	require.True(t, ok, "第一个事件应为 TradeEvent")
	require.Equal(t, makerOrder.ID, tradeEvent.MakerID)
	require.Equal(t, takerOrder.ID, tradeEvent.TakerID)
	require.Equal(t, makerOrder.Price, tradeEvent.Price, "成交价格应以 订单1 为准")
	require.Equal(t, makerOrder.Amount, tradeEvent.Amount, "成交数量应为订单的全部数量")

	// 验证事件 2 & 3: OrderCompleteEvent
	// (顺序可能不固定，我们分别检查)
	filledEventCount := 0
	for _, e := range events {
		if filledEvent, ok := e.(core.OrderCompleteEvent); ok {
			filledEventCount++
			// 验证被完全成交的订单ID是否是 Maker 或 Taker 之一
			isMakerOrTaker := filledEvent.ID == makerOrder.ID || filledEvent.ID == takerOrder.ID
			require.True(t, isMakerOrTaker, "完全成交事件的ID必须是参与交易的订单ID之一")
		}
	}
	require.Equal(t, 2, filledEventCount, "应有两个 OrderCompleteEvent 事件")

	// 验证 Redis 中的状态是否被彻底清理
	t.Run("验证 Redis 状态清理", func(t *testing.T) {
		// 验证 1: 两个订单都应从 Hash 中被删除
		ordersHashKey := core.OrdersHashKey(pair)
		makerIDStr := strconv.FormatUint(makerOrder.ID, 10)
		takerIDStr := strconv.FormatUint(takerOrder.ID, 10)
		data, err := redisClient.HGet(ctx, ordersHashKey, makerIDStr).Result()
		require.ErrorIs(t, err, redis.Nil, "订单1 应从 Hash 中被删除")
		require.Empty(t, data)

		data, err = redisClient.HGet(ctx, ordersHashKey, takerIDStr).Result()
		require.ErrorIs(t, err, redis.Nil, "Taker 订单不应被写入 Hash")
		require.Empty(t, data)

		// 验证 2: 价格队列 List 应该变为空并可能已被删除
		priceLevelKey := core.PriceLevelListKey(pair, "bid", makerOrder.Price)
		count, err := redisClient.Exists(ctx, priceLevelKey).Result()
		require.NoError(t, err)
		require.Equal(t, int64(0), count, "价格队列 List 应该已被删除")

		// 验证 3: 价格应从买盘 Sorted Set 中被删除
		bidsZSetKey := core.BidsZSetKey(pair)
		priceStr := makerOrder.Price.String()
		_, err = redisClient.ZScore(ctx, bidsZSetKey, priceStr).Result()
		require.ErrorIs(t, err, redis.Nil, "价格应从买盘 ZSET 中被删除")
	})
}

// TestRedisOrderBook_Submit_DifferentPairs_NoMatch 测试两个不同pair的订单不应成交的场景
func TestRedisOrderBook_Submit_DifferentPairs_NoMatch(t *testing.T) {
	// --- 1. Arrange (设置) ---
	ctx := context.Background()
	pair1 := "PAIR1"
	pair2 := "PAIR2"

	// 为第一个pair创建订单簿
	orderBooker1, redisClient1, teardown1 := setupOrderBooker(t, pair1)
	t.Cleanup(teardown1)

	// 为第二个pair创建订单簿
	orderBooker2, redisClient2, teardown2 := setupOrderBooker(t, pair2)
	t.Cleanup(teardown2)

	// 步骤 A: 在 pair1 中提交一个买单
	order1 := &core.Order{
		ID:     1001,
		Pair:   pair1,
		Side:   core.Buy,
		Type:   core.Limit,
		Price:  decimal.NewFromFloat(50000.50),
		Amount: decimal.NewFromFloat(1.5),
	}
	_, err := orderBooker1.Submit(ctx, order1)
	require.NoError(t, err, "准备 pair1 中的订单1 时不应出错")

	// 步骤 B: 在 pair2 中提交一个完全匹配的卖单（但pair不同，不应成交）
	takerOrder := &core.Order{
		ID:     1002,
		Pair:   pair2, // 不同的pair
		Side:   core.Sell,
		Type:   core.Limit,
		Price:  decimal.NewFromFloat(50000.50), // 价格匹配
		Amount: decimal.NewFromFloat(1.5),      // 数量匹配
	}

	// --- 2. Act (执行) ---
	// 执行核心逻辑：在 pair2 中提交订单，不应该与 pair1 中的订单成交
	events, err := orderBooker2.Submit(ctx, takerOrder)

	// --- 3. Assert (验证) ---
	// 验证 Go 代码的返回结果
	require.NoError(t, err, "提交 Taker 订单时不应出错")
	// 因为 pair 不同，不应该成交，应该只返回一个 OrderCreatedEvent（挂单）
	require.Len(t, events, 1, "不同pair的订单不应成交，应只返回一个订单创建事件")

	createdEvent, ok := events[0].(core.OrderCreatedEvent)
	require.True(t, ok, "返回的事件类型应为 OrderCreatedEvent")
	require.Equal(t, takerOrder.ID, createdEvent.ID, "事件中的订单ID应匹配")
	require.Equal(t, takerOrder.Amount, createdEvent.Amount, "事件中的订单数量应匹配")
	require.Equal(t, takerOrder.Price, createdEvent.Price, "事件中的订单价格应匹配")

	// 验证不应该有 TradeEvent
	hasTradeEvent := false
	for _, e := range events {
		if _, ok := e.(core.TradeEvent); ok {
			hasTradeEvent = true
			break
		}
	}
	require.False(t, hasTradeEvent, "不同pair的订单不应产生TradeEvent")

	// 验证 Redis 状态：两个订单应该分别存储在不同的pair中
	t.Run("验证 Redis 状态隔离", func(t *testing.T) {
		// 验证 pair1 中的订单1 仍然存在
		ordersHashKey1 := core.OrdersHashKey(pair1)
		order1IDStr := strconv.FormatUint(order1.ID, 10)
		order1JSON, err := redisClient1.HGet(ctx, ordersHashKey1, order1IDStr).Result()
		require.NoError(t, err, "pair1 中的订单1 应该仍然存在于 Hash 中")
		var storedOrder1 core.Order
		err = json.Unmarshal([]byte(order1JSON), &storedOrder1)
		require.NoError(t, err)
		require.Equal(t, order1.Amount, storedOrder1.Amount, "pair1 中的订单1 数量应保持不变")

		// 验证 pair2 中的 taker 订单存在
		ordersHashKey2 := core.OrdersHashKey(pair2)
		takerIDStr := strconv.FormatUint(takerOrder.ID, 10)
		takerJSON, err := redisClient2.HGet(ctx, ordersHashKey2, takerIDStr).Result()
		require.NoError(t, err, "pair2 中的 Taker 订单应该存在于 Hash 中")
		var storedTakerOrder core.Order
		err = json.Unmarshal([]byte(takerJSON), &storedTakerOrder)
		require.NoError(t, err)
		require.Equal(t, takerOrder.Amount, storedTakerOrder.Amount, "pair2 中的 Taker 订单数量应正确")

		// 验证 pair2 中的订单不在 pair1 的订单簿中
		_, err = redisClient1.HGet(ctx, ordersHashKey1, takerIDStr).Result()
		require.ErrorIs(t, err, redis.Nil, "pair2 中的订单不应出现在 pair1 的 Hash 中")

		// 验证 pair1 中的订单不在 pair2 的订单簿中
		_, err = redisClient2.HGet(ctx, ordersHashKey2, order1IDStr).Result()
		require.ErrorIs(t, err, redis.Nil, "pair1 中的订单不应出现在 pair2 的 Hash 中")
	})

	// 验证订单1仍然在pair1的订单簿中
	cancelledOrder1, err := orderBooker1.Cancel(ctx, order1.ID)
	require.NoError(t, err, "pair1 中的订单1 应该仍然存在，可以撤销")
	require.NotNil(t, cancelledOrder1)
	require.Equal(t, order1.ID, cancelledOrder1.ID)

	// 验证taker订单在pair2的订单簿中
	cancelledTakerOrder, err := orderBooker2.Cancel(ctx, takerOrder.ID)
	require.NoError(t, err, "pair2 中的 Taker 订单应该存在，可以撤销")
	require.NotNil(t, cancelledTakerOrder)
	require.Equal(t, takerOrder.ID, cancelledTakerOrder.ID)

}

// TestRedisOrderBook_Submit_TakerSellPriceTooLow_NoMatch 测试taker卖单的预期价格低于50000.50，无法成交的场景
func TestRedisOrderBook_Submit_TakerSellPriceTooLow_NoMatch(t *testing.T) {
	// --- 1. Arrange (设置) ---
	ctx := context.Background()
	pair := "PAIR1"
	orderBooker, redisClient, teardown := setupOrderBooker(t, pair)
	t.Cleanup(teardown)

	// 步骤 A: 先提交一个买单 (订单1)，价格为 50000.50
	order1 := &core.Order{
		ID:     1001,
		Pair:   pair,
		Side:   core.Buy,
		Type:   core.Limit,
		Price:  decimal.NewFromFloat(50000.50),
		Amount: decimal.NewFromFloat(1.5),
	}

	_, err := orderBooker.Submit(ctx, order1)
	require.NoError(t, err, "准备 订单1 时不应出错")

	// 步骤 B: 定义一个卖单 (Taker 订单)，预期价格低于 50000.50，无法成交
	// 注意：为了实现无法成交，taker 卖单的价格必须 > maker 买单的价格
	// 即：taker 卖单价格 > 50000.50 时，无法成交（卖单价格必须 <= 买单价格才能成交）
	takerOrder := &core.Order{
		ID:     1002,
		Pair:   pair,
		Side:   core.Sell,
		Type:   core.Limit,
		Price:  decimal.NewFromFloat(50001.00), // 价格高于订单1的50000.50，无法成交（卖单价格必须 <= 买单价格才能成交）
		Amount: decimal.NewFromFloat(1.5),
	}

	// --- 2. Act (执行) ---
	// 执行核心逻辑：提交 Taker 订单，由于价格限制应无法成交
	events, err := orderBooker.Submit(ctx, takerOrder)

	// --- 3. Assert (验证) ---
	// 验证 Go 代码的返回结果
	require.NoError(t, err, "提交 Taker 订单时不应出错")
	// 由于无法成交，应该只返回一个 OrderCreatedEvent（挂单）
	require.Len(t, events, 1, "无法成交时应只返回一个 OrderCreatedEvent 事件")

	// 验证事件类型：应为 OrderCreatedEvent（订单被挂入订单簿）
	createdEvent, ok := events[0].(core.OrderCreatedEvent)
	require.True(t, ok, "返回的事件类型应为 OrderCreatedEvent")
	require.Equal(t, takerOrder.ID, createdEvent.ID, "事件中的订单ID应匹配")
	require.Equal(t, takerOrder.Amount, createdEvent.Amount, "事件中的订单数量应匹配")
	require.Equal(t, takerOrder.Price, createdEvent.Price, "事件中的订单价格应匹配")

	// 验证不应该有 TradeEvent
	hasTradeEvent := false
	for _, e := range events {
		if _, ok := e.(core.TradeEvent); ok {
			hasTradeEvent = true
			break
		}
	}
	require.False(t, hasTradeEvent, "预期价格低于限制时不应产生 TradeEvent")

	// 验证 Redis 状态：两个订单都应该在订单簿中（未被成交）
	t.Run("验证 Redis 状态", func(t *testing.T) {
		ordersHashKey := core.OrdersHashKey(pair)
		order1IDStr := strconv.FormatUint(order1.ID, 10)
		takerIDStr := strconv.FormatUint(takerOrder.ID, 10)

		// 验证订单1仍然存在于 Hash 中
		order1JSON, err := redisClient.HGet(ctx, ordersHashKey, order1IDStr).Result()
		require.NoError(t, err, "订单1 应该仍然存在于 Hash 中")
		var storedOrder1 core.Order
		err = json.Unmarshal([]byte(order1JSON), &storedOrder1)
		require.NoError(t, err)
		require.Equal(t, order1.Amount, storedOrder1.Amount, "订单1 的数量应保持不变")

		// 验证 taker 订单也存在于 Hash 中
		takerJSON, err := redisClient.HGet(ctx, ordersHashKey, takerIDStr).Result()
		require.NoError(t, err, "Taker 订单应该存在于 Hash 中")
		var storedTakerOrder core.Order
		err = json.Unmarshal([]byte(takerJSON), &storedTakerOrder)
		require.NoError(t, err)
		require.Equal(t, takerOrder.Amount, storedTakerOrder.Amount, "Taker 订单数量应正确")
	})

	// 验证订单1仍然在订单簿中（未被成交）
	cancelledOrder1, err := orderBooker.Cancel(ctx, order1.ID)
	require.NoError(t, err, "订单1 应该仍然存在，可以撤销")
	require.NotNil(t, cancelledOrder1)
	require.Equal(t, order1.ID, cancelledOrder1.ID)

	// 验证 taker 订单也在订单簿中（未被成交）
	cancelledTakerOrder, err := orderBooker.Cancel(ctx, takerOrder.ID)
	require.NoError(t, err, "Taker 订单应该存在，可以撤销")
	require.NotNil(t, cancelledTakerOrder)
	require.Equal(t, takerOrder.ID, cancelledTakerOrder.ID)
}

// TestRedisOrderBook_Submit_TakerBuyPriceTooLow_NoMatch 测试taker买单的预期价格低于50000.50，无法成交的场景
func TestRedisOrderBook_Submit_TakerBuyPriceTooLow_NoMatch(t *testing.T) {
	// --- 1. Arrange (设置) ---
	ctx := context.Background()
	pair := "PAIR1"
	orderBooker, redisClient, teardown := setupOrderBooker(t, pair)
	t.Cleanup(teardown)

	// 步骤 A: 先提交一个卖单 (订单1)，价格为 50000.50
	order1 := &core.Order{
		ID:     1001,
		Pair:   pair,
		Side:   core.Sell,
		Type:   core.Limit,
		Price:  decimal.NewFromFloat(50000.50),
		Amount: decimal.NewFromFloat(1.5),
	}

	_, err := orderBooker.Submit(ctx, order1)
	require.NoError(t, err, "准备 订单1 时不应出错")

	// 步骤 B: 定义一个买单 (Taker 订单)，预期价格低于 50000.50，无法成交
	// 注意：为了实现无法成交，taker 买单的价格必须 < maker 卖单的价格
	// 即：taker 买单价格 < 50000.50 时，无法成交（买单价格必须 >= 卖单价格才能成交）
	takerOrder := &core.Order{
		ID:     1002,
		Pair:   pair,
		Side:   core.Buy,
		Type:   core.Limit,
		Price:  decimal.NewFromFloat(50000.00), // 价格低于订单1的50000.50，无法成交（买单价格必须 >= 卖单价格才能成交）
		Amount: decimal.NewFromFloat(1.5),
	}

	// --- 2. Act (执行) ---
	// 执行核心逻辑：提交 Taker 订单，由于价格限制应无法成交
	events, err := orderBooker.Submit(ctx, takerOrder)

	// --- 3. Assert (验证) ---
	// 验证 Go 代码的返回结果
	require.NoError(t, err, "提交 Taker 订单时不应出错")
	// 由于无法成交，应该只返回一个 OrderCreatedEvent（挂单）
	require.Len(t, events, 1, "无法成交时应只返回一个 OrderCreatedEvent 事件")

	// 验证事件类型：应为 OrderCreatedEvent（订单被挂入订单簿）
	createdEvent, ok := events[0].(core.OrderCreatedEvent)
	require.True(t, ok, "返回的事件类型应为 OrderCreatedEvent")
	require.Equal(t, takerOrder.ID, createdEvent.ID, "事件中的订单ID应匹配")
	require.Equal(t, takerOrder.Amount, createdEvent.Amount, "事件中的订单数量应匹配")
	require.Equal(t, takerOrder.Price, createdEvent.Price, "事件中的订单价格应匹配")

	// 验证不应该有 TradeEvent
	hasTradeEvent := false
	for _, e := range events {
		if _, ok := e.(core.TradeEvent); ok {
			hasTradeEvent = true
			break
		}
	}
	require.False(t, hasTradeEvent, "预期价格低于限制时不应产生 TradeEvent")

	// 验证 Redis 状态：两个订单都应该在订单簿中（未被成交）
	t.Run("验证 Redis 状态", func(t *testing.T) {
		ordersHashKey := core.OrdersHashKey(pair)
		order1IDStr := strconv.FormatUint(order1.ID, 10)
		takerIDStr := strconv.FormatUint(takerOrder.ID, 10)

		// 验证订单1仍然存在于 Hash 中
		order1JSON, err := redisClient.HGet(ctx, ordersHashKey, order1IDStr).Result()
		require.NoError(t, err, "订单1 应该仍然存在于 Hash 中")
		var storedOrder1 core.Order
		err = json.Unmarshal([]byte(order1JSON), &storedOrder1)
		require.NoError(t, err)
		require.Equal(t, order1.Amount, storedOrder1.Amount, "订单1 的数量应保持不变")

		// 验证 taker 订单也存在于 Hash 中
		takerJSON, err := redisClient.HGet(ctx, ordersHashKey, takerIDStr).Result()
		require.NoError(t, err, "Taker 订单应该存在于 Hash 中")
		var storedTakerOrder core.Order
		err = json.Unmarshal([]byte(takerJSON), &storedTakerOrder)
		require.NoError(t, err)
		require.Equal(t, takerOrder.Amount, storedTakerOrder.Amount, "Taker 订单数量应正确")
	})

	// 验证订单1仍然在订单簿中（未被成交）
	cancelledOrder1, err := orderBooker.Cancel(ctx, order1.ID)
	require.NoError(t, err, "订单1 应该仍然存在，可以撤销")
	require.NotNil(t, cancelledOrder1)
	require.Equal(t, order1.ID, cancelledOrder1.ID)

	// 验证 taker 订单也在订单簿中（未被成交）
	cancelledTakerOrder, err := orderBooker.Cancel(ctx, takerOrder.ID)
	require.NoError(t, err, "Taker 订单应该存在，可以撤销")
	require.NotNil(t, cancelledTakerOrder)
	require.Equal(t, takerOrder.ID, cancelledTakerOrder.ID)
}

// TestRedisOrderBook_Submit_PartialMatch 测试一个限价单部分成交一个已存订单的场景1:taker订单Amount小于订单1
func TestRedisOrderBook_Submit_PartialMatch(t *testing.T) {
	// --- 1. Arrange (设置) ---
	ctx := context.Background()
	pair := "PAIR2"
	orderBooker, redisClient, teardown := setupOrderBooker(t, pair)
	t.Cleanup(teardown)

	// 步骤 A: 先提交一个较大的买单 (订单1)
	order1 := &core.Order{
		ID:     2001,
		Pair:   pair,
		Side:   core.Buy,
		Type:   core.Limit,
		Price:  decimal.NewFromInt(3000),
		Amount: decimal.NewFromInt(10), // 总共 10 个
	}
	// 保存 订单1 的原始数量（订单成交后会被修改）
	order1Amount := order1.Amount

	_, err := orderBooker.Submit(ctx, order1)
	require.NoError(t, err, "准备 订单1 时不应出错")

	// 步骤 B: 定义一个较小的、价格匹配的卖单 (Taker 订单)
	takerOrder := &core.Order{
		ID:     2002,
		Pair:   pair,
		Side:   core.Sell,
		Type:   core.Limit,
		Price:  decimal.NewFromInt(3000),
		Amount: decimal.NewFromInt(3), // 只卖 3 个
	}
	// 保存 taker 订单的原始数量（订单成交后会被修改）
	takerAmount := takerOrder.Amount

	// --- 2. Act (执行) ---
	// 提交 Taker 订单，触发部分撮合
	events, err := orderBooker.Submit(ctx, takerOrder)

	// --- 3. Assert (验证) ---
	// 验证 Go 代码的返回结果
	require.NoError(t, err, "提交 Taker 订单进行部分撮合时不应出错")
	require.Len(t, events, 2, "部分撮合应返回2个事件 (Trade, Taker Filled)")

	// 验证事件 1: TradeEvent
	tradeEvent, ok := events[0].(core.TradeEvent)
	require.True(t, ok, "第一个事件应为 TradeEvent")
	require.Equal(t, order1.ID, tradeEvent.MakerID)
	require.Equal(t, takerOrder.ID, tradeEvent.TakerID)
	require.Equal(t, takerAmount, tradeEvent.Amount, "成交数量应等于 Taker 订单的数量") // 成交 3 个

	// 验证事件 2: OrderCompleteEvent
	// 只有 Taker 订单被完全成交了
	filledEvent, ok := events[1].(core.OrderCompleteEvent)
	require.True(t, ok, "第二个事件应为 OrderCompleteEvent")
	require.Equal(t, takerOrder.ID, filledEvent.ID, "被完全成交的应是 Taker 订单")

	// 验证 Redis 中的状态
	t.Run("验证 Redis 状态更新", func(t *testing.T) {
		ordersHashKey := core.OrdersHashKey(pair)
		makerIDStr := strconv.FormatUint(order1.ID, 10)
		takerIDStr := strconv.FormatUint(takerOrder.ID, 10)

		// 验证 1: Taker 订单应从 Hash 中被删除
		_, err := redisClient.HGet(ctx, ordersHashKey, takerIDStr).Result()
		require.ErrorIs(t, err, redis.Nil, "Taker 订单应从 Hash 中被删除")

		// 验证 2: 订单1 应依然存在于 Hash 中，并且数量被更新
		makerJSON, err := redisClient.HGet(ctx, ordersHashKey, makerIDStr).Result()
		require.NoError(t, err, "订单1 应依然存在于 Hash 中")

		var updatedMakerOrder core.Order
		err = json.Unmarshal([]byte(makerJSON), &updatedMakerOrder)
		require.NoError(t, err)

		// 核心验证：检查剩余数量是否正确 (10 - 3 = 7)
		expectedRemainingAmount := order1Amount.Sub(takerAmount)
		require.True(t, expectedRemainingAmount.Equal(updatedMakerOrder.Amount), "订单1 的剩余数量应被正确更新")

		// 验证 3: 订单1 的 ID 应依然存在于价格队列 List 中
		priceLevelKey := core.PriceLevelListKey(pair, "bid", order1.Price)
		orderIDs, err := redisClient.LRange(ctx, priceLevelKey, 0, -1).Result()
		require.NoError(t, err)
		require.Contains(t, orderIDs, makerIDStr, "订单1  ID 应依然在价格队列中")
	})
}

// TestRedisOrderBook_Submit_TakerOrderLargerThanMaker 测试一个限价单部分成交一个已存订单的场景2:taker订单Amount大于订单1
func TestRedisOrderBook_Submit_TakerOrderLargerThanMaker(t *testing.T) {
	// --- 1. Arrange (设置) ---
	ctx := context.Background()
	pair := "PAIR1"
	orderBooker, redisClient, teardown := setupOrderBooker(t, pair)
	t.Cleanup(teardown)

	// 步骤 A: 先提交一个较小的买单 (订单1)
	order1 := &core.Order{
		ID:     2003,
		Pair:   pair,
		Side:   core.Buy,
		Type:   core.Limit,
		Price:  decimal.NewFromInt(3000),
		Amount: decimal.NewFromInt(10), // 总共 10 个
	}
	// 保存 订单1 的原始数量（订单成交后会被修改）
	order1Amount := order1.Amount

	_, err := orderBooker.Submit(ctx, order1)
	require.NoError(t, err, "准备 订单1 时不应出错")

	// 步骤 B: 定义一个较大的、价格匹配的卖单 (Taker 订单)
	takerOrder := &core.Order{
		ID:     2004,
		Pair:   pair,
		Side:   core.Sell,
		Type:   core.Limit,
		Price:  decimal.NewFromInt(3000),
		Amount: decimal.NewFromInt(15), // 卖 15 个，大于 订单1 的数量
	}
	// 保存 taker 订单的原始数量（订单成交后会被修改）
	takerAmount := takerOrder.Amount

	// --- 2. Act (执行) ---
	// 提交 Taker 订单，触发撮合（Maker 完全成交，Taker 部分成交并剩余挂单）
	events, err := orderBooker.Submit(ctx, takerOrder)

	// --- 3. Assert (验证) ---
	// 验证 Go 代码的返回结果
	require.NoError(t, err, "提交 Taker 订单进行撮合时不应出错")
	require.Len(t, events, 3, "应返回3个事件 (Trade, Maker Filled, Taker Created)")

	// 验证事件 1: TradeEvent
	tradeEvent, ok := events[0].(core.TradeEvent)
	require.True(t, ok, "第一个事件应为 TradeEvent")
	require.Equal(t, order1.ID, tradeEvent.MakerID)
	require.Equal(t, takerOrder.ID, tradeEvent.TakerID)
	require.Equal(t, order1.Price, tradeEvent.Price, "成交价格应以 订单1 为准")
	require.Equal(t, order1Amount, tradeEvent.Amount, "成交数量应等于 订单1 的数量") // 成交 10 个

	// 验证事件 2: OrderCompleteEvent (订单1 完全成交)
	filledEvent, ok := events[1].(core.OrderCompleteEvent)
	require.True(t, ok, "第二个事件应为 OrderCompleteEvent")
	require.Equal(t, order1.ID, filledEvent.ID, "被完全成交的应是 订单1")

	// 验证事件 3: OrderCreatedEvent (Taker 订单的剩余部分被挂单)
	createdEvent, ok := events[2].(core.OrderCreatedEvent)
	require.True(t, ok, "第三个事件应为 OrderCreatedEvent")
	require.Equal(t, takerOrder.ID, createdEvent.ID, "挂单的应是 Taker 订单")
	// 验证挂单数量应为剩余数量：15 - 10 = 5
	require.True(t, takerAmount.Sub(order1Amount).Equal(createdEvent.Amount), "挂单数量应为剩余数量 5")
	require.Equal(t, takerOrder.Price, createdEvent.Price, "挂单价格应匹配")

	// 验证 Redis 状态
	t.Run("验证 Redis 状态", func(t *testing.T) {
		ordersHashKey := core.OrdersHashKey(pair)
		order1IDStr := strconv.FormatUint(order1.ID, 10)
		takerIDStr := strconv.FormatUint(takerOrder.ID, 10)

		// 验证 订单1 应从 Hash 中被删除
		_, err := redisClient.HGet(ctx, ordersHashKey, order1IDStr).Result()
		require.ErrorIs(t, err, redis.Nil, "订单1 应从 Hash 中被删除")

		// 验证 Taker 订单的剩余部分应存在于 Hash 中
		takerJSON, err := redisClient.HGet(ctx, ordersHashKey, takerIDStr).Result()
		require.NoError(t, err, "Taker 订单的剩余部分应被挂单")

		var storedTakerOrder core.Order
		err = json.Unmarshal([]byte(takerJSON), &storedTakerOrder)
		require.NoError(t, err)
		expectedRemainingAmount := takerAmount.Sub(order1Amount)
		require.True(t, expectedRemainingAmount.Equal(storedTakerOrder.Amount), "挂单的 Taker 订单数量应为 5")
	})
}

// TestRedisOrderBook_Submit_MarketOrderLargerThanMaker 测试一个市价单（卖单）部分成交一个已存订单的场景1：taker订单成交Amount大于订单1
func TestRedisOrderBook_Submit_MarketOrderLargerThanMaker(t *testing.T) {
	// --- 1. Arrange (设置) ---
	ctx := context.Background()
	pair := "PAIR1"
	orderBooker, redisClient, teardown := setupOrderBooker(t, pair)
	t.Cleanup(teardown)

	// 步骤 A: 先提交一个较小的买单 (订单1)
	order1 := &core.Order{
		ID:     2005,
		Pair:   pair,
		Side:   core.Buy,
		Type:   core.Limit,
		Price:  decimal.NewFromInt(3000),
		Amount: decimal.NewFromInt(10), // 总共 10 个
	}
	// 保存 订单1 的原始数量（订单成交后会被修改）
	order1Amount := order1.Amount

	_, err := orderBooker.Submit(ctx, order1)
	require.NoError(t, err, "准备 订单1 时不应出错")

	// 步骤 B: 定义一个较大的市价卖单 (Taker 订单)
	takerOrder := &core.Order{
		ID:     2006,
		Pair:   pair,
		Side:   core.Sell,
		Type:   core.Market,
		Amount: decimal.NewFromInt(15), // 卖 15 个，大于 订单1 的数量
	}

	// --- 2. Act (执行) ---
	// 提交 订单1，触发撮合（Maker 完全成交，订单1 部分成交但不挂单）
	events, err := orderBooker.Submit(ctx, takerOrder)

	// --- 3. Assert (验证) ---
	// 验证 Go 代码的返回结果
	require.NoError(t, err, "提交 订单1 进行撮合时不应出错")
	require.Len(t, events, 2, "应返回2个事件 (Trade, Maker Filled)，市价单不会挂单")

	// 验证事件 1: TradeEvent
	tradeEvent, ok := events[0].(core.TradeEvent)
	require.True(t, ok, "第一个事件应为 TradeEvent")
	require.Equal(t, order1.ID, tradeEvent.MakerID)
	require.Equal(t, takerOrder.ID, tradeEvent.TakerID)
	require.Equal(t, order1.Price, tradeEvent.Price, "成交价格应以 订单1 为准")
	require.Equal(t, order1Amount, tradeEvent.Amount, "成交数量应等于 订单1 的数量") // 成交 10 个

	// 验证事件 2: OrderCompleteEvent (订单1 完全成交)
	filledEvent, ok := events[1].(core.OrderCompleteEvent)
	require.True(t, ok, "第二个事件应为 OrderCompleteEvent")
	require.Equal(t, order1.ID, filledEvent.ID, "被完全成交的应是 订单1")

	// 验证没有 OrderCreatedEvent（市价单不会挂单）
	hasCreatedEvent := false
	for _, e := range events {
		if _, ok := e.(core.OrderCreatedEvent); ok {
			hasCreatedEvent = true
			break
		}
	}
	require.False(t, hasCreatedEvent, "市价单不会创建第二个订单，不应有OrderCreatedEvent")

	// 验证 Redis 状态
	t.Run("验证 Redis 状态", func(t *testing.T) {
		ordersHashKey := core.OrdersHashKey(pair)
		order1IDStr := strconv.FormatUint(order1.ID, 10)
		takerIDStr := strconv.FormatUint(takerOrder.ID, 10)

		// 验证 订单1 应从 Hash 中被删除
		_, err := redisClient.HGet(ctx, ordersHashKey, order1IDStr).Result()
		require.ErrorIs(t, err, redis.Nil, "订单1 应从 Hash 中被删除")

		// 验证市价单不应被写入
		_, err = redisClient.HGet(ctx, ordersHashKey, takerIDStr).Result()
		require.ErrorIs(t, err, redis.Nil, "市价单不应被写入 Hash")
	})
}

// TestRedisOrderBook_Submit_MarketOrderSmallerThanMaker 测试一个市价单（卖单）部分成交一个已存订单的场景2：taker订单成交Amount小于订单1
func TestRedisOrderBook_Submit_MarketOrderSmallerThanMaker(t *testing.T) {
	// --- 1. Arrange (设置) ---
	ctx := context.Background()
	pair := "PAIR1"
	orderBooker, redisClient, teardown := setupOrderBooker(t, pair)
	t.Cleanup(teardown)

	// 步骤 A: 先提交一个较大的买单 (订单1)
	order1 := &core.Order{
		ID:     2030,
		Pair:   pair,
		Side:   core.Buy,
		Type:   core.Limit,
		Price:  decimal.NewFromInt(3000),
		Amount: decimal.NewFromInt(10), // 总共 10 个
	}
	// 保存 订单1 的原始数量（订单成交后会被修改）
	order1Amount := order1.Amount
	_, err := orderBooker.Submit(ctx, order1)
	require.NoError(t, err, "准备 订单1 时不应出错")

	// 步骤 B: 定义一个较小的市价卖单 (Taker 订单)
	takerOrder := &core.Order{
		ID:     2031,
		Pair:   pair,
		Side:   core.Sell,
		Type:   core.Market,
		Amount: decimal.NewFromInt(3), // 卖 3 个，小于 订单1 的数量
	}
	// 保存 taker 订单的原始数量（订单成交后会被修改）
	takerAmount := takerOrder.Amount

	// --- 2. Act (执行) ---
	// 提交 订单1，触发撮合（订单1 完全成交，订单1 部分成交）
	events, err := orderBooker.Submit(ctx, takerOrder)

	// --- 3. Assert (验证) ---
	// 验证 Go 代码的返回结果
	require.NoError(t, err, "提交 订单1 进行撮合时不应出错")
	require.Len(t, events, 2, "应返回2个事件 (Trade, Taker Filled)，市价单完全成交")

	// 验证事件 1: TradeEvent
	tradeEvent, ok := events[0].(core.TradeEvent)
	require.True(t, ok, "第一个事件应为 TradeEvent")
	require.Equal(t, order1.ID, tradeEvent.MakerID)
	require.Equal(t, takerOrder.ID, tradeEvent.TakerID)
	require.Equal(t, order1.Price, tradeEvent.Price, "成交价格应以 订单1 为准")
	require.Equal(t, takerAmount, tradeEvent.Amount, "成交数量应等于 Taker 订单的数量") // 成交 3 个

	// 验证事件 2: OrderCompleteEvent (Taker 订单完全成交)
	filledEvent, ok := events[1].(core.OrderCompleteEvent)
	require.True(t, ok, "第二个事件应为 OrderCompleteEvent")
	require.Equal(t, takerOrder.ID, filledEvent.ID, "被完全成交的应是 Taker 订单")

	// 验证 Redis 状态
	t.Run("验证 Redis 状态", func(t *testing.T) {
		ordersHashKey := core.OrdersHashKey(pair)
		order1IDStr := strconv.FormatUint(order1.ID, 10)
		takerIDStr := strconv.FormatUint(takerOrder.ID, 10)

		// 验证 订单1 应依然存在于 Hash 中，并且数量被更新
		makerJSON, err := redisClient.HGet(ctx, ordersHashKey, order1IDStr).Result()
		require.NoError(t, err, "订单1 应依然存在于 Hash 中")

		var updatedMakerOrder core.Order
		err = json.Unmarshal([]byte(makerJSON), &updatedMakerOrder)
		require.NoError(t, err)
		expectedRemainingAmount := order1Amount.Sub(takerAmount)
		require.True(t, expectedRemainingAmount.Equal(updatedMakerOrder.Amount), "订单1 的剩余数量应被正确更新")

		// 验证市价单不应被写入
		_, err = redisClient.HGet(ctx, ordersHashKey, takerIDStr).Result()
		require.ErrorIs(t, err, redis.Nil, "市价单不应被写入 Hash")
	})

	// 验证 订单1 仍然在订单簿中但数量减少（部分成交）
	cancelledOrder1, err := orderBooker.Cancel(ctx, order1.ID)
	require.NoError(t, err, "撤销 订单1 时应成功，因为 订单1 仍在订单簿中")
	require.NotNil(t, cancelledOrder1)
	require.Equal(t, order1.ID, cancelledOrder1.ID)
	// 订单1 应该剩余 10 - 3 = 7
	expectedRemainingAmount := order1Amount.Sub(takerAmount)
	require.True(t, expectedRemainingAmount.Equal(cancelledOrder1.Amount), "订单1 的剩余数量应为 7")

	// 验证没有 OrderCreatedEvent（市价单不会挂单）
	hasCreatedEvent := false
	for _, e := range events {
		if _, ok := e.(core.OrderCreatedEvent); ok {
			hasCreatedEvent = true
			break
		}
	}
	require.False(t, hasCreatedEvent, "市价单不会创建第二个订单，不应有OrderCreatedEvent")

}

// TestRedisOrderBook_Submit_MarketOrderEqualToMaker 测试一个市价单（卖单）部分成交一个已存订单的场景3：taker订单Amount等于订单1
func TestRedisOrderBook_Submit_MarketOrderEqualToMaker(t *testing.T) {
	// --- 1. Arrange (设置) ---
	ctx := context.Background()
	pair := "PAIR1"
	orderBooker, redisClient, teardown := setupOrderBooker(t, pair)
	t.Cleanup(teardown)

	// 步骤 A: 先提交一个买单 (订单1)
	order1 := &core.Order{
		ID:     2032,
		Pair:   pair,
		Side:   core.Buy,
		Type:   core.Limit,
		Price:  decimal.NewFromInt(3000),
		Amount: decimal.NewFromInt(10), // 总共 10 个
	}
	// 保存 订单1 的原始数量（订单成交后会被修改）
	order1Amount := order1.Amount

	_, err := orderBooker.Submit(ctx, order1)
	require.NoError(t, err, "准备 订单1 时不应出错")

	// 步骤 B: 定义一个与 订单1 数量相等的市价卖单 (Taker 订单)
	takerOrder := &core.Order{
		ID:     2033,
		Pair:   pair,
		Side:   core.Sell,
		Type:   core.Market,
		Amount: decimal.NewFromInt(10), // 卖 10 个，等于 订单1 的数量
	}

	// --- 2. Act (执行) ---
	// 提交 订单1，触发撮合（双方完全成交）
	events, err := orderBooker.Submit(ctx, takerOrder)

	// --- 3. Assert (验证) ---
	// 验证 Go 代码的返回结果
	require.NoError(t, err, "提交 订单1 进行撮合时不应出错")
	require.Len(t, events, 3, "应返回3个事件 (Trade, 订单1 Filled, Taker Filled)，双方完全成交")

	// 验证事件 1: TradeEvent
	tradeEvent, ok := events[0].(core.TradeEvent)
	require.True(t, ok, "第一个事件应为 TradeEvent")
	require.Equal(t, order1.ID, tradeEvent.MakerID)
	require.Equal(t, takerOrder.ID, tradeEvent.TakerID)
	require.Equal(t, order1.Price, tradeEvent.Price, "成交价格应以 订单1 为准")
	require.Equal(t, order1Amount, tradeEvent.Amount, "成交数量应等于订单的全部数量") // 成交 10 个

	// 验证事件 2 & 3: OrderCompleteEvent
	// (顺序可能不固定，我们分别检查)
	filledEventCount := 0
	order1Filled, takerFilled := false, false
	for _, e := range events {
		if filledEvent, ok := e.(core.OrderCompleteEvent); ok {
			filledEventCount++
			if filledEvent.ID == order1.ID {
				order1Filled = true
			} else if filledEvent.ID == takerOrder.ID {
				takerFilled = true
			}
		}
	}
	require.Equal(t, 2, filledEventCount, "应有两个 OrderCompleteEvent 事件")
	require.True(t, order1Filled, "订单1 应被完全成交")
	require.True(t, takerFilled, "Taker 订单应被完全成交")

	// 验证订单1 已不在订单簿中（完全成交后被删除）
	cancelledOrder1, err := orderBooker.Cancel(ctx, order1.ID)
	if err != nil {
		// 订单已删除，这是期望的行为
		require.Contains(t, err.Error(), "订单不存在或已成交", "错误信息应明确说明订单不存在")
	} else {
		// 如果订单还在订单簿中，验证其数量应为0（已完全成交但可能未被删除）
		require.NotNil(t, cancelledOrder1)
		require.True(t, cancelledOrder1.Amount.IsZero(), "订单1 应已被完全成交，剩余数量应为0")
	}

	// 验证没有 OrderCreatedEvent（市价单不会挂单）
	hasCreatedEvent := false
	for _, e := range events {
		if _, ok := e.(core.OrderCreatedEvent); ok {
			hasCreatedEvent = true
			break
		}
	}
	require.False(t, hasCreatedEvent, "市价单不会创建第二个订单，不应有OrderCreatedEvent")

	// 验证 Redis 状态
	t.Run("验证 Redis 状态清理", func(t *testing.T) {
		ordersHashKey := core.OrdersHashKey(pair)
		order1IDStr := strconv.FormatUint(order1.ID, 10)
		takerIDStr := strconv.FormatUint(takerOrder.ID, 10)

		// 验证 订单1 应从 Hash 中被删除
		_, err := redisClient.HGet(ctx, ordersHashKey, order1IDStr).Result()
		require.ErrorIs(t, err, redis.Nil, "订单1 应从 Hash 中被删除")

		// 验证市价单不应被写入
		_, err = redisClient.HGet(ctx, ordersHashKey, takerIDStr).Result()
		require.ErrorIs(t, err, redis.Nil, "市价单不应被写入 Hash")
	})
}

// TestRedisOrderBook_Submit_MarketBuyOrderLargerThanMaker 测试一个市价单（买单）部分成交一个已存订单的场景1：taker订单成交Amount大于订单1
func TestRedisOrderBook_Submit_MarketBuyOrderLargerThanMaker(t *testing.T) {
	// --- 1. Arrange (设置) ---
	ctx := context.Background()
	pair := "PAIR1"
	orderBooker, redisClient, teardown := setupOrderBooker(t, pair)
	t.Cleanup(teardown)

	// 步骤 A: 先提交一个较小的卖单 (订单1)
	order1 := &core.Order{
		ID:     2007,
		Pair:   pair,
		Side:   core.Sell,
		Type:   core.Limit,
		Price:  decimal.NewFromInt(3000),
		Amount: decimal.NewFromInt(10), // 总共 10 个
	}
	// 保存 订单1 的原始数量（订单成交后会被修改）
	order1Amount := order1.Amount

	_, err := orderBooker.Submit(ctx, order1)
	require.NoError(t, err, "准备 订单1 时不应出错")

	// 步骤 B: 定义一个较大的市价买单 (Taker 订单)
	// 市价买单使用 Total（总金额），而不是 Amount
	// 买 15 个，总金额 = 订单1 价格 * 15
	takerOrder := &core.Order{
		ID:    2008,
		Pair:  pair,
		Side:  core.Buy,
		Type:  core.Market,
		Total: order1.Price.Mul(decimal.NewFromInt(15)), // 总金额 = 3000 * 15 = 45000
	}

	// --- 2. Act (执行) ---
	// 提交 Market 订单，触发撮合（Maker 完全成交，Market 订单部分成交但不挂单）
	events, err := orderBooker.Submit(ctx, takerOrder)

	// --- 3. Assert (验证) ---
	// 验证 Go 代码的返回结果
	require.NoError(t, err, "提交 Market 订单进行撮合时不应出错")
	require.Len(t, events, 2, "应返回2个事件 (Trade, Maker Filled)，市价单不会挂单")

	// 验证事件 1: TradeEvent
	tradeEvent, ok := events[0].(core.TradeEvent)
	require.True(t, ok, "第一个事件应为 TradeEvent")
	require.Equal(t, order1.ID, tradeEvent.MakerID)
	require.Equal(t, takerOrder.ID, tradeEvent.TakerID)
	require.Equal(t, order1.Price, tradeEvent.Price, "成交价格应以 订单1 为准")
	require.Equal(t, order1Amount, tradeEvent.Amount, "成交数量应等于 订单1 的数量") // 成交 10 个

	// 验证事件 2: OrderCompleteEvent (订单1 完全成交)
	filledEvent, ok := events[1].(core.OrderCompleteEvent)
	require.True(t, ok, "第二个事件应为 OrderCompleteEvent")
	require.Equal(t, order1.ID, filledEvent.ID, "被完全成交的应是 订单1")

	// 验证没有 OrderCreatedEvent（市价单不会挂单）
	hasCreatedEvent := false
	for _, e := range events {
		if _, ok := e.(core.OrderCreatedEvent); ok {
			hasCreatedEvent = true
			break
		}
	}
	require.False(t, hasCreatedEvent, "市价单不会创建第二个订单，不应有OrderCreatedEvent")

	// 验证 Redis 状态
	t.Run("验证 Redis 状态", func(t *testing.T) {
		ordersHashKey := core.OrdersHashKey(pair)
		order1IDStr := strconv.FormatUint(order1.ID, 10)
		takerIDStr := strconv.FormatUint(takerOrder.ID, 10)

		// 验证 订单1 应从 Hash 中被删除
		_, err := redisClient.HGet(ctx, ordersHashKey, order1IDStr).Result()
		require.ErrorIs(t, err, redis.Nil, "订单1 应从 Hash 中被删除")

		// 验证市价单不应被写入
		_, err = redisClient.HGet(ctx, ordersHashKey, takerIDStr).Result()
		require.ErrorIs(t, err, redis.Nil, "市价单不应被写入 Hash")
	})
}

// TestRedisOrderBook_Submit_MarketBuyOrderSmallerThanMaker 测试一个市价单（买单）部分成交一个已存订单的场景2：taker订单成交Amount小于订单1
func TestRedisOrderBook_Submit_MarketBuyOrderSmallerThanMaker(t *testing.T) {
	// --- 1. Arrange (设置) ---
	ctx := context.Background()
	pair := "PAIR1"
	orderBooker, redisClient, teardown := setupOrderBooker(t, pair)
	t.Cleanup(teardown)

	// 步骤 A: 先提交一个较大的卖单 (订单1)
	order1 := &core.Order{
		ID:     2034,
		Pair:   pair,
		Side:   core.Sell,
		Type:   core.Limit,
		Price:  decimal.NewFromInt(3000),
		Amount: decimal.NewFromInt(10), // 总共 10 个
	}
	// 保存 订单1 的原始数量（订单成交后会被修改）
	order1Amount := order1.Amount
	_, err := orderBooker.Submit(ctx, order1)
	require.NoError(t, err, "准备 订单1 时不应出错")

	// 步骤 B: 定义一个较小的市价买单 (Taker 订单)
	// 市价买单使用 Total（总金额），而不是 Amount
	// 买 3 个，总金额 = 订单1 价格 * 3
	takerAmount := decimal.NewFromInt(3) // 想要购买的数量
	takerOrder := &core.Order{
		ID:    2035,
		Pair:  pair,
		Side:  core.Buy,
		Type:  core.Market,
		Total: order1.Price.Mul(takerAmount), // 总金额 = 3000 * 3 = 9000
	}

	// --- 2. Act (执行) ---
	// 提交 Market 订单，触发撮合（Market 订单完全成交，订单1 部分成交）
	events, err := orderBooker.Submit(ctx, takerOrder)

	// --- 3. Assert (验证) ---
	// 验证 Go 代码的返回结果
	require.NoError(t, err, "提交 Market 订单进行撮合时不应出错")
	require.Len(t, events, 2, "应返回2个事件 (Trade, Taker Filled)，市价单完全成交")

	// 验证事件 1: TradeEvent
	tradeEvent, ok := events[0].(core.TradeEvent)
	require.True(t, ok, "第一个事件应为 TradeEvent")
	require.Equal(t, order1.ID, tradeEvent.MakerID)
	require.Equal(t, takerOrder.ID, tradeEvent.TakerID)
	require.Equal(t, order1.Price, tradeEvent.Price, "成交价格应以 订单1 为准")
	require.Equal(t, takerAmount, tradeEvent.Amount, "成交数量应等于 Taker 订单的数量") // 成交 3 个

	// 验证事件 2: OrderCompleteEvent (Taker 订单完全成交)
	filledEvent, ok := events[1].(core.OrderCompleteEvent)
	require.True(t, ok, "第二个事件应为 OrderCompleteEvent")
	require.Equal(t, takerOrder.ID, filledEvent.ID, "被完全成交的应是 Taker 订单")

	// 验证 Redis 状态
	t.Run("验证 Redis 状态", func(t *testing.T) {
		ordersHashKey := core.OrdersHashKey(pair)
		order1IDStr := strconv.FormatUint(order1.ID, 10)
		takerIDStr := strconv.FormatUint(takerOrder.ID, 10)

		// 验证 订单1 应依然存在于 Hash 中，并且数量被更新
		makerJSON, err := redisClient.HGet(ctx, ordersHashKey, order1IDStr).Result()
		require.NoError(t, err, "订单1 应依然存在于 Hash 中")

		var updatedMakerOrder core.Order
		err = json.Unmarshal([]byte(makerJSON), &updatedMakerOrder)
		require.NoError(t, err)
		expectedRemainingAmount := order1Amount.Sub(takerAmount)
		require.True(t, expectedRemainingAmount.Equal(updatedMakerOrder.Amount), "订单1 的剩余数量应被正确更新")

		// 验证市价单不应被写入
		_, err = redisClient.HGet(ctx, ordersHashKey, takerIDStr).Result()
		require.ErrorIs(t, err, redis.Nil, "市价单不应被写入 Hash")
	})

	// 验证 订单1 仍然在订单簿中但数量减少（部分成交）
	cancelledOrder1, err := orderBooker.Cancel(ctx, order1.ID)
	require.NoError(t, err, "撤销 订单1 时应成功，因为 订单1 仍在订单簿中")
	require.NotNil(t, cancelledOrder1)
	require.Equal(t, order1.ID, cancelledOrder1.ID)
	// 订单1 应该剩余 10 - 3 = 7
	expectedRemainingAmount := order1Amount.Sub(takerAmount)
	require.True(t, expectedRemainingAmount.Equal(cancelledOrder1.Amount), "订单1 的剩余数量应为 7")

	// 验证没有 OrderCreatedEvent（市价单不会挂单）
	hasCreatedEvent := false
	for _, e := range events {
		if _, ok := e.(core.OrderCreatedEvent); ok {
			hasCreatedEvent = true
			break
		}
	}
	require.False(t, hasCreatedEvent, "市价单不会创建第二个订单，不应有OrderCreatedEvent")
}

// TestRedisOrderBook_Submit_MarketBuyOrderEqualToMaker 测试一个市价单（买单）部分成交一个已存订单的场景3：taker订单Amount等于订单1
func TestRedisOrderBook_Submit_MarketBuyOrderEqualToMaker(t *testing.T) {
	// --- 1. Arrange (设置) ---
	ctx := context.Background()
	pair := "PAIR1"
	orderBooker, redisClient, teardown := setupOrderBooker(t, pair)
	t.Cleanup(teardown)

	// 步骤 A: 先提交一个卖单 (订单1)
	order1 := &core.Order{
		ID:     2036,
		Pair:   pair,
		Side:   core.Sell,
		Type:   core.Limit,
		Price:  decimal.NewFromInt(3000),
		Amount: decimal.NewFromInt(10), // 总共 10 个
	}
	// 保存 订单1 的原始数量（订单成交后会被修改）
	order1Amount := order1.Amount

	_, err := orderBooker.Submit(ctx, order1)
	require.NoError(t, err, "准备 订单1 时不应出错")

	// 步骤 B: 定义一个与 订单1 数量相等的市价买单 (Taker 订单)
	// 市价买单使用 Total（总金额），而不是 Amount
	// 买 10 个，总金额 = 订单1 价格 * 10
	takerOrder := &core.Order{
		ID:    2037,
		Pair:  pair,
		Side:  core.Buy,
		Type:  core.Market,
		Total: order1.Price.Mul(order1Amount), // 总金额 = 3000 * 10 = 30000
	}

	// --- 2. Act (执行) ---
	// 提交 Market 订单，触发撮合（双方完全成交）
	events, err := orderBooker.Submit(ctx, takerOrder)

	// --- 3. Assert (验证) ---
	// 验证 Go 代码的返回结果
	require.NoError(t, err, "提交 Market 订单进行撮合时不应出错")
	require.Len(t, events, 3, "应返回3个事件 (Trade, 订单1 Filled, Taker Filled)，双方完全成交")

	// 验证事件 1: TradeEvent
	tradeEvent, ok := events[0].(core.TradeEvent)
	require.True(t, ok, "第一个事件应为 TradeEvent")
	require.Equal(t, order1.ID, tradeEvent.MakerID)
	require.Equal(t, takerOrder.ID, tradeEvent.TakerID)
	require.Equal(t, order1.Price, tradeEvent.Price, "成交价格应以 订单1 为准")
	require.Equal(t, order1Amount, tradeEvent.Amount, "成交数量应等于订单的全部数量") // 成交 10 个

	// 验证事件 2 & 3: OrderCompleteEvent
	// (顺序可能不固定，我们分别检查)
	filledEventCount := 0
	order1Filled, takerFilled := false, false
	for _, e := range events {
		if filledEvent, ok := e.(core.OrderCompleteEvent); ok {
			filledEventCount++
			if filledEvent.ID == order1.ID {
				order1Filled = true
			} else if filledEvent.ID == takerOrder.ID {
				takerFilled = true
			}
		}
	}
	require.Equal(t, 2, filledEventCount, "应有两个 OrderCompleteEvent 事件")
	require.True(t, order1Filled, "订单1 应被完全成交")
	require.True(t, takerFilled, "Taker 订单应被完全成交")

	// 验证订单1 已不在订单簿中（完全成交后被删除）
	cancelledOrder1, err := orderBooker.Cancel(ctx, order1.ID)
	if err != nil {
		// 订单已删除，这是期望的行为
		require.Contains(t, err.Error(), "订单不存在或已成交", "错误信息应明确说明订单不存在")
	} else {
		// 如果订单还在订单簿中，验证其数量应为0（已完全成交但可能未被删除）
		require.NotNil(t, cancelledOrder1)
		require.True(t, cancelledOrder1.Amount.IsZero(), "订单1 应已被完全成交，剩余数量应为0")
	}

	// 验证没有 OrderCreatedEvent（市价单不会挂单）
	hasCreatedEvent := false
	for _, e := range events {
		if _, ok := e.(core.OrderCreatedEvent); ok {
			hasCreatedEvent = true
			break
		}
	}
	require.False(t, hasCreatedEvent, "市价单不会创建第二个订单，不应有OrderCreatedEvent")

	// 验证 Redis 状态
	t.Run("验证 Redis 状态清理", func(t *testing.T) {
		ordersHashKey := core.OrdersHashKey(pair)
		order1IDStr := strconv.FormatUint(order1.ID, 10)
		takerIDStr := strconv.FormatUint(takerOrder.ID, 10)

		// 验证 订单1 应从 Hash 中被删除
		_, err := redisClient.HGet(ctx, ordersHashKey, order1IDStr).Result()
		require.ErrorIs(t, err, redis.Nil, "订单1 应从 Hash 中被删除")

		// 验证市价单不应被写入
		_, err = redisClient.HGet(ctx, ordersHashKey, takerIDStr).Result()
		require.ErrorIs(t, err, redis.Nil, "市价单不应被写入 Hash")
	})
}

// TestRedisOrderBook_Submit_MultiLevelMatch 测试一个买单跨越多个价格水平连续完全成交的场景
func TestRedisOrderBook_Submit_MultiLevelMatch(t *testing.T) {
	// --- 1. Arrange (设置) ---
	ctx := context.Background()
	pair := "PAIR3"
	orderBooker, redisClient, teardown := setupOrderBooker(t, pair)
	t.Cleanup(teardown)

	// 步骤 A: 挂入两个不同价格的卖单 (订单1)
	makerOrderA := &core.Order{
		ID:     3001,
		Pair:   pair,
		Side:   core.Sell,
		Type:   core.Limit,
		Price:  decimal.NewFromInt(150),
		Amount: decimal.NewFromInt(10),
	}
	makerOrderB := &core.Order{
		ID:     3002,
		Pair:   pair,
		Side:   core.Sell,
		Type:   core.Limit,
		Price:  decimal.NewFromInt(151),
		Amount: decimal.NewFromInt(10),
	}
	_, err := orderBooker.Submit(ctx, makerOrderA)
	require.NoError(t, err)
	_, err = orderBooker.Submit(ctx, makerOrderB)
	require.NoError(t, err)

	// 步骤 B: 定义一个足够大的买单 (Taker 订单)，价格足以吃掉 A 和 B
	takerOrder := &core.Order{
		ID:     3003,
		Pair:   pair,
		Side:   core.Buy,
		Type:   core.Limit,
		Price:  decimal.NewFromInt(151),
		Amount: decimal.NewFromInt(25),
	}

	// --- 2. Act (执行) ---
	events, err := orderBooker.Submit(ctx, takerOrder)

	// --- 3. Assert (验证) ---
	require.NoError(t, err)
	// 预期事件: Trade(A), Filled(A), Trade(B), Filled(B), Created(C)
	require.Len(t, events, 5, "应返回5个事件")

	// 验证事件的构成
	tradeCount, filledCount, createdCount := 0, 0, 0
	for _, e := range events {
		switch event := e.(type) {
		case core.TradeEvent:
			tradeCount++
			// 验证成交价格是否正确
			isPriceCorrect := event.Price.Equal(makerOrderA.Price) || event.Price.Equal(makerOrderB.Price)
			require.True(t, isPriceCorrect)
		case core.OrderCompleteEvent:
			filledCount++
			// 验证被吃掉的是 订单1
			isMakerFilled := event.ID == makerOrderA.ID || event.ID == makerOrderB.ID
			require.True(t, isMakerFilled)
		case core.OrderCreatedEvent:
			createdCount++
			// 验证挂单的是 Taker 订单
			require.Equal(t, takerOrder.ID, event.ID)
			// 验证挂单数量是否为剩余数量 25 - 10 - 10 = 5
			require.True(t, decimal.NewFromInt(5).Equal(event.Amount))
		}
	}
	require.Equal(t, 2, tradeCount, "应有两笔成交")
	require.Equal(t, 2, filledCount, "应有两个订单被完全成交")
	require.Equal(t, 1, createdCount, "Taker 订单的剩余部分应被挂单")

	// 验证 Redis 状态
	t.Run("验证 Redis 状态", func(t *testing.T) {
		// 验证 订单1  A 和 B 都被清理
		ordersHashKey := core.OrdersHashKey(pair)
		exists, err := redisClient.HExists(ctx, ordersHashKey, strconv.FormatUint(makerOrderA.ID, 10)).Result()
		require.NoError(t, err)
		require.False(t, exists, "订单1  A 应被删除")
		exists, err = redisClient.HExists(ctx, ordersHashKey, strconv.FormatUint(makerOrderB.ID, 10)).Result()
		require.NoError(t, err)
		require.False(t, exists, "订单1  B 应被删除")

		// 验证 Taker 订单 C 的剩余部分被正确挂单
		takerIDStr := strconv.FormatUint(takerOrder.ID, 10)
		takerJSON, err := redisClient.HGet(ctx, ordersHashKey, takerIDStr).Result()
		require.NoError(t, err, "Taker 订单应被挂单")
		var storedTaker core.Order
		json.Unmarshal([]byte(takerJSON), &storedTaker)
		require.True(t, decimal.NewFromInt(5).Equal(storedTaker.Amount), "挂单的 Taker 订单数量应为5")
	})
}

// TestRedisOrderBook_Submit_PartialMultiLevelMatch_RemainingHighSell 测试买单部分成交多个价格水平，剩余价格高的卖单的场景
func TestRedisOrderBook_Submit_PartialMultiLevelMatch_RemainingHighSell(t *testing.T) {
	// --- 1. Arrange (设置) ---
	ctx := context.Background()
	pair := "PAIR1"
	orderBooker, redisClient, teardown := setupOrderBooker(t, pair)
	t.Cleanup(teardown)

	// 步骤 A: 挂入两个不同价格的卖单
	orderA := &core.Order{
		ID:     3011,
		Pair:   pair,
		Side:   core.Sell,
		Type:   core.Limit,
		Price:  decimal.NewFromInt(150), // 价格较低
		Amount: decimal.NewFromInt(10),
	}
	orderB := &core.Order{
		ID:     3012,
		Pair:   pair,
		Side:   core.Sell,
		Type:   core.Limit,
		Price:  decimal.NewFromInt(151), // 价格较高
		Amount: decimal.NewFromInt(10),
	}
	// 保存 orderA 和 orderB 的原始数量（订单成交后会被修改）
	orderAAmount := orderA.Amount
	orderBAmount := orderB.Amount

	_, err := orderBooker.Submit(ctx, orderA)
	require.NoError(t, err)
	_, err = orderBooker.Submit(ctx, orderB)
	require.NoError(t, err)

	// 步骤 B: 定义一个买单 (Taker 订单)，数量足够吃掉 orderA 并部分吃掉 orderB
	takerOrder := &core.Order{
		ID:     3013,
		Pair:   pair,
		Side:   core.Buy,
		Type:   core.Limit,
		Price:  decimal.NewFromInt(151), // 价格足以匹配 A 和 B
		Amount: decimal.NewFromInt(15),  // 数量足够完全吃掉 orderA(10)，然后部分吃掉 orderB(5)
	}
	// 保存 takerOrder 的原始数量（订单成交后会被修改）
	takerOrderAmount := takerOrder.Amount

	// --- 2. Act (执行) ---
	events, err := orderBooker.Submit(ctx, takerOrder)

	// --- 3. Assert (验证) ---
	require.NoError(t, err)
	// 预期事件: Trade(A), Filled(A), Trade(B), Filled(Taker) - orderA被完全成交，orderB部分成交，taker被完全成交
	require.Len(t, events, 4, "应返回4个事件")

	// 验证事件的构成
	tradeCount, filledCount := 0, 0
	orderAFilled, orderBFilled, takerFilled := false, false, false
	tradeAAmount := decimal.Zero
	tradeBAmount := decimal.Zero
	for _, e := range events {
		switch event := e.(type) {
		case core.TradeEvent:
			tradeCount++
			if event.MakerID == orderA.ID {
				// 验证与 orderA 的成交
				require.True(t, event.Price.Equal(orderA.Price), "与 orderA 成交的价格应为 orderA 的价格")
				require.Equal(t, orderA.ID, event.MakerID, "被吃掉的应该是 orderA")
				require.Equal(t, takerOrder.ID, event.TakerID, "Taker 应该是买单")
				tradeAAmount = event.Amount
			} else if event.MakerID == orderB.ID {
				// 验证与 orderB 的成交
				require.True(t, event.Price.Equal(orderB.Price), "与 orderB 成交的价格应为 orderB 的价格")
				require.Equal(t, orderB.ID, event.MakerID, "被吃掉的应该是 orderB")
				require.Equal(t, takerOrder.ID, event.TakerID, "Taker 应该是买单")
				tradeBAmount = event.Amount
			}
		case core.OrderCompleteEvent:
			filledCount++
			if event.ID == orderA.ID {
				orderAFilled = true
			} else if event.ID == orderB.ID {
				orderBFilled = true
			} else if event.ID == takerOrder.ID {
				takerFilled = true
			}
		}
	}
	require.Equal(t, 2, tradeCount, "应有两笔成交（orderA 和 orderB）")
	require.Equal(t, 2, filledCount, "应有两个订单被完全成交（orderA 和 taker）")
	require.True(t, orderAFilled, "orderA 应被完全成交")
	require.False(t, orderBFilled, "orderB 不应被完全成交（只部分成交）")
	require.True(t, takerFilled, "Taker 订单应被完全成交")

	// 验证成交数量
	require.True(t, tradeAAmount.Equal(orderAAmount), "与 orderA 的成交数量应等于 orderA 的全部数量")
	expectedTradeBAmount := takerOrderAmount.Sub(orderAAmount) // 15 - 10 = 5
	require.True(t, tradeBAmount.Equal(expectedTradeBAmount), "与 orderB 的成交数量应为剩余数量 5")

	// 验证 Redis 状态
	t.Run("验证 Redis 状态", func(t *testing.T) {
		ordersHashKey := core.OrdersHashKey(pair)
		orderAIDStr := strconv.FormatUint(orderA.ID, 10)
		orderBIDStr := strconv.FormatUint(orderB.ID, 10)
		takerIDStr := strconv.FormatUint(takerOrder.ID, 10)

		// 验证 orderA 应从 Hash 中被删除
		_, err := redisClient.HGet(ctx, ordersHashKey, orderAIDStr).Result()
		require.ErrorIs(t, err, redis.Nil, "orderA 应从 Hash 中被删除")

		// 验证 orderB 应依然存在于 Hash 中，并且数量被更新
		orderBJSON, err := redisClient.HGet(ctx, ordersHashKey, orderBIDStr).Result()
		require.NoError(t, err, "orderB 应依然存在于 Hash 中")

		var updatedOrderB core.Order
		err = json.Unmarshal([]byte(orderBJSON), &updatedOrderB)
		require.NoError(t, err)
		// orderB 应该剩余 10 - 5 = 5
		expectedRemainingAmount := orderBAmount.Sub(tradeBAmount)
		require.True(t, expectedRemainingAmount.Equal(updatedOrderB.Amount), "orderB 的剩余数量应被正确更新")

		// 验证 Taker 订单不应被写入（完全成交）
		_, err = redisClient.HGet(ctx, ordersHashKey, takerIDStr).Result()
		require.ErrorIs(t, err, redis.Nil, "Taker 订单不应被写入 Hash")
	})

	// 验证 orderB 仍然在订单簿中但数量减少（价格高的卖单部分成交，剩余）
	cancelledOrderB, err := orderBooker.Cancel(ctx, orderB.ID)
	require.NoError(t, err, "撤销 orderB 时应成功，因为 orderB 仍在订单簿中")
	require.NotNil(t, cancelledOrderB)
	require.Equal(t, orderB.ID, cancelledOrderB.ID)
	// orderB 应该剩余 10 - 5 = 5
	expectedRemainingAmount := orderBAmount.Sub(tradeBAmount)
	require.True(t, expectedRemainingAmount.Equal(cancelledOrderB.Amount), "orderB 的剩余数量应为 5")

}

// TestRedisOrderBook_Submit_PartialMultiLevelMatch_RemainingLowBuy 测试卖单部分成交多个价格水平，剩余价格低的买单的场景
func TestRedisOrderBook_Submit_PartialMultiLevelMatch_RemainingLowBuy(t *testing.T) {
	// --- 1. Arrange (设置) ---
	ctx := context.Background()
	pair := "PAIR1"
	orderBooker, redisClient, teardown := setupOrderBooker(t, pair)
	t.Cleanup(teardown)

	// 步骤 A: 挂入两个不同价格的买单
	orderA := &core.Order{
		ID:     3021,
		Pair:   pair,
		Side:   core.Buy,
		Type:   core.Limit,
		Price:  decimal.NewFromInt(150), // 价格较低
		Amount: decimal.NewFromInt(10),
	}
	orderB := &core.Order{
		ID:     3022,
		Pair:   pair,
		Side:   core.Buy,
		Type:   core.Limit,
		Price:  decimal.NewFromInt(151), // 价格较高
		Amount: decimal.NewFromInt(10),
	}
	// 保存 orderA 和 orderB 的原始数量（订单成交后会被修改）
	orderAAmount := orderA.Amount
	orderBAmount := orderB.Amount

	_, err := orderBooker.Submit(ctx, orderA)
	require.NoError(t, err)
	_, err = orderBooker.Submit(ctx, orderB)
	require.NoError(t, err)

	// 步骤 B: 定义一个卖单 (Taker 订单)，数量足够吃掉 orderB 并部分吃掉 orderA
	takerOrder := &core.Order{
		ID:     3023,
		Pair:   pair,
		Side:   core.Sell,
		Type:   core.Limit,
		Price:  decimal.NewFromInt(150), // 价格足以匹配 A 和 B
		Amount: decimal.NewFromInt(15),  // 数量足够完全吃掉 orderB(10)，然后部分吃掉 orderA(5)
	}
	// 保存 takerOrder 的原始数量（订单成交后会被修改）
	takerOrderAmount := takerOrder.Amount

	// --- 2. Act (执行) ---
	events, err := orderBooker.Submit(ctx, takerOrder)

	// --- 3. Assert (验证) ---
	require.NoError(t, err)
	// 预期事件: Trade(B), Filled(B), Trade(A), Filled(Taker) - orderB被完全成交，orderA部分成交，taker被完全成交
	require.Len(t, events, 4, "应返回4个事件")

	// 验证事件的构成
	tradeCount, filledCount := 0, 0
	orderAFilled, orderBFilled, takerFilled := false, false, false
	tradeAAmount := decimal.Zero
	tradeBAmount := decimal.Zero
	for _, e := range events {
		switch event := e.(type) {
		case core.TradeEvent:
			tradeCount++
			if event.MakerID == orderA.ID {
				// 验证与 orderA 的成交
				require.True(t, event.Price.Equal(orderA.Price), "与 orderA 成交的价格应为 orderA 的价格")
				require.Equal(t, orderA.ID, event.MakerID, "被吃掉的应该是 orderA")
				require.Equal(t, takerOrder.ID, event.TakerID, "Taker 应该是卖单")
				tradeAAmount = event.Amount
			} else if event.MakerID == orderB.ID {
				// 验证与 orderB 的成交
				require.True(t, event.Price.Equal(orderB.Price), "与 orderB 成交的价格应为 orderB 的价格")
				require.Equal(t, orderB.ID, event.MakerID, "被吃掉的应该是 orderB")
				require.Equal(t, takerOrder.ID, event.TakerID, "Taker 应该是卖单")
				tradeBAmount = event.Amount
			}
		case core.OrderCompleteEvent:
			filledCount++
			if event.ID == orderA.ID {
				orderAFilled = true
			} else if event.ID == orderB.ID {
				orderBFilled = true
			} else if event.ID == takerOrder.ID {
				takerFilled = true
			}
		}
	}
	require.Equal(t, 2, tradeCount, "应有两笔成交（orderB 和 orderA）")
	require.Equal(t, 2, filledCount, "应有两个订单被完全成交（orderB 和 taker）")
	require.False(t, orderAFilled, "orderA 不应被完全成交（只部分成交）")
	require.True(t, orderBFilled, "orderB 应被完全成交")
	require.True(t, takerFilled, "Taker 订单应被完全成交")

	// 验证成交数量
	require.True(t, tradeBAmount.Equal(orderBAmount), "与 orderB 的成交数量应等于 orderB 的全部数量")
	expectedTradeAAmount := takerOrderAmount.Sub(orderBAmount) // 15 - 10 = 5
	require.True(t, tradeAAmount.Equal(expectedTradeAAmount), "与 orderA 的成交数量应为剩余数量 5")

	// 验证 Redis 状态
	t.Run("验证 Redis 状态", func(t *testing.T) {
		ordersHashKey := core.OrdersHashKey(pair)
		orderAIDStr := strconv.FormatUint(orderA.ID, 10)
		orderBIDStr := strconv.FormatUint(orderB.ID, 10)
		takerIDStr := strconv.FormatUint(takerOrder.ID, 10)

		// 验证 orderB 应从 Hash 中被删除
		_, err := redisClient.HGet(ctx, ordersHashKey, orderBIDStr).Result()
		require.ErrorIs(t, err, redis.Nil, "orderB 应从 Hash 中被删除")

		// 验证 orderA 应依然存在于 Hash 中，并且数量被更新
		orderAJSON, err := redisClient.HGet(ctx, ordersHashKey, orderAIDStr).Result()
		require.NoError(t, err, "orderA 应依然存在于 Hash 中")

		var updatedOrderA core.Order
		err = json.Unmarshal([]byte(orderAJSON), &updatedOrderA)
		require.NoError(t, err)
		// orderA 应该剩余 10 - 5 = 5
		expectedRemainingAmount := orderAAmount.Sub(tradeAAmount)
		require.True(t, expectedRemainingAmount.Equal(updatedOrderA.Amount), "orderA 的剩余数量应被正确更新")

		// 验证 Taker 订单不应被写入（完全成交）
		_, err = redisClient.HGet(ctx, ordersHashKey, takerIDStr).Result()
		require.ErrorIs(t, err, redis.Nil, "Taker 订单不应被写入 Hash")
	})

	// 验证 orderA 仍然在订单簿中但数量减少（价格低的买单部分成交，剩余）
	cancelledOrderA, err := orderBooker.Cancel(ctx, orderA.ID)
	require.NoError(t, err, "撤销 orderA 时应成功，因为 orderA 仍在订单簿中")
	require.NotNil(t, cancelledOrderA)
	require.Equal(t, orderA.ID, cancelledOrderA.ID)
	// orderA 应该剩余 10 - 5 = 5
	expectedRemainingAmount := orderAAmount.Sub(tradeAAmount)
	require.True(t, expectedRemainingAmount.Equal(cancelledOrderA.Amount), "orderA 的剩余数量应为 5")

}

// TestRedisOrderBook_Cancel_Success 测试成功撤销一个已存在订单的场景
func TestRedisOrderBook_Cancel_Success(t *testing.T) {
	// --- 1. Arrange (设置) ---
	ctx := context.Background()
	pair := "PAIR4"
	orderBooker, redisClient, teardown := setupOrderBooker(t, pair)
	t.Cleanup(teardown)

	// 步骤 A: 先提交一个订单
	orderToCancel := &core.Order{
		ID:     4001,
		Pair:   pair,
		Side:   core.Sell,
		Type:   core.Limit,
		Price:  decimal.NewFromFloat(0.8),
		Amount: decimal.NewFromInt(1000),
	}
	_, err := orderBooker.Submit(ctx, orderToCancel)
	require.NoError(t, err, "准备待撤销订单时不应出错")

	// 步骤 B: 确认订单确实已在 Redis 中
	ordersHashKey := core.OrdersHashKey(pair)
	orderIDStr := strconv.FormatUint(orderToCancel.ID, 10)
	exists, err := redisClient.HExists(ctx, ordersHashKey, orderIDStr).Result()
	require.NoError(t, err)
	require.True(t, exists, "提交后，订单应存在于 Hash 中")

	// --- 2. Act (执行) ---
	// 执行撤单操作
	cancelledOrder, err := orderBooker.Cancel(ctx, orderToCancel.ID)

	// --- 3. Assert (验证) ---
	require.NoError(t, err, "撤单时不应出错")
	require.NotNil(t, cancelledOrder)
	require.Equal(t, orderToCancel.ID, cancelledOrder.ID, "返回的被撤销订单信息应正确")

	// 验证 Redis 状态已被彻底清理
	t.Run("验证 Redis 状态清理", func(t *testing.T) {
		exists, err := redisClient.HExists(ctx, ordersHashKey, orderIDStr).Result()
		require.NoError(t, err)
		require.False(t, exists, "撤单后，订单应从 Hash 中被删除")

		priceLevelKey := core.PriceLevelListKey(pair, "ask", orderToCancel.Price)
		count, err := redisClient.Exists(ctx, priceLevelKey).Result()
		require.NoError(t, err)
		require.Equal(t, int64(0), count, "价格队列 List 应该已被删除")

		asksZSetKey := core.AsksZSetKey(pair)
		priceStr := orderToCancel.Price.String()
		_, err = redisClient.ZScore(ctx, asksZSetKey, priceStr).Result()
		require.ErrorIs(t, err, redis.Nil, "价格应从卖盘 ZSET 中被删除")
	})
}

// TestRedisOrderBook_Cancel_NotFound 测试撤销一个不存在的订单的场景
func TestRedisOrderBook_Cancel_NotFound(t *testing.T) {
	// --- 1. Arrange (设置) ---
	ctx := context.Background()
	pair := "PAIR5"
	orderBooker, _, teardown := setupOrderBooker(t, pair)
	t.Cleanup(teardown)

	// --- 2. Act (执行) ---
	// 尝试撤销一个不存在的订单
	nonExistentOrderID := uint64(99999)
	cancelledOrder, err := orderBooker.Cancel(ctx, nonExistentOrderID)

	// --- 3. Assert (验证) ---
	require.Error(t, err, "撤销不存在的订单时应返回错误")
	require.Nil(t, cancelledOrder, "不应返回订单信息")
	require.Contains(t, err.Error(), "订单不存在或已成交", "错误信息应明确说明订单不存在")
}

// TestRedisOrderBook_GetLastTradePrice_NoTrade 测试在没有成交记录时获取最后成交价格的场景
func TestRedisOrderBook_GetLastTradePrice_NoTrade(t *testing.T) {
	// --- 1. Arrange (设置) ---
	ctx := context.Background()
	pair := "PAIR6"
	orderBooker, _, teardown := setupOrderBooker(t, pair)
	t.Cleanup(teardown)

	// --- 2. Act (执行) ---
	// 尝试获取最后成交价格（但还没有任何成交）
	price, err := orderBooker.GetLastTradePrice(ctx)

	// --- 3. Assert (验证) ---
	require.Error(t, err, "在没有成交记录时应返回错误")
	require.True(t, price.IsZero(), "价格应为零值")
	require.Contains(t, err.Error(), "没有成交记录", "错误信息应明确说明没有成交记录")
}

// TestRedisOrderBook_GetLastTradePrice_AfterTrade 测试在有成交记录后获取最后成交价格的场景
func TestRedisOrderBook_GetLastTradePrice_AfterTrade(t *testing.T) {
	// --- 1. Arrange (设置) ---
	ctx := context.Background()
	pair := "PAIR7"
	orderBooker, _, teardown := setupOrderBooker(t, pair)
	t.Cleanup(teardown)

	// 步骤 A: 先提交一个买单
	makerOrder := &core.Order{
		ID:     5001,
		Pair:   pair,
		Side:   core.Buy,
		Type:   core.Limit,
		Price:  decimal.NewFromInt(100),
		Amount: decimal.NewFromInt(5),
	}
	_, err := orderBooker.Submit(ctx, makerOrder)
	require.NoError(t, err, "提交 订单1 时不应出错")

	// 步骤 B: 提交一个完全匹配的卖单，触发成交
	takerOrder := &core.Order{
		ID:     5002,
		Pair:   pair,
		Side:   core.Sell,
		Type:   core.Limit,
		Price:  decimal.NewFromInt(100),
		Amount: decimal.NewFromInt(5),
	}
	_, err = orderBooker.Submit(ctx, takerOrder)
	require.NoError(t, err, "提交 Taker 订单进行撮合时不应出错")

	// --- 2. Act (执行) ---
	// 获取最后成交价格
	lastPrice, err := orderBooker.GetLastTradePrice(ctx)

	// --- 3. Assert (验证) ---
	require.NoError(t, err, "有成交记录后不应返回错误")
	require.True(t, lastPrice.Equal(decimal.NewFromInt(100)), "最后成交价格应为 订单1 的价格")
}

// TestRedisOrderBook_Submit_NewSellOrder 测试向一个空的订单簿提交一个新的限价卖单的场景
func TestRedisOrderBook_Submit_NewSellOrder(t *testing.T) {
	// --- 1. Arrange (设置) ---
	ctx := context.Background()
	pair := "PAIR8"
	orderBooker, redisClient, teardown := setupOrderBooker(t, pair)
	t.Cleanup(teardown)

	// 定义一个要提交的卖单
	order := &core.Order{
		ID:     6001,
		Pair:   pair,
		Side:   core.Sell,
		Type:   core.Limit,
		Price:  decimal.NewFromFloat(0.55),
		Amount: decimal.NewFromInt(2000),
	}

	// --- 2. Act (执行) ---
	events, err := orderBooker.Submit(ctx, order)

	// --- 3. Assert (验证) ---
	require.NoError(t, err, "提交订单时不应产生错误")
	require.Len(t, events, 1, "应返回一个订单创建事件")

	createdEvent, ok := events[0].(core.OrderCreatedEvent)
	require.True(t, ok, "返回的事件类型应为 OrderCreatedEvent")
	require.Equal(t, order.ID, createdEvent.ID)
	require.Equal(t, order.Amount, createdEvent.Amount)
	require.Equal(t, order.Price, createdEvent.Price)

	// 验证 Redis 中的状态
	t.Run("验证 Redis 状态", func(t *testing.T) {
		ordersHashKey := core.OrdersHashKey(pair)
		orderIDStr := strconv.FormatUint(order.ID, 10)
		orderJSON, err := redisClient.HGet(ctx, ordersHashKey, orderIDStr).Result()
		require.NoError(t, err)

		var storedOrder core.Order
		err = json.Unmarshal([]byte(orderJSON), &storedOrder)
		require.NoError(t, err)
		require.Equal(t, order.Amount, storedOrder.Amount)

		// 验证订单 ID 是否存在于卖盘的价格队列 List 中
		priceLevelKey := core.PriceLevelListKey(pair, "ask", order.Price)
		orderIDs, err := redisClient.LRange(ctx, priceLevelKey, 0, -1).Result()
		require.NoError(t, err)
		require.Len(t, orderIDs, 1, "价格队列中应只有一个订单")
		require.Equal(t, orderIDStr, orderIDs[0])

		// 验证价格是否存在于卖盘 Sorted Set 中
		asksZSetKey := core.AsksZSetKey(pair)
		priceStr := order.Price.String()
		score, err := redisClient.ZScore(ctx, asksZSetKey, priceStr).Result()
		require.NoError(t, err, "卖盘中应能找到该价格")
		expectedScore, _ := order.Price.Float64()
		require.Equal(t, expectedScore, score)
	})
}

// TestRedisOrderBook_Cancel_BuyOrder 测试撤销买单的场景
func TestRedisOrderBook_Cancel_BuyOrder(t *testing.T) {
	// --- 1. Arrange (设置) ---
	ctx := context.Background()
	pair := "PAIR9"
	orderBooker, redisClient, teardown := setupOrderBooker(t, pair)
	t.Cleanup(teardown)

	// 步骤 A: 先提交一个买单
	orderToCancel := &core.Order{
		ID:     7001,
		Pair:   pair,
		Side:   core.Buy,
		Type:   core.Limit,
		Price:  decimal.NewFromInt(50),
		Amount: decimal.NewFromInt(100),
	}
	_, err := orderBooker.Submit(ctx, orderToCancel)
	require.NoError(t, err, "准备待撤销订单时不应出错")

	// --- 2. Act (执行) ---
	cancelledOrder, err := orderBooker.Cancel(ctx, orderToCancel.ID)

	// --- 3. Assert (验证) ---
	require.NoError(t, err, "撤单时不应出错")
	require.NotNil(t, cancelledOrder)
	require.Equal(t, orderToCancel.ID, cancelledOrder.ID)

	// 验证 Redis 状态已被彻底清理
	t.Run("验证 Redis 状态清理", func(t *testing.T) {
		ordersHashKey := core.OrdersHashKey(pair)
		orderIDStr := strconv.FormatUint(orderToCancel.ID, 10)
		exists, err := redisClient.HExists(ctx, ordersHashKey, orderIDStr).Result()
		require.NoError(t, err)
		require.False(t, exists, "撤单后，订单应从 Hash 中被删除")

		priceLevelKey := core.PriceLevelListKey(pair, "bid", orderToCancel.Price)
		count, err := redisClient.Exists(ctx, priceLevelKey).Result()
		require.NoError(t, err)
		require.Equal(t, int64(0), count, "价格队列 List 应该已被删除")

		bidsZSetKey := core.BidsZSetKey(pair)
		priceStr := orderToCancel.Price.String()
		_, err = redisClient.ZScore(ctx, bidsZSetKey, priceStr).Result()
		require.ErrorIs(t, err, redis.Nil, "价格应从买盘 ZSET 中被删除")
	})
}

// TestRedisOrderBook_Cancel_AfterPartialMatch 测试部分成交后撤销订单的场景
func TestRedisOrderBook_Cancel_AfterPartialMatch(t *testing.T) {
	// --- 1. Arrange (设置) ---
	ctx := context.Background()
	pair := "PAIR1"
	orderBooker, redisClient, teardown := setupOrderBooker(t, pair)
	t.Cleanup(teardown)

	// 步骤 A: 先提交一个较大的买单
	makerOrder := &core.Order{
		ID:     9001,
		Pair:   pair,
		Side:   core.Buy,
		Type:   core.Limit,
		Price:  decimal.NewFromInt(10),
		Amount: decimal.NewFromInt(100),
	}
	_, err := orderBooker.Submit(ctx, makerOrder)
	require.NoError(t, err)

	// 步骤 B: 提交一个较小的卖单，部分成交
	takerOrder := &core.Order{
		ID:     9002,
		Pair:   pair,
		Side:   core.Sell,
		Type:   core.Limit,
		Price:  decimal.NewFromInt(10),
		Amount: decimal.NewFromInt(30),
	}
	_, err = orderBooker.Submit(ctx, takerOrder)
	require.NoError(t, err)

	// --- 2. Act (执行) ---
	// 撤销剩余的 订单1
	cancelledOrder, err := orderBooker.Cancel(ctx, makerOrder.ID)

	// --- 3. Assert (验证) ---
	require.NoError(t, err, "撤单时不应出错")
	require.NotNil(t, cancelledOrder)
	require.Equal(t, makerOrder.ID, cancelledOrder.ID)

	// 验证订单确实已被删除
	_, err = orderBooker.Cancel(ctx, makerOrder.ID)
	require.Error(t, err, "撤销已删除的订单时应返回错误")

	// 验证 Redis 状态已被彻底清理
	t.Run("验证 Redis 状态清理", func(t *testing.T) {
		ordersHashKey := core.OrdersHashKey(pair)
		orderIDStr := strconv.FormatUint(makerOrder.ID, 10)
		exists, err := redisClient.HExists(ctx, ordersHashKey, orderIDStr).Result()
		require.NoError(t, err)
		require.False(t, exists, "撤单后，订单应从 Hash 中被删除")

		priceLevelKey := core.PriceLevelListKey(pair, "bid", makerOrder.Price)
		count, err := redisClient.Exists(ctx, priceLevelKey).Result()
		require.NoError(t, err)
		require.Equal(t, int64(0), count, "价格队列 List 应该已被删除")

		bidsZSetKey := core.BidsZSetKey(pair)
		priceStr := makerOrder.Price.String()
		_, err = redisClient.ZScore(ctx, bidsZSetKey, priceStr).Result()
		require.ErrorIs(t, err, redis.Nil, "价格应从买盘 ZSET 中被删除")
	})
}

// TestRedisOrderBook_GetPriceLevels_Empty 测试空订单簿时获取价格等级列表的场景
func TestRedisOrderBook_GetPriceLevels_Empty(t *testing.T) {
	// --- 1. Arrange (设置) ---
	ctx := context.Background()
	pair := "PAIR1"
	orderBooker, _, teardown := setupOrderBooker(t, pair)
	t.Cleanup(teardown)

	// --- 2. Act (执行) ---
	levels, err := orderBooker.GetPriceLevels(ctx, pair)

	// --- 3. Assert (验证) ---
	require.NoError(t, err, "空订单簿时不应返回错误")
	require.NotNil(t, levels, "应返回 OrderBookLevels 对象")
	require.Empty(t, levels.Bids, "买单列表应为空")
	require.Empty(t, levels.Asks, "卖单列表应为空")
}

// TestRedisOrderBook_GetPriceLevels_BidsOnly 测试只有买单时获取价格等级列表的场景
func TestRedisOrderBook_GetPriceLevels_BidsOnly(t *testing.T) {
	// --- 1. Arrange (设置) ---
	ctx := context.Background()
	pair := "PAIR1"
	orderBooker, _, teardown := setupOrderBooker(t, pair)
	t.Cleanup(teardown)

	// 提交多个不同价格的买单
	buyOrders := []*core.Order{
		{ID: 6001, Pair: pair, Side: core.Buy, Type: core.Limit, Price: decimal.NewFromInt(100), Amount: decimal.NewFromInt(5)},
		{ID: 6002, Pair: pair, Side: core.Buy, Type: core.Limit, Price: decimal.NewFromInt(105), Amount: decimal.NewFromInt(3)},
		{ID: 6003, Pair: pair, Side: core.Buy, Type: core.Limit, Price: decimal.NewFromInt(95), Amount: decimal.NewFromInt(10)},
		{ID: 6004, Pair: pair, Side: core.Buy, Type: core.Limit, Price: decimal.NewFromInt(100), Amount: decimal.NewFromInt(2)}, // 相同价格
	}

	for _, order := range buyOrders {
		_, err := orderBooker.Submit(ctx, order)
		require.NoError(t, err, "提交买单时不应出错")
	}

	// --- 2. Act (执行) ---
	levels, err := orderBooker.GetPriceLevels(ctx, pair)

	// --- 3. Assert (验证) ---
	require.NoError(t, err, "获取价格等级时不应返回错误")
	require.NotNil(t, levels, "应返回 OrderBookLevels 对象")
	require.Empty(t, levels.Asks, "卖单列表应为空")
	require.Len(t, levels.Bids, 3, "应该有三个不同的价格等级")

	// 验证买单排序：从高到低（105, 100, 95）
	require.True(t, levels.Bids[0].Price.Equal(decimal.NewFromInt(105)), "第一个买单价格应为 105")
	require.True(t, levels.Bids[0].Total.Equal(decimal.NewFromInt(3)), "第一个买单总数量应为 3")

	require.True(t, levels.Bids[1].Price.Equal(decimal.NewFromInt(100)), "第二个买单价格应为 100")
	require.True(t, levels.Bids[1].Total.Equal(decimal.NewFromInt(7)), "第二个买单总数量应为 7 (5+2)")

	require.True(t, levels.Bids[2].Price.Equal(decimal.NewFromInt(95)), "第三个买单价格应为 95")
	require.True(t, levels.Bids[2].Total.Equal(decimal.NewFromInt(10)), "第三个买单总数量应为 10")
}

// TestRedisOrderBook_GetPriceLevels_AsksOnly 测试只有卖单时获取价格等级列表的场景
func TestRedisOrderBook_GetPriceLevels_AsksOnly(t *testing.T) {
	// --- 1. Arrange (设置) ---
	ctx := context.Background()
	pair := "PAIR1"
	orderBooker, _, teardown := setupOrderBooker(t, pair)
	t.Cleanup(teardown)

	// 提交多个不同价格的卖单
	sellOrders := []*core.Order{
		{ID: 7001, Pair: pair, Side: core.Sell, Type: core.Limit, Price: decimal.NewFromInt(100), Amount: decimal.NewFromInt(5)},
		{ID: 7002, Pair: pair, Side: core.Sell, Type: core.Limit, Price: decimal.NewFromInt(95), Amount: decimal.NewFromInt(3)},
		{ID: 7003, Pair: pair, Side: core.Sell, Type: core.Limit, Price: decimal.NewFromInt(105), Amount: decimal.NewFromInt(10)},
		{ID: 7004, Pair: pair, Side: core.Sell, Type: core.Limit, Price: decimal.NewFromInt(100), Amount: decimal.NewFromInt(2)}, // 相同价格
	}

	for _, order := range sellOrders {
		_, err := orderBooker.Submit(ctx, order)
		require.NoError(t, err, "提交卖单时不应出错")
	}

	// --- 2. Act (执行) ---
	levels, err := orderBooker.GetPriceLevels(ctx, pair)

	// --- 3. Assert (验证) ---
	require.NoError(t, err, "获取价格等级时不应返回错误")
	require.NotNil(t, levels, "应返回 OrderBookLevels 对象")
	require.Empty(t, levels.Bids, "买单列表应为空")
	require.Len(t, levels.Asks, 3, "应该有三个不同的价格等级")

	// 验证卖单排序：从低到高（95, 100, 105）
	require.True(t, levels.Asks[0].Price.Equal(decimal.NewFromInt(95)), "第一个卖单价格应为 95")
	require.True(t, levels.Asks[0].Total.Equal(decimal.NewFromInt(3)), "第一个卖单总数量应为 3")

	require.True(t, levels.Asks[1].Price.Equal(decimal.NewFromInt(100)), "第二个卖单价格应为 100")
	require.True(t, levels.Asks[1].Total.Equal(decimal.NewFromInt(7)), "第二个卖单总数量应为 7 (5+2)")

	require.True(t, levels.Asks[2].Price.Equal(decimal.NewFromInt(105)), "第三个卖单价格应为 105")
	require.True(t, levels.Asks[2].Total.Equal(decimal.NewFromInt(10)), "第三个卖单总数量应为 10")
}

// TestRedisOrderBook_GetPriceLevels_BothSides 测试有买单和卖单时获取价格等级列表的场景
func TestRedisOrderBook_GetPriceLevels_BothSides(t *testing.T) {
	// --- 1. Arrange (设置) ---
	ctx := context.Background()
	pair := "PAIR1"
	orderBooker, _, teardown := setupOrderBooker(t, pair)
	t.Cleanup(teardown)

	orders := []*core.Order{
		{ID: 8001, Pair: pair, Side: core.Buy, Type: core.Limit, Price: decimal.NewFromInt(100), Amount: decimal.NewFromInt(5)},
		{ID: 8002, Pair: pair, Side: core.Buy, Type: core.Limit, Price: decimal.NewFromInt(105), Amount: decimal.NewFromInt(3)},
		{ID: 8003, Pair: pair, Side: core.Buy, Type: core.Limit, Price: decimal.NewFromInt(95), Amount: decimal.NewFromInt(10)},
		{ID: 8004, Pair: pair, Side: core.Sell, Type: core.Limit, Price: decimal.NewFromInt(110), Amount: decimal.NewFromInt(8)},
		{ID: 8005, Pair: pair, Side: core.Sell, Type: core.Limit, Price: decimal.NewFromInt(115), Amount: decimal.NewFromInt(4)},
		{ID: 8006, Pair: pair, Side: core.Sell, Type: core.Limit, Price: decimal.NewFromInt(105), Amount: decimal.NewFromInt(6)},
		{ID: 8007, Pair: pair, Side: core.Sell, Type: core.Limit, Price: decimal.NewFromInt(105), Amount: decimal.NewFromInt(10)},
	}
	for _, order := range orders {
		_, err := orderBooker.Submit(ctx, order)
		require.NoError(t, err, "提交订单时不应出错")
	}

	// --- 2. Act (执行) ---
	levels, err := orderBooker.GetPriceLevels(ctx, pair)

	// --- 3. Assert (验证) ---
	require.NoError(t, err, "获取价格等级时不应返回错误")
	require.NotNil(t, levels, "应返回 OrderBookLevels 对象")

	// 买单价格 105 (数量3) 会被卖单价格 105 (数量6) 完全成交，不应该出现在价格等级中
	require.Len(t, levels.Bids, 2, "应该有两个买单价格等级（105被完全成交）")
	require.Len(t, levels.Asks, 3, "应该有三个卖单价格等级")

	// 验证买单排序：从高到低（100, 95），价格 105 已被成交
	require.True(t, levels.Bids[0].Price.Equal(decimal.NewFromInt(100)), "第一个买单价格应为 100")
	require.True(t, levels.Bids[0].Total.Equal(decimal.NewFromInt(5)), "第一个买单总数量应为 5")

	require.True(t, levels.Bids[1].Price.Equal(decimal.NewFromInt(95)), "第二个买单价格应为 95")
	require.True(t, levels.Bids[1].Total.Equal(decimal.NewFromInt(10)), "第二个买单总数量应为 10")

	// 验证卖单排序：从低到高（105剩余13, 110, 115）
	// 卖单价格 105 有两个订单：8006 (数量6) 和 8007 (数量10)
	// 订单 8006 (数量6) 与买单 105 (数量3) 成交，剩余3个
	// 订单 8007 (数量10) 完全挂单
	// 所以卖单价格 105 的总数量为 3 + 10 = 13
	require.True(t, levels.Asks[0].Price.Equal(decimal.NewFromInt(105)), "第一个卖单价格应为 105")
	require.True(t, levels.Asks[0].Total.Equal(decimal.NewFromInt(13)), "第一个卖单总数量应为 13（3+10=13，剩余数量）")

	require.True(t, levels.Asks[1].Price.Equal(decimal.NewFromInt(110)), "第二个卖单价格应为 110")
	require.True(t, levels.Asks[1].Total.Equal(decimal.NewFromInt(8)), "第二个卖单总数量应为 8")

	require.True(t, levels.Asks[2].Price.Equal(decimal.NewFromInt(115)), "第三个卖单价格应为 115")
	require.True(t, levels.Asks[2].Total.Equal(decimal.NewFromInt(4)), "第三个卖单总数量应为 4")
}

// TestRedisOrderBook_GetPriceLevels_WrongPair 测试交易对不匹配时的场景
func TestRedisOrderBook_GetPriceLevels_WrongPair(t *testing.T) {
	// --- 1. Arrange (设置) ---
	ctx := context.Background()
	pair := "PAIR1"
	orderBooker, _, teardown := setupOrderBooker(t, pair)
	t.Cleanup(teardown)

	// --- 2. Act (执行) ---
	// 使用错误的交易对
	levels, err := orderBooker.GetPriceLevels(ctx, "WRONG_PAIR")

	// --- 3. Assert (验证) ---
	require.Error(t, err, "交易对不匹配时应返回错误")
	require.Nil(t, levels, "交易对不匹配时应返回 nil")
	require.Contains(t, err.Error(), "交易对不匹配", "错误信息应明确说明交易对不匹配")
}

// TestRedisOrderBook_GetPriceLevels_AfterCancel 测试取消订单后价格等级列表的变化
func TestRedisOrderBook_GetPriceLevels_AfterCancel(t *testing.T) {
	// --- 1. Arrange (设置) ---
	ctx := context.Background()
	pair := "PAIR1"
	orderBooker, _, teardown := setupOrderBooker(t, pair)
	t.Cleanup(teardown)

	// 提交一个买单
	buyOrder := &core.Order{
		ID:     9001,
		Pair:   pair,
		Side:   core.Buy,
		Type:   core.Limit,
		Price:  decimal.NewFromInt(100),
		Amount: decimal.NewFromInt(5),
	}
	_, err := orderBooker.Submit(ctx, buyOrder)
	require.NoError(t, err, "提交买单时不应出错")

	// 提交一个卖单
	sellOrder := &core.Order{
		ID:     9002,
		Pair:   pair,
		Side:   core.Sell,
		Type:   core.Limit,
		Price:  decimal.NewFromInt(110),
		Amount: decimal.NewFromInt(3),
	}
	_, err = orderBooker.Submit(ctx, sellOrder)
	require.NoError(t, err, "提交卖单时不应出错")

	// 验证初始状态
	levels, err := orderBooker.GetPriceLevels(ctx, pair)
	require.NoError(t, err)
	require.Len(t, levels.Bids, 1, "初始应有一个买单价格等级")
	require.Len(t, levels.Asks, 1, "初始应有一个卖单价格等级")

	// --- 2. Act (执行) ---
	// 取消买单
	_, err = orderBooker.Cancel(ctx, buyOrder.ID)
	require.NoError(t, err, "取消订单时不应出错")

	// --- 3. Assert (验证) ---
	levels, err = orderBooker.GetPriceLevels(ctx, pair)
	require.NoError(t, err, "获取价格等级时不应返回错误")
	require.Empty(t, levels.Bids, "取消买单后，买单列表应为空")
	require.Len(t, levels.Asks, 1, "卖单列表应保持不变")
}

// TestRedisOrderBook_Submit_SamePriceFIFO 测试同价格订单的先进先出（FIFO）行为
func TestRedisOrderBook_Submit_SamePriceFIFO(t *testing.T) {
	// --- 1. Arrange (设置) ---
	ctx := context.Background()
	pair := "PAIR1"
	orderBooker, redisClient, teardown := setupOrderBooker(t, pair)
	t.Cleanup(teardown)

	// 步骤 A: 按顺序提交三个相同价格的买单
	// 订单1：最先提交，应最先被成交
	order1 := &core.Order{
		ID:     10001,
		Pair:   pair,
		Side:   core.Buy,
		Type:   core.Limit,
		Price:  decimal.NewFromInt(100),
		Amount: decimal.NewFromInt(5),
	}
	order1Amount := order1.Amount

	// 订单2：第二个提交，应在订单1之后被成交
	order2 := &core.Order{
		ID:     10002,
		Pair:   pair,
		Side:   core.Buy,
		Type:   core.Limit,
		Price:  decimal.NewFromInt(100),
		Amount: decimal.NewFromInt(5),
	}
	order2Amount := order2.Amount

	// 订单3：最后提交，应最后被成交（可能部分成交）
	order3 := &core.Order{
		ID:     10003,
		Pair:   pair,
		Side:   core.Buy,
		Type:   core.Limit,
		Price:  decimal.NewFromInt(100),
		Amount: decimal.NewFromInt(5),
	}
	order3Amount := order3.Amount

	// 按顺序提交三个买单
	_, err := orderBooker.Submit(ctx, order1)
	require.NoError(t, err, "提交订单1时不应出错")

	_, err = orderBooker.Submit(ctx, order2)
	require.NoError(t, err, "提交订单2时不应出错")

	_, err = orderBooker.Submit(ctx, order3)
	require.NoError(t, err, "提交订单3时不应出错")

	// 步骤 B: 提交一个卖单，数量足以完全成交订单1和订单2，并部分成交订单3
	// 总数量：5 + 5 + 2 = 12
	takerOrder := &core.Order{
		ID:     10004,
		Pair:   pair,
		Side:   core.Sell,
		Type:   core.Limit,
		Price:  decimal.NewFromInt(100),
		Amount: decimal.NewFromInt(12),
	}
	takerAmount := takerOrder.Amount

	// --- 2. Act (执行) ---
	// 提交 Taker 订单，触发撮合
	events, err := orderBooker.Submit(ctx, takerOrder)

	// --- 3. Assert (验证) ---
	require.NoError(t, err, "提交 Taker 订单进行撮合时不应出错")

	// 预期事件：
	// 1. Trade(order1, taker) - 订单1完全成交
	// 2. OrderCompleteEvent(order1)
	// 3. Trade(order2, taker) - 订单2完全成交
	// 4. OrderCompleteEvent(order2)
	// 5. Trade(order3, taker) - 订单3部分成交
	// 6. OrderCompleteEvent(taker) - Taker完全成交
	// 总共6个事件
	require.Len(t, events, 6, "应返回6个事件")

	// 验证成交顺序和数量
	tradeEvents := make([]core.TradeEvent, 0)
	filledEvents := make([]core.OrderCompleteEvent, 0)

	for _, e := range events {
		switch event := e.(type) {
		case core.TradeEvent:
			tradeEvents = append(tradeEvents, event)
		case core.OrderCompleteEvent:
			filledEvents = append(filledEvents, event)
		}
	}

	// 验证成交数量
	require.Len(t, tradeEvents, 3, "应有3笔成交")
	require.Len(t, filledEvents, 3, "应有3个订单被完全成交")

	// 验证第一笔成交：应与订单1成交
	require.Equal(t, order1.ID, tradeEvents[0].MakerID, "第一笔成交应与订单1成交（FIFO）")
	require.Equal(t, takerOrder.ID, tradeEvents[0].TakerID)
	require.Equal(t, order1.Price, tradeEvents[0].Price, "成交价格应为100")
	require.True(t, order1Amount.Equal(tradeEvents[0].Amount), "第一笔成交数量应为订单1的全部数量（5）")

	// 验证第二笔成交：应与订单2成交
	require.Equal(t, order2.ID, tradeEvents[1].MakerID, "第二笔成交应与订单2成交（FIFO）")
	require.Equal(t, takerOrder.ID, tradeEvents[1].TakerID)
	require.Equal(t, order2.Price, tradeEvents[1].Price, "成交价格应为100")
	require.True(t, order2Amount.Equal(tradeEvents[1].Amount), "第二笔成交数量应为订单2的全部数量（5）")

	// 验证第三笔成交：应与订单3成交（部分成交）
	require.Equal(t, order3.ID, tradeEvents[2].MakerID, "第三笔成交应与订单3成交（FIFO）")
	require.Equal(t, takerOrder.ID, tradeEvents[2].TakerID)
	require.Equal(t, order3.Price, tradeEvents[2].Price, "成交价格应为100")
	expectedThirdTradeAmount := takerAmount.Sub(order1Amount).Sub(order2Amount) // 12 - 5 - 5 = 2
	require.True(t, expectedThirdTradeAmount.Equal(tradeEvents[2].Amount), "第三笔成交数量应为2（剩余数量）")

	// 验证完全成交事件
	order1Filled, order2Filled, takerFilled := false, false, false
	for _, filledEvent := range filledEvents {
		if filledEvent.ID == order1.ID {
			order1Filled = true
		} else if filledEvent.ID == order2.ID {
			order2Filled = true
		} else if filledEvent.ID == takerOrder.ID {
			takerFilled = true
		}
	}
	require.True(t, order1Filled, "订单1应被完全成交")
	require.True(t, order2Filled, "订单2应被完全成交")
	require.True(t, takerFilled, "Taker订单应被完全成交")

	// 验证 Redis 状态
	t.Run("验证 Redis 状态", func(t *testing.T) {
		ordersHashKey := core.OrdersHashKey(pair)
		order1IDStr := strconv.FormatUint(order1.ID, 10)
		order2IDStr := strconv.FormatUint(order2.ID, 10)
		order3IDStr := strconv.FormatUint(order3.ID, 10)
		takerIDStr := strconv.FormatUint(takerOrder.ID, 10)

		// 验证订单1和订单2应从 Hash 中被删除
		_, err := redisClient.HGet(ctx, ordersHashKey, order1IDStr).Result()
		require.ErrorIs(t, err, redis.Nil, "订单1应从 Hash 中被删除")

		_, err = redisClient.HGet(ctx, ordersHashKey, order2IDStr).Result()
		require.ErrorIs(t, err, redis.Nil, "订单2应从 Hash 中被删除")

		// 验证订单3应依然存在于 Hash 中，并且数量被更新
		order3JSON, err := redisClient.HGet(ctx, ordersHashKey, order3IDStr).Result()
		require.NoError(t, err, "订单3应依然存在于 Hash 中")

		var updatedOrder3 core.Order
		err = json.Unmarshal([]byte(order3JSON), &updatedOrder3)
		require.NoError(t, err)
		expectedRemainingAmount := order3Amount.Sub(expectedThirdTradeAmount)
		require.True(t, expectedRemainingAmount.Equal(updatedOrder3.Amount), "订单3的剩余数量应被正确更新为3")

		// 验证 Taker 订单不应被写入（完全成交）
		_, err = redisClient.HGet(ctx, ordersHashKey, takerIDStr).Result()
		require.ErrorIs(t, err, redis.Nil, "Taker 订单不应被写入 Hash")
	})

	// 验证订单3仍然在订单簿中但数量减少（部分成交）
	cancelledOrder3, err := orderBooker.Cancel(ctx, order3.ID)
	require.NoError(t, err, "撤销订单3时应成功，因为订单3仍在订单簿中")
	require.NotNil(t, cancelledOrder3)
	require.Equal(t, order3.ID, cancelledOrder3.ID)
	// 订单3应该剩余 5 - 2 = 3
	expectedRemainingAmount := order3Amount.Sub(expectedThirdTradeAmount)
	require.True(t, expectedRemainingAmount.Equal(cancelledOrder3.Amount), "订单3的剩余数量应为3")

	// 验证订单1和订单2已不在订单簿中（完全成交后被删除）
	_, err = orderBooker.Cancel(ctx, order1.ID)
	require.Error(t, err, "撤销订单1时应失败，因为订单1已完全成交并被删除")
	require.Contains(t, err.Error(), "订单不存在或已成交", "错误信息应明确说明订单不存在")

	_, err = orderBooker.Cancel(ctx, order2.ID)
	require.Error(t, err, "撤销订单2时应失败，因为订单2已完全成交并被删除")
	require.Contains(t, err.Error(), "订单不存在或已成交", "错误信息应明确说明订单不存在")
}
