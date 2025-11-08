package bots

import (
	"context"
	"fmt"
	"github.com/google/uuid"
	"github.com/hashrace/bet-server/internal/robot/client"
	"github.com/shopspring/decimal"
	"log"
	"strings"
	"sync"
	"time"
)

// activeMarketOrders 用于追踪机器人在特定期权上挂出的买卖双边订单
type activeMarketOrders struct {
	BuyOrderID  uint64
	SellOrderID uint64
}

// MarketMaker 机器人结构体
type MarketMaker struct {
	ctx BotContext

	// 从配置文件加载的参数
	uid            uint64
	spread         decimal.Decimal
	orderQuantity  int64
	updateInterval time.Duration

	// 内部状态
	activeOrders map[uint64]activeMarketOrders // key: OptionID, value: {BuyOrderID, SellOrderID}
	mu           sync.Mutex                    // 使用普通互斥锁
}

func NewMarketMaker(ctx BotContext) Bot {
	return &MarketMaker{
		ctx:          ctx,
		activeOrders: make(map[uint64]activeMarketOrders),
	}
}

func (b *MarketMaker) Run(ctx context.Context) {
	log.Printf("[%s] 已启动...", b.ctx.Name)

	// 1. 在启动时一次性解析所有参数
	if uid, ok := b.ctx.Parameters["uid"].(int); ok {
		b.uid = uint64(uid)
	} else {
		log.Printf("[%s] 错误：配置文件中 uid 无效或缺失，机器人无法启动", b.ctx.Name)
		return
	}
	if val, ok := b.ctx.Parameters["spread"].(float64); ok {
		b.spread = decimal.NewFromFloat(val)
	} else {
		b.spread = decimal.NewFromFloat(0.02) // 默认值
	}
	if val, ok := b.ctx.Parameters["order_quantity"].(int); ok {
		b.orderQuantity = int64(val)
	} else {
		b.orderQuantity = 100 // 默认值
	}
	if val, ok := b.ctx.Parameters["update_interval_seconds"].(int); ok {
		b.updateInterval = time.Duration(val) * time.Second
	} else {
		b.updateInterval = 10 * time.Second // 默认值
	}

	ticker := time.NewTicker(b.updateInterval)
	defer ticker.Stop()

	// 首次启动时，立刻执行一次
	b.reconcileOrders(ctx)

	for {
		select {
		case <-ctx.Done():
			log.Printf("[%s] 正在关闭，开始清理所有挂单...", b.ctx.Name)
			b.cancelAllOrders(context.Background()) // 使用新的 context 确保清理操作能完成
			return
		case <-ticker.C:
			b.reconcileOrders(ctx)
		}
	}
}

// reconcileOrders 是做市商的核心逻辑：与市场状态同步，调整挂单
func (b *MarketMaker) reconcileOrders(ctx context.Context) {
	// 1. 获取当前所有可交易的话题 (此为网络IO，不应在锁内)
	targets := GetTradableTargets(ctx, b.ctx.APIClient)
	activeOptions := make(map[uint64]TradableTarget)
	for _, target := range targets {
		activeOptions[target.OptionID] = target
	}

	// 先收集需要操作的信息，再在锁外执行网络请求
	ordersToCancel := make(map[uint64]activeMarketOrders)

	b.mu.Lock()
	// 2. 找出已关闭市场的订单，准备取消
	for optionID, orders := range b.activeOrders {
		if _, exists := activeOptions[optionID]; !exists {
			ordersToCancel[optionID] = orders
			delete(b.activeOrders, optionID)
		}
	}
	// 3. 找出活跃市场中的旧订单，准备取消
	for optionID := range activeOptions {
		if oldOrders, exists := b.activeOrders[optionID]; exists {
			ordersToCancel[optionID] = oldOrders
		}
	}
	b.mu.Unlock() // 释放锁

	// 4. 在锁外执行所有取消订单的网络请求
	for optionID, orders := range ordersToCancel {
		log.Printf("[%s] 市场 %d 状态变更，正在清理旧订单...", b.ctx.Name, optionID)
		b.cancelOrderPair(ctx, optionID, orders)
	}

	// 5. 遍历当前所有活跃的市场，创建新挂单
	for optionID, target := range activeOptions {
		midPrice := target.LatestPrice
		halfSpread := b.spread.Div(decimal.NewFromInt(2))
		buyPrice := midPrice.Sub(halfSpread)
		sellPrice := midPrice.Add(halfSpread)

		if buyPrice.LessThanOrEqual(decimal.Zero) {
			buyPrice = decimal.NewFromFloat(0.0001)
		}
		if sellPrice.GreaterThanOrEqual(decimal.NewFromInt(1)) {
			sellPrice = decimal.NewFromFloat(0.9999)
		}

		// 在锁外创建新的买卖双边订单
		newOrders, err := b.placeOrderPair(ctx, target, buyPrice, sellPrice)
		if err != nil {
			// 如果下单失败，直接跳过，等待下一次轮询
			continue
		}

		// 仅在需要写入 map 时加锁 ---
		b.mu.Lock()
		b.activeOrders[optionID] = newOrders
		b.mu.Unlock()
	}
}

