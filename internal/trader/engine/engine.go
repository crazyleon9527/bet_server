package engine

import (
	"context"
	"fmt"
	"sync"

	"github.com/hashrace/bet-server/internal/trader/engine/core"
	"github.com/hashrace/bet-server/internal/trader/engine/locker"
	"github.com/hashrace/bet-server/internal/trader/engine/memery"
	"github.com/hashrace/bet-server/internal/trader/engine/metrics"
	"github.com/redis/go-redis/v9"

	rds "github.com/hashrace/bet-server/internal/trader/engine/redis"
	"github.com/shopspring/decimal"
	"go.uber.org/zap"
)

// OrderBookMode 定义订单簿模式类型
type OrderBookMode string

const (
	// OrderBookModeRedis 使用 Redis 作为订单簿存储
	OrderBookModeRedis OrderBookMode = "redis"
	// OrderBookModeMemory 使用内存作为订单簿存储
	OrderBookModeMemory OrderBookMode = "memory"
)

// Engine 是撮合引擎的主入口，它是线程安全的。
type Engine struct {
	cfg *Config

	client redis.Cmdable
	locker locker.Locker

	logger *zap.Logger

	// orderBookCache 缓存已创建的 OrderBook 实例，key 为交易对名称
	orderBookCache sync.Map
}

// Config 用于配置引擎初始化参数。
type Config struct {
	OrderBookMode OrderBookMode // 订单簿模式: "redis" 或 "memory"
	MinPrice      uint64        // 最小价格限制，配置0表示不限制
	MaxPrice      uint64        // 最大价格限制，配置0表示不限制
	PriceDecimal  uint32        // 价格小数位数限制，配置0表示整数
	AmountDecimal uint32        // 数量小数位数限制，配置0表示整数
}

// NewEngine 创建一个新的撮合引擎实例。
// 签名被修改，以接收一个实现了 OrderBooker 接口的实例。
func NewEngine(config *Config, client redis.Cmdable, locker locker.Locker, logger *zap.Logger) *Engine {
	return &Engine{
		cfg:    config,
		client: client,
		locker: locker,
		logger: logger,
	}
}

// getOrCreateOrderBook 获取或创建指定交易对的 OrderBook 实例
// 使用缓存避免重复创建，提高性能
func (e *Engine) getOrCreateOrderBook(pair string) core.OrderBooker {
	// 尝试从缓存获取
	if cached, ok := e.orderBookCache.Load(pair); ok {
		return cached.(core.OrderBooker)
	}

	// 缓存未命中，创建新的 OrderBook
	var orderBook core.OrderBooker
	if e.cfg == nil || e.cfg.OrderBookMode == OrderBookModeRedis {
		orderBook = rds.NewRedisOrderBook(pair, e.client, e.locker, e.logger)
	} else {
		orderBook = memery.NewMemeryOrderBook(pair, e.locker, e.logger)
	}

	// 包装指标监控
	orderBook = metrics.NewMetricsOrderBooker(orderBook)

	// 存入缓存（如果已存在则返回已存在的实例，确保单例）
	actual, _ := e.orderBookCache.LoadOrStore(pair, orderBook)
	return actual.(core.OrderBooker)
}

// SubmitOrder 提交一个新订单到引擎。
//
// 参数:
//   - ctx: 上下文，用于控制请求生命周期
//   - order: 待提交的订单（值传递）。注意：值传递会自动创建副本，
//     因此该方法不会修改调用方的 order 对象，调用方的 order 对象保持不变。
//
// 返回值:
//   - []core.Event: 撮合产生的事件列表
//   - error: 提交过程中可能出现的错误
//
// 注意:
//   - 传入的 order 对象不会被修改，可以在调用后继续使用
//   - 内部会根据配置的订单簿模式（redis 或 memory）创建相应的 OrderBooker 实例
//   - 值传递语义清晰，明确表示不会修改调用方的数据
func (e *Engine) SubmitOrder(ctx context.Context, order core.Order) ([]core.Event, error) {
	if order.ID == 0 {
		return nil, core.ErrOrderId
	}

	// 校验订单的买卖方向和订单类型
	if order.Side != core.Buy && order.Side != core.Sell {
		return nil, core.ErrOrderSide
	}
	if order.Type == "" {
		return nil, core.ErrOrderType
	}
	// 校验市价单的特殊要求
	if order.Type == core.Market {
		if order.Side == core.Buy {
			// 市价买单：total 必须大于 0
			if order.Total.LessThanOrEqual(decimal.Zero) {
				return nil, core.ErrTotal
			}
		} else {
			// 市价卖单：amount 必须大于 0
			if order.Amount.LessThanOrEqual(decimal.Zero) {
				return nil, core.ErrAmount
			}
		}
	} else {
		// 限价单：价格和数量都要求大于0
		if order.Price.LessThanOrEqual(decimal.Zero) {
			return nil, core.ErrPriceTooLow
		}
		if order.Amount.LessThanOrEqual(decimal.Zero) {
			return nil, core.ErrAmount
		}
	}

	// 如果有配置，进行价格验证
	if e.cfg != nil {
		if err := e.validatePrice(order.Price); err != nil {
			return nil, err
		}
		if err := e.validateAmount(order.Amount); err != nil {
			return nil, err
		}
	}

	orderBook := e.getOrCreateOrderBook(order.Pair)

	// 值传递已经创建了副本，取地址传递给底层（底层需要指针）
	return orderBook.Submit(ctx, &order)
}

