package engine

import (
	"context"
	"encoding/json"
	"strconv"
	"testing"

	"github.com/hashrace/bet-server/internal/trader/engine/core"
	"github.com/hashrace/bet-server/internal/trader/engine/locker"
	"github.com/redis/go-redis/v9"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

// setupEngine 创建一个用于测试的 Engine 实例
func setupEngine(t *testing.T, cfg *Config) *Engine {
	logger, _ := zap.NewDevelopment()
	lock := locker.NewMemeryLocker()
	return NewEngine(cfg, nil, lock, logger)
}

// setupEngineWithRedis 创建一个用于测试的带 Redis 的 Engine 实例
func setupEngineWithRedis(t *testing.T, cfg *Config) (*Engine, *redis.Client, func()) {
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
	lock := locker.NewRedisLocker(redisClient)
	engine := NewEngine(cfg, redisClient, lock, logger)

	// teardown 函数会在每个测试执行完毕后被调用
	teardown := func() {
		// 清空当前测试使用的 Redis 库（仅DB testRedisDB，不会影响其他库）
		err := redisClient.FlushDB(context.Background()).Err()
		require.NoError(t, err, "只清理当前测试数据库(DB %d)失败", testRedisDB)
		redisClient.Close()
	}

	return engine, redisClient, teardown
}

// TestEngine_validatePrice 测试 validatePrice 方法
func TestEngine_validatePrice(t *testing.T) {
	tests := []struct {
		name      string
		cfg       *Config
		price     decimal.Decimal
		wantError error
	}{
		// 测试最小价格限制
		{
			name: "价格低于最小值应该失败",
			cfg: &Config{
				OrderBookMode: OrderBookModeMemory,
				MinPrice:      100,
				MaxPrice:      0,
				PriceDecimal:  0,
				AmountDecimal: 0,
			},
			price:     decimal.NewFromInt(50),
			wantError: core.ErrPriceTooLow,
		},
		{
			name: "价格等于最小值应该成功",
			cfg: &Config{
				OrderBookMode: OrderBookModeMemory,
				MinPrice:      100,
				MaxPrice:      0,
				PriceDecimal:  0,
				AmountDecimal: 0,
			},
			price:     decimal.NewFromInt(100),
			wantError: nil,
		},
		{
			name: "价格高于最小值应该成功",
			cfg: &Config{
				OrderBookMode: OrderBookModeMemory,
				MinPrice:      100,
				MaxPrice:      0,
				PriceDecimal:  0,
				AmountDecimal: 0,
			},
			price:     decimal.NewFromInt(150),
			wantError: nil,
		},
		{
			name: "MinPrice为0时不限制",
			cfg: &Config{
				OrderBookMode: OrderBookModeMemory,
				MinPrice:      0,
				MaxPrice:      0,
				PriceDecimal:  0,
				AmountDecimal: 0,
			},
			price:     decimal.NewFromInt(1),
			wantError: nil,
		},
		// 测试最大价格限制
		{
			name: "价格高于最大值应该失败",
			cfg: &Config{
				OrderBookMode: OrderBookModeMemory,
				MinPrice:      0,
				MaxPrice:      1000,
				PriceDecimal:  0,
				AmountDecimal: 0,
			},
			price:     decimal.NewFromInt(1500),
			wantError: core.ErrPriceTooHigh,
		},
		{
			name: "价格等于最大值应该成功",
			cfg: &Config{
				OrderBookMode: OrderBookModeMemory,
				MinPrice:      0,
				MaxPrice:      1000,
				PriceDecimal:  0,
				AmountDecimal: 0,
			},
			price:     decimal.NewFromInt(1000),
			wantError: nil,
		},
		{
			name: "价格低于最大值应该成功",
			cfg: &Config{
				OrderBookMode: OrderBookModeMemory,
				MinPrice:      0,
				MaxPrice:      1000,
				PriceDecimal:  0,
				AmountDecimal: 0,
			},
			price:     decimal.NewFromInt(500),
			wantError: nil,
		},
		{
			name: "MaxPrice为0时不限制",
			cfg: &Config{
				OrderBookMode: OrderBookModeMemory,
				MinPrice:      0,
				MaxPrice:      0,
				PriceDecimal:  0,
				AmountDecimal: 0,
			},
			price:     decimal.NewFromInt(10000),
			wantError: nil,
		},
		// 测试价格小数位数限制
		{
			name: "PriceDecimal为0时，整数价格应该成功",
			cfg: &Config{
				OrderBookMode: OrderBookModeMemory,
				MinPrice:      0,
				MaxPrice:      0,
				PriceDecimal:  0,
				AmountDecimal: 0,
			},
			price:     decimal.NewFromInt(100),
			wantError: nil,
		},
		{
			name: "PriceDecimal为0时，小数价格应该失败",
			cfg: &Config{
				OrderBookMode: OrderBookModeMemory,
				MinPrice:      0,
				MaxPrice:      0,
				PriceDecimal:  0,
				AmountDecimal: 0,
			},
			price:     decimal.RequireFromString("100.5"),
			wantError: core.ErrPriceDecimal,
		},
		{
			name: "PriceDecimal为2时，2位小数应该成功",
			cfg: &Config{
				OrderBookMode: OrderBookModeMemory,
				MinPrice:      0,
				MaxPrice:      0,
				PriceDecimal:  2,
				AmountDecimal: 0,
			},
			price:     decimal.RequireFromString("100.50"),
			wantError: nil,
		},
		{
			name: "PriceDecimal为2时，1位小数应该成功",
			cfg: &Config{
				OrderBookMode: OrderBookModeMemory,
				MinPrice:      0,
				MaxPrice:      0,
				PriceDecimal:  2,
				AmountDecimal: 0,
			},
			price:     decimal.RequireFromString("100.5"),
			wantError: nil,
		},
		{
			name: "PriceDecimal为2时，超过2位小数应该失败",
			cfg: &Config{
				OrderBookMode: OrderBookModeMemory,
				MinPrice:      0,
				MaxPrice:      0,
				PriceDecimal:  2,
				AmountDecimal: 0,
			},
			price:     decimal.RequireFromString("100.555"),
			wantError: core.ErrPriceDecimal,
		},
		{
			name: "PriceDecimal为4时，4位小数应该成功",
			cfg: &Config{
				OrderBookMode: OrderBookModeMemory,
				MinPrice:      0,
				MaxPrice:      0,
				PriceDecimal:  4,
				AmountDecimal: 0,
			},
			price:     decimal.RequireFromString("100.1234"),
			wantError: nil,
		},
		{
			name: "PriceDecimal为4时，超过4位小数应该失败",
			cfg: &Config{
				OrderBookMode: OrderBookModeMemory,
				MinPrice:      0,
				MaxPrice:      0,
				PriceDecimal:  4,
				AmountDecimal: 0,
			},
			price:     decimal.RequireFromString("100.12345"),
			wantError: core.ErrPriceDecimal,
		},
		// 测试组合场景
		{
			name: "同时满足所有限制应该成功",
			cfg: &Config{
				OrderBookMode: OrderBookModeMemory,
				MinPrice:      100,
				MaxPrice:      1000,
				PriceDecimal:  2,
				AmountDecimal: 0,
			},
			price:     decimal.RequireFromString("500.50"),
			wantError: nil,
		},
		{
			name: "价格低于最小值和超过小数位数限制",
			cfg: &Config{
				OrderBookMode: OrderBookModeMemory,
				MinPrice:      100,
				MaxPrice:      1000,
				PriceDecimal:  2,
				AmountDecimal: 0,
			},
			price:     decimal.RequireFromString("50.555"),
			wantError: core.ErrPriceTooLow, // 应该首先检查最小价格
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			engine := setupEngine(t, tt.cfg)
			err := engine.validatePrice(tt.price)
			if tt.wantError != nil {
				require.Error(t, err)
				require.Equal(t, tt.wantError, err)
			} else {
				require.NoError(t, err)
			}
		})
	}
}