// placeOrderPair 负责挂出一对买卖订单
func (b *MarketMaker) placeOrderPair(ctx context.Context, target TradableTarget, buyPrice, sellPrice decimal.Decimal) (activeMarketOrders, error) {
	buyPriceStr := buyPrice.StringFixed(4)
	sellPriceStr := sellPrice.StringFixed(4)

	// 创建买单
	buyReq := client.PartnerCreateOrderDataRequest{
		Uid:       b.uid,
		TopicID:   target.TopicID,
		OptionID:  target.OptionID,
		OrderType: "BUY",
		Category:  "LIMIT",
		Quantity:  fmt.Sprintf("%d", b.orderQuantity),
		Price:     &buyPriceStr,
		RequestID: uuid.New().String(),
	}
	buyResp, errBuy := b.ctx.APIClient.CreateOrder(ctx, buyReq)

	// 创建卖单
	sellReq := client.PartnerCreateOrderDataRequest{
		Uid:       b.uid,
		TopicID:   target.TopicID,
		OptionID:  target.OptionID,
		OrderType: "SELL",
		Category:  "LIMIT",
		Quantity:  fmt.Sprintf("%d", b.orderQuantity),
		Price:     &sellPriceStr,
		RequestID: uuid.New().String(),
	}
	sellResp, errSell := b.ctx.APIClient.CreateOrder(ctx, sellReq)

	if errBuy != nil || errSell != nil {
		log.Printf("[%s] 错误：为期权 %d 创建双边订单失败: 买单错误: %v, 卖单错误: %v", b.ctx.Name, target.OptionID, errBuy, errSell)
		// 如果其中一个下单成功，另一个失败了，也应该把成功的那个取消掉，避免产生单边风险
		if errBuy == nil {
			_, cancelErr := b.ctx.APIClient.CancelOrder(ctx, client.PartnerCancelOrderDataRequest{Uid: b.uid, OrderID: buyResp.OrderID})
			if cancelErr != nil {
				log.Printf("[%s] 错误：清理失败的买单 %d 时出错: %v", b.ctx.Name, buyResp.OrderID, cancelErr)
			}
		}
		if errSell == nil {
			_, cancelErr := b.ctx.APIClient.CancelOrder(ctx, client.PartnerCancelOrderDataRequest{Uid: b.uid, OrderID: sellResp.OrderID})
			if cancelErr != nil {
				log.Printf("[%s] 错误：清理失败的卖单 %d 时出错: %v", b.ctx.Name, sellResp.OrderID, cancelErr)
			}
		}
		return activeMarketOrders{}, fmt.Errorf("place order pair failed")
	}

	log.Printf("[%s] 为期权 %d 成功挂单: 买@%s, 卖@%s", b.ctx.Name, target.OptionID, buyPriceStr, sellPriceStr)
	return activeMarketOrders{
		BuyOrderID:  buyResp.OrderID,
		SellOrderID: sellResp.OrderID,
	}, nil
}

// cancelOrderPair 取消一对订单
func (b *MarketMaker) cancelOrderPair(ctx context.Context, optionID uint64, orders activeMarketOrders) {
	_, err1 := b.ctx.APIClient.CancelOrder(ctx, client.PartnerCancelOrderDataRequest{Uid: b.uid, OrderID: orders.BuyOrderID})
	_, err2 := b.ctx.APIClient.CancelOrder(ctx, client.PartnerCancelOrderDataRequest{Uid: b.uid, OrderID: orders.SellOrderID})

	if err1 != nil && !strings.Contains(err1.Error(), "订单不存在或已完成") {
		log.Printf("[%s] 警告：为期权 %d 清理买单 %d 时出错: %v", b.ctx.Name, optionID, orders.BuyOrderID, err1)
	}
	if err2 != nil && !strings.Contains(err2.Error(), "订单不存在或已完成") {
		log.Printf("[%s] 警告：为期权 %d 清理卖单 %d 时出错: %v", b.ctx.Name, optionID, orders.SellOrderID, err2)
	}
}

// cancelAllOrders 在机器人关闭时，清理所有挂单
func (b *MarketMaker) cancelAllOrders(ctx context.Context) {
	b.mu.Lock()
	// 复制一份 map 来避免在遍历时修改
	ordersToCancel := make(map[uint64]activeMarketOrders)
	for k, v := range b.activeOrders {
		ordersToCancel[k] = v
	}
	b.mu.Unlock()

	var wg sync.WaitGroup
	for optionID, orders := range ordersToCancel {
		wg.Add(1)
		go func(optID uint64, ords activeMarketOrders) {
			defer wg.Done()
			b.cancelOrderPair(ctx, optID, ords)
		}(optionID, orders)
	}
	wg.Wait()
	log.Printf("[%s] 所有挂单清理完毕。", b.ctx.Name)
}