// validatePrice 验证价格是否符合配置限制
func (e *Engine) validatePrice(price decimal.Decimal) error {
	cfg := e.cfg

	// 验证最小价格
	if cfg.MinPrice > 0 {
		minPrice := decimal.NewFromInt(int64(cfg.MinPrice))
		if price.LessThan(minPrice) {
			return core.ErrPriceTooLow
		}
	}

	// 验证最大价格
	if cfg.MaxPrice > 0 {
		maxPrice := decimal.NewFromInt(int64(cfg.MaxPrice))
		if price.GreaterThan(maxPrice) {
			return core.ErrPriceTooHigh
		}
	}

	if cfg.PriceDecimal == 0 {
		// PriceDecimal 等于0时，只允许整数
		if !price.Equal(price.Truncate(0)) {
			return core.ErrPriceDecimal
		}
	} else if cfg.PriceDecimal > 0 {
		// PriceDecimal 大于0时，需要验证最多有多少位小数
		if price.Exponent() < 0 {
			decimalPlaces := -price.Exponent()
			if decimalPlaces > int32(cfg.PriceDecimal) {
				return core.ErrPriceDecimal
			}
		}
	}

	return nil
}

// validateAmount 验证数量是否符合配置限制
func (e *Engine) validateAmount(amount decimal.Decimal) error {
	cfg := e.cfg

	if cfg.AmountDecimal == 0 {
		// AmountDecimal 等于0时，只允许整数
		if !amount.Equal(amount.Truncate(0)) {
			return core.ErrAmountDecimal
		}
	} else if cfg.AmountDecimal > 0 {
		// AmountDecimal 大于0时，需要验证最多有多少位小数
		if amount.Exponent() < 0 {
			decimalPlaces := -amount.Exponent()
			if decimalPlaces > int32(cfg.AmountDecimal) {
				return core.ErrAmountDecimal
			}
		}
	}

	return nil
}

// CancelOrder 取消一个已存在的订单。
func (e *Engine) CancelOrder(ctx context.Context, pair string, orderID uint64) ([]core.Event, error) {
	orderBook := e.getOrCreateOrderBook(pair)
	return orderBook.Cancel(ctx, orderID)
}

// GetLastTradePrice 获取指定交易对的最后一次成交价格
// 如果最后交易价格为空，则从价格等级计算中间价（最高买单 + 最低卖单）/ 2
// 如果价格等级也为空，则返回默认值 0.5
func (e *Engine) GetLastTradePrice(ctx context.Context, pair string) decimal.Decimal {
	orderBook := e.getOrCreateOrderBook(pair)

	// 首先尝试获取最后交易价格
	lastPrice, err := orderBook.GetLastTradePrice(ctx)
	if err == nil && !lastPrice.IsZero() {
		return lastPrice
	}

	// 如果最后交易价格为空，从价格等级计算中间价
	levels, err := orderBook.GetPriceLevels(ctx, pair)
	if err != nil {
		// 如果获取价格等级失败，返回默认值 0.5
		return decimal.NewFromFloat(0.5)
	}

	// 计算中间价：需要最高买单和最低卖单
	var highestBid, lowestAsk decimal.Decimal

	// 获取最高买单（Bids 按从高到低排序，第一个就是最高价）
	if len(levels.Bids) > 0 {
		highestBid = levels.Bids[0].Price
	}

	// 获取最低卖单（Asks 按从低到高排序，第一个就是最低价）
	if len(levels.Asks) > 0 {
		lowestAsk = levels.Asks[0].Price
	}

	// 如果既有买单又有卖单，计算中间价
	if !highestBid.IsZero() && !lowestAsk.IsZero() {
		midPrice := highestBid.Add(lowestAsk).Div(decimal.NewFromInt(2))
		return midPrice
	}

	// 如果只有买单，使用买单价格
	if !highestBid.IsZero() {
		return highestBid
	}

	// 如果只有卖单，使用卖单价格
	if !lowestAsk.IsZero() {
		return lowestAsk
	}

	// 如果买卖单都为空，返回默认值 0.5
	return decimal.NewFromFloat(0.5)
}