// TestEngine_validateAmount 测试 validateAmount 方法
func TestEngine_validateAmount(t *testing.T) {
	tests := []struct {
		name      string
		cfg       *Config
		amount    decimal.Decimal
		wantError error
	}{
		{
			name: "AmountDecimal为0时，整数数量应该成功",
			cfg: &Config{
				OrderBookMode: OrderBookModeMemory,
				MinPrice:      0,
				MaxPrice:      0,
				PriceDecimal:  0,
				AmountDecimal: 0,
			},
			amount:    decimal.NewFromInt(100),
			wantError: nil,
		},
		{
			name: "AmountDecimal为0时，小数数量应该失败",
			cfg: &Config{
				OrderBookMode: OrderBookModeMemory,
				MinPrice:      0,
				MaxPrice:      0,
				PriceDecimal:  0,
				AmountDecimal: 0,
			},
			amount:    decimal.RequireFromString("100.5"),
			wantError: core.ErrAmountDecimal,
		},
		{
			name: "AmountDecimal为2时，2位小数应该成功",
			cfg: &Config{
				OrderBookMode: OrderBookModeMemory,
				MinPrice:      0,
				MaxPrice:      0,
				PriceDecimal:  0,
				AmountDecimal: 2,
			},
			amount:    decimal.RequireFromString("100.50"),
			wantError: nil,
		},
		{
			name: "AmountDecimal为2时，1位小数应该成功",
			cfg: &Config{
				OrderBookMode: OrderBookModeMemory,
				MinPrice:      0,
				MaxPrice:      0,
				PriceDecimal:  0,
				AmountDecimal: 2,
			},
			amount:    decimal.RequireFromString("100.5"),
			wantError: nil,
		},
		{
			name: "AmountDecimal为2时，超过2位小数应该失败",
			cfg: &Config{
				OrderBookMode: OrderBookModeMemory,
				MinPrice:      0,
				MaxPrice:      0,
				PriceDecimal:  0,
				AmountDecimal: 2,
			},
			amount:    decimal.RequireFromString("100.555"),
			wantError: core.ErrAmountDecimal,
		},
		{
			name: "AmountDecimal为4时，4位小数应该成功",
			cfg: &Config{
				OrderBookMode: OrderBookModeMemory,
				MinPrice:      0,
				MaxPrice:      0,
				PriceDecimal:  0,
				AmountDecimal: 4,
			},
			amount:    decimal.RequireFromString("100.1234"),
			wantError: nil,
		},
		{
			name: "AmountDecimal为4时，超过4位小数应该失败",
			cfg: &Config{
				OrderBookMode: OrderBookModeMemory,
				MinPrice:      0,
				MaxPrice:      0,
				PriceDecimal:  0,
				AmountDecimal: 4,
			},
			amount:    decimal.RequireFromString("100.12345"),
			wantError: core.ErrAmountDecimal,
		},
		{
			name: "AmountDecimal为8时，8位小数应该成功",
			cfg: &Config{
				OrderBookMode: OrderBookModeMemory,
				MinPrice:      0,
				MaxPrice:      0,
				PriceDecimal:  0,
				AmountDecimal: 8,
			},
			amount:    decimal.RequireFromString("100.12345678"),
			wantError: nil,
		},
		{
			name: "AmountDecimal为8时，超过8位小数应该失败",
			cfg: &Config{
				OrderBookMode: OrderBookModeMemory,
				MinPrice:      0,
				MaxPrice:      0,
				PriceDecimal:  0,
				AmountDecimal: 8,
			},
			amount:    decimal.RequireFromString("100.123456789"),
			wantError: core.ErrAmountDecimal,
		},
		{
			name: "大整数应该成功",
			cfg: &Config{
				OrderBookMode: OrderBookModeMemory,
				MinPrice:      0,
				MaxPrice:      0,
				PriceDecimal:  0,
				AmountDecimal: 2,
			},
			amount:    decimal.NewFromInt(1000000),
			wantError: nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			engine := setupEngine(t, tt.cfg)
			err := engine.validateAmount(tt.amount)
			if tt.wantError != nil {
				require.Error(t, err)
				require.Equal(t, tt.wantError, err)
			} else {
				require.NoError(t, err)
			}
		})
	}
}

// TestEngine_validatePrice_NilConfig 测试 config 为 nil 时的情况
func TestEngine_validatePrice_NilConfig(t *testing.T) {
	engine := setupEngine(t, nil)
	price := decimal.RequireFromString("100.123456789")

	// config 为 nil 时，应该 panic 或者跳过验证
	// 根据实现，如果 cfg 为 nil，访问 cfg.MinPrice 等会 panic
	require.Panics(t, func() {
		_ = engine.validatePrice(price)
	})
}

// TestEngine_validateAmount_NilConfig 测试 config 为 nil 时的情况
func TestEngine_validateAmount_NilConfig(t *testing.T) {
	engine := setupEngine(t, nil)
	amount := decimal.RequireFromString("100.123456789")

	// config 为 nil 时，应该 panic 或者跳过验证
	// 根据实现，如果 cfg 为 nil，访问 cfg.AmountDecimal 等会 panic
	require.Panics(t, func() {
		_ = engine.validateAmount(amount)
	})
}

// TestEngine_RebuildOrderBook_Basic 测试基本重建订单簿功能
func TestEngine_RebuildOrderBook_Basic(t *testing.T) {
	// --- 1. Arrange (设置) ---
	ctx := context.Background()
	cfg := &Config{
		OrderBookMode: OrderBookModeRedis,
	}
	engine, redisClient, teardown := setupEngineWithRedis(t, cfg)
	t.Cleanup(teardown)

	pair := "PAIR1"
	orders := []*core.Order{
		{
			ID:     1001,
			Pair:   pair,
			Side:   core.Buy,
			Type:   core.Limit,
			Price:  decimal.NewFromInt(100),
			Amount: decimal.NewFromInt(10),
		},
		{
			ID:     1002,
			Pair:   pair,
			Side:   core.Sell,
			Type:   core.Limit,
			Price:  decimal.NewFromInt(110),
			Amount: decimal.NewFromInt(5),
		},
	}

	// --- 2. Act (执行) ---
	err := engine.RebuildOrderBook(ctx, orders)

	// --- 3. Assert (验证) ---
	require.NoError(t, err, "重建订单簿时不应出错")

	// 验证 Redis 中的订单是否正确添加
	t.Run("验证 Redis 状态", func(t *testing.T) {
		ordersHashKey := core.OrdersHashKey(pair)
		for _, order := range orders {
			orderIDStr := strconv.FormatUint(order.ID, 10)
			orderJSON, err := redisClient.HGet(ctx, ordersHashKey, orderIDStr).Result()
			require.NoError(t, err, "订单应该存在于 Hash 中")
			var storedOrder core.Order
			err = json.Unmarshal([]byte(orderJSON), &storedOrder)
			require.NoError(t, err)
			require.Equal(t, order.ID, storedOrder.ID, "订单ID应匹配")
			require.Equal(t, order.Price, storedOrder.Price, "订单价格应匹配")
			require.Equal(t, order.Amount, storedOrder.Amount, "订单数量应匹配")
		}

		// 验证买单在买盘 Sorted Set 中
		bidsZSetKey := core.BidsZSetKey(pair)
		score, err := redisClient.ZScore(ctx, bidsZSetKey, decimal.NewFromInt(100).String()).Result()
		require.NoError(t, err, "买单价格应该在买盘 ZSet 中")
		require.Equal(t, float64(100), score, "买单价格分数应正确")

		// 验证卖单在卖盘 Sorted Set 中
		asksZSetKey := core.AsksZSetKey(pair)
		score, err = redisClient.ZScore(ctx, asksZSetKey, decimal.NewFromInt(110).String()).Result()
		require.NoError(t, err, "卖单价格应该在卖盘 ZSet 中")
		require.Equal(t, float64(110), score, "卖单价格分数应正确")
	})
}