// GetPriceLevels 获取指定交易对的买单和卖单价格等级有序列表。
func (e *Engine) GetPriceLevels(ctx context.Context, pair string) (*core.OrderBookLevels, error) {
	orderBook := e.getOrCreateOrderBook(pair)
	return orderBook.GetPriceLevels(ctx, pair)
}

// RebuildOrderBook 从提供的订单列表重建完整订单簿
// 这是 trader engine 的核心功能，用于从持久化存储恢复订单簿状态
// 参数:
//   - ctx: 上下文，用于控制请求生命周期
//   - orders: 需要重建的所有订单列表
//
// 注意:
//   - Engine 不关心订单来源，只负责按交易对分组并重建
//   - 调用方负责从数据库查询订单并转换为 core.Order
func (e *Engine) RebuildOrderBook(ctx context.Context, orders []*core.Order) error {
	// 如果配置是内存模式，不需要重建
	if e.cfg != nil && e.cfg.OrderBookMode == OrderBookModeMemory {
		e.logger.Info("内存模式不需要重建订单簿")
		return nil
	}

	// 1. 按交易对分组
	pairOrders := make(map[string][]*core.Order)
	for _, order := range orders {
		if order.Pair == "" {
			e.logger.Warn("订单的交易对为空，跳过该订单", zap.Uint64("orderId", order.ID))
			continue
		}
		pairOrders[order.Pair] = append(pairOrders[order.Pair], order)
	}

	// 2. 清除所有交易对的旧数据并重建
	// 2.1 清除所有交易对的旧数据（一次性清除）
	if err := e.clearAllOrderBookData(ctx); err != nil {
		return fmt.Errorf("清空所有订单簿数据失败: %w", err)
	}

	totalRebuiltCount := 0
	for pair, pairOrdersList := range pairOrders {
		// 2.2 创建 OrderBook 并使用 Submit 方法添加订单
		// 由于数据已经清空，Submit 只会挂单，不会撮合
		orderBook := e.getOrCreateOrderBook(pair)
		for _, order := range pairOrdersList {
			// 创建订单副本避免修改原始数据
			orderCopy := *order
			if _, err := orderBook.Submit(ctx, &orderCopy); err != nil {
				return fmt.Errorf("重建交易对 %s 的订单 %d 失败: %w", pair, order.ID, err)
			}
		}
		totalRebuiltCount += len(pairOrdersList)
		e.logger.Info("成功重建交易对", zap.String("pair", pair), zap.Int("count", len(pairOrdersList)))
	}

	e.logger.Info("订单簿冷启动恢复成功完成！", zap.Int("totalRebuiltOrders", totalRebuiltCount))
	return nil
}

// clearAllOrderBookData 清除所有交易对的订单簿 Redis 数据
// 使用统一的通用模式收集所有 trader 相关的 key，然后一次性删除
func (e *Engine) clearAllOrderBookData(ctx context.Context) error {
	// 只有 Redis 模式才需要清除数据
	if e.cfg != nil && e.cfg.OrderBookMode == OrderBookModeMemory {
		return nil
	}

	// 使用通用的前缀模式扫描所有 trader 相关的 key
	pattern := "trader:*"

	// 收集所有需要删除的 key（使用 map 去重）
	keySet := make(map[string]bool)
	var cursor uint64
	for {
		keys, nextCursor, err := e.client.Scan(ctx, cursor, pattern, 1000).Result()
		if err != nil {
			return fmt.Errorf("扫描 Redis key 失败 (pattern: %s): %w", pattern, err)
		}
		for _, key := range keys {
			keySet[key] = true
		}
		cursor = nextCursor
		if cursor == 0 {
			break
		}
	}

	// 转换为切片并一次性删除
	keysToDelete := make([]string, 0, len(keySet))
	for key := range keySet {
		keysToDelete = append(keysToDelete, key)
	}

	if len(keysToDelete) > 0 {
		if err := e.client.Del(ctx, keysToDelete...).Err(); err != nil {
			return fmt.Errorf("删除 Redis key 失败: %w", err)
		}
		e.logger.Info("清空所有订单簿数据完成", zap.Int("deletedKeys", len(keysToDelete)))
	}
	return nil
}