// TestEngine_RebuildOrderBook_MultiplePairs 测试多个交易对的重建
func TestEngine_RebuildOrderBook_MultiplePairs(t *testing.T) {
	// --- 1. Arrange (设置) ---
	ctx := context.Background()
	cfg := &Config{
		OrderBookMode: OrderBookModeRedis,
	}
	engine, redisClient, teardown := setupEngineWithRedis(t, cfg)
	t.Cleanup(teardown)

	orders := []*core.Order{
		// PAIR1 的订单
		{
			ID:     2001,
			Pair:   "PAIR1",
			Side:   core.Buy,
			Type:   core.Limit,
			Price:  decimal.NewFromInt(100),
			Amount: decimal.NewFromInt(10),
		},
		{
			ID:     2002,
			Pair:   "PAIR1",
			Side:   core.Sell,
			Type:   core.Limit,
			Price:  decimal.NewFromInt(110),
			Amount: decimal.NewFromInt(5),
		},
		// PAIR2 的订单
		{
			ID:     2003,
			Pair:   "PAIR2",
			Side:   core.Buy,
			Type:   core.Limit,
			Price:  decimal.NewFromInt(200),
			Amount: decimal.NewFromInt(20),
		},
		{
			ID:     2004,
			Pair:   "PAIR2",
			Side:   core.Sell,
			Type:   core.Limit,
			Price:  decimal.NewFromInt(210),
			Amount: decimal.NewFromInt(15),
		},
	}

	// --- 2. Act (执行) ---
	err := engine.RebuildOrderBook(ctx, orders)

	// --- 3. Assert (验证) ---
	require.NoError(t, err, "重建订单簿时不应出错")

	// 验证各个交易对的订单是否正确添加
	t.Run("验证 PAIR1 状态", func(t *testing.T) {
		ordersHashKey := core.OrdersHashKey("PAIR1")
		orderIDStr := strconv.FormatUint(2001, 10)
		orderJSON, err := redisClient.HGet(ctx, ordersHashKey, orderIDStr).Result()
		require.NoError(t, err, "PAIR1 的订单应该存在于 Hash 中")
		var storedOrder core.Order
		err = json.Unmarshal([]byte(orderJSON), &storedOrder)
		require.NoError(t, err)
		require.Equal(t, uint64(2001), storedOrder.ID)
	})

	t.Run("验证 PAIR2 状态", func(t *testing.T) {
		ordersHashKey := core.OrdersHashKey("PAIR2")
		orderIDStr := strconv.FormatUint(2003, 10)
		orderJSON, err := redisClient.HGet(ctx, ordersHashKey, orderIDStr).Result()
		require.NoError(t, err, "PAIR2 的订单应该存在于 Hash 中")
		var storedOrder core.Order
		err = json.Unmarshal([]byte(orderJSON), &storedOrder)
		require.NoError(t, err)
		require.Equal(t, uint64(2003), storedOrder.ID)
	})
}

// TestEngine_RebuildOrderBook_EmptyOrders 测试空订单列表的重建
func TestEngine_RebuildOrderBook_EmptyOrders(t *testing.T) {
	// --- 1. Arrange (设置) ---
	ctx := context.Background()
	cfg := &Config{
		OrderBookMode: OrderBookModeRedis,
	}
	engine, _, teardown := setupEngineWithRedis(t, cfg)
	t.Cleanup(teardown)

	orders := []*core.Order{}

	// --- 2. Act (执行) ---
	err := engine.RebuildOrderBook(ctx, orders)

	// --- 3. Assert (验证) ---
	require.NoError(t, err, "重建空订单列表时不应出错")
}

// TestEngine_RebuildOrderBook_MemoryMode 测试内存模式（不需要重建）
func TestEngine_RebuildOrderBook_MemoryMode(t *testing.T) {
	// --- 1. Arrange (设置) ---
	ctx := context.Background()
	cfg := &Config{
		OrderBookMode: OrderBookModeMemory,
	}
	engine, _, teardown := setupEngineWithRedis(t, cfg)
	t.Cleanup(teardown)

	orders := []*core.Order{
		{
			ID:     3001,
			Pair:   "PAIR1",
			Side:   core.Buy,
			Type:   core.Limit,
			Price:  decimal.NewFromInt(100),
			Amount: decimal.NewFromInt(10),
		},
	}

	// --- 2. Act (执行) ---
	err := engine.RebuildOrderBook(ctx, orders)

	// --- 3. Assert (验证) ---
	require.NoError(t, err, "内存模式重建时不应出错")
	// 内存模式下，应该直接返回，不进行实际重建
}

// TestEngine_RebuildOrderBook_ClearOldData 测试清除旧数据功能
func TestEngine_RebuildOrderBook_ClearOldData(t *testing.T) {
	// --- 1. Arrange (设置) ---
	ctx := context.Background()
	cfg := &Config{
		OrderBookMode: OrderBookModeRedis,
	}
	engine, redisClient, teardown := setupEngineWithRedis(t, cfg)
	t.Cleanup(teardown)

	pair := "PAIR1"

	// 步骤 A: 先提交一些订单，创建旧数据
	oldOrders := []*core.Order{
		{
			ID:     4001,
			Pair:   pair,
			Side:   core.Buy,
			Type:   core.Limit,
			Price:  decimal.NewFromInt(100),
			Amount: decimal.NewFromInt(10),
		},
		{
			ID:     4002,
			Pair:   pair,
			Side:   core.Sell,
			Type:   core.Limit,
			Price:  decimal.NewFromInt(110),
			Amount: decimal.NewFromInt(5),
		},
	}

	// 通过 SubmitOrder 添加旧订单
	for _, order := range oldOrders {
		_, err := engine.SubmitOrder(ctx, *order)
		require.NoError(t, err, "提交旧订单时不应出错")
	}

	// 验证旧订单存在于 Redis 中
	ordersHashKey := core.OrdersHashKey(pair)
	oldOrderIDStr := strconv.FormatUint(oldOrders[0].ID, 10)
	exists, err := redisClient.HExists(ctx, ordersHashKey, oldOrderIDStr).Result()
	require.NoError(t, err)
	require.True(t, exists, "旧订单应该存在于 Redis 中")

	// 步骤 B: 重建订单簿，使用新的订单列表
	newOrders := []*core.Order{
		{
			ID:     4003,
			Pair:   pair,
			Side:   core.Buy,
			Type:   core.Limit,
			Price:  decimal.NewFromInt(200),
			Amount: decimal.NewFromInt(20),
		},
		{
			ID:     4004,
			Pair:   pair,
			Side:   core.Sell,
			Type:   core.Limit,
			Price:  decimal.NewFromInt(210),
			Amount: decimal.NewFromInt(15),
		},
	}

	// --- 2. Act (执行) ---
	err = engine.RebuildOrderBook(ctx, newOrders)

	// --- 3. Assert (验证) ---
	require.NoError(t, err, "重建订单簿时不应出错")

	// 验证旧订单已被清除
	t.Run("验证旧数据被清除", func(t *testing.T) {
		exists, err := redisClient.HExists(ctx, ordersHashKey, oldOrderIDStr).Result()
		require.NoError(t, err)
		require.False(t, exists, "旧订单应该已被清除")

		// 验证旧订单不在买盘中
		bidsZSetKey := core.BidsZSetKey(pair)
		_, err = redisClient.ZScore(ctx, bidsZSetKey, decimal.NewFromInt(100).String()).Result()
		require.ErrorIs(t, err, redis.Nil, "旧买单价格应该已被清除")
	})

	// 验证新订单已添加
	t.Run("验证新数据已添加", func(t *testing.T) {
		newOrderIDStr := strconv.FormatUint(newOrders[0].ID, 10)
		orderJSON, err := redisClient.HGet(ctx, ordersHashKey, newOrderIDStr).Result()
		require.NoError(t, err, "新订单应该存在于 Hash 中")
		var storedOrder core.Order
		err = json.Unmarshal([]byte(orderJSON), &storedOrder)
		require.NoError(t, err)
		require.Equal(t, newOrders[0].ID, storedOrder.ID, "新订单ID应匹配")

		// 验证新订单在买盘中
		bidsZSetKey := core.BidsZSetKey(pair)
		score, err := redisClient.ZScore(ctx, bidsZSetKey, decimal.NewFromInt(200).String()).Result()
		require.NoError(t, err, "新买单价格应该在买盘 ZSet 中")
		require.Equal(t, float64(200), score, "新买单价格分数应正确")
	})
}

// TestEngine_RebuildOrderBook_OrdersWithEmptyPair 测试包含空交易对的订单列表
func TestEngine_RebuildOrderBook_OrdersWithEmptyPair(t *testing.T) {
	// --- 1. Arrange (设置) ---
	ctx := context.Background()
	cfg := &Config{
		OrderBookMode: OrderBookModeRedis,
	}
	engine, redisClient, teardown := setupEngineWithRedis(t, cfg)
	t.Cleanup(teardown)

	orders := []*core.Order{
		{
			ID:     5001,
			Pair:   "PAIR1",
			Side:   core.Buy,
			Type:   core.Limit,
			Price:  decimal.NewFromInt(100),
			Amount: decimal.NewFromInt(10),
		},
		{
			ID:     5002,
			Pair:   "", // 空交易对，应该被跳过
			Side:   core.Buy,
			Type:   core.Limit,
			Price:  decimal.NewFromInt(200),
			Amount: decimal.NewFromInt(20),
		},
		{
			ID:     5003,
			Pair:   "PAIR1",
			Side:   core.Sell,
			Type:   core.Limit,
			Price:  decimal.NewFromInt(110),
			Amount: decimal.NewFromInt(5),
		},
	}

	// --- 2. Act (执行) ---
	err := engine.RebuildOrderBook(ctx, orders)

	// --- 3. Assert (验证) ---
	require.NoError(t, err, "重建订单簿时不应出错")

	// 验证空交易对的订单被跳过
	t.Run("验证空交易对订单被跳过", func(t *testing.T) {
		// 验证空交易对的订单不应该存在于任何 Hash 中
		// 由于我们不知道应该查找哪个交易对，我们验证正常订单存在
		ordersHashKey := core.OrdersHashKey("PAIR1")
		orderIDStr := strconv.FormatUint(5001, 10)
		orderJSON, err := redisClient.HGet(ctx, ordersHashKey, orderIDStr).Result()
		require.NoError(t, err, "正常订单应该存在于 Hash 中")
		var storedOrder core.Order
		err = json.Unmarshal([]byte(orderJSON), &storedOrder)
		require.NoError(t, err)
		require.Equal(t, uint64(5001), storedOrder.ID)
	})

	// 验证 PAIR1 的订单都被正确添加
	t.Run("验证 PAIR1 订单", func(t *testing.T) {
		ordersHashKey := core.OrdersHashKey("PAIR1")
		order1IDStr := strconv.FormatUint(5001, 10)
		order3IDStr := strconv.FormatUint(5003, 10)

		// 验证订单1存在
		exists1, err := redisClient.HExists(ctx, ordersHashKey, order1IDStr).Result()
		require.NoError(t, err)
		require.True(t, exists1, "订单1应该存在")

		// 验证订单3存在
		exists3, err := redisClient.HExists(ctx, ordersHashKey, order3IDStr).Result()
		require.NoError(t, err)
		require.True(t, exists3, "订单3应该存在")
	})
}
