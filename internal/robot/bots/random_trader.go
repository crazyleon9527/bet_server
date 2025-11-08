package bots

import (
	"context"
	"fmt"
	"github.com/google/uuid"
	"github.com/hashrace/bet-server/internal/robot/client"
	"github.com/shopspring/decimal"
	"log"
	"math/rand"
	"sync"
	"time"
)

// RandomTrader 结构体现在包含了所有配置参数和内部状态
type RandomTrader struct {
	ctx BotContext

	// 从配置文件加载的参数
	uid            uint64
	minIntervalSec int
	maxIntervalSec int
	minQty         int64
	maxQty         int64
	deviation      float64

	// 内部状态
	targets      []TradableTarget // 话题列表缓存
	mu           sync.RWMutex     // 用于保护缓存的读写锁
	updateTicker *time.Ticker     // 用于定时更新话题列表
}

func NewRandomTrader(ctx BotContext) Bot {
	return &RandomTrader{
		ctx:          ctx,
		updateTicker: time.NewTicker(1 * time.Minute), // 每分钟更新一次话题列表
	}
}

// updateTradableTargets 负责从API获取并更新可交易的话题列表缓存
func (b *RandomTrader) updateTradableTargets(ctx context.Context) {
	log.Printf("[%s] 正在更新可交易话题列表...", b.ctx.Name)

	currentTargets := GetTradableTargets(ctx, b.ctx.APIClient)

	b.mu.Lock() // 加写锁以安全地更新缓存
	b.targets = currentTargets
	b.mu.Unlock()

	log.Printf("[%s] 话题列表更新完毕，发现 %d 个可交易标的。", b.ctx.Name, len(b.targets))
}

// Run 是机器人的主执行函数
func (b *RandomTrader) Run(ctx context.Context) {
	log.Printf("[%s] 已启动...", b.ctx.Name)

	// 1. 在启动时一次性解析所有参数
	if uid, ok := b.ctx.Parameters["uid"].(int); ok {
		b.uid = uint64(uid)
	} else {
		log.Printf("[%s] 错误：配置文件中 uid 无效或缺失，机器人无法启动", b.ctx.Name)
		return
	}

	if val, ok := b.ctx.Parameters["order_interval_min_seconds"].(int); ok {
		b.minIntervalSec = val
	} else {
		b.minIntervalSec = 5
	}

	if val, ok := b.ctx.Parameters["order_interval_max_seconds"].(int); ok {
		b.maxIntervalSec = val
	} else {
		b.maxIntervalSec = 10
	}

	if val, ok := b.ctx.Parameters["quantity_min"].(int); ok {
		b.minQty = int64(val)
	} else {
		b.minQty = 10
	}

	if val, ok := b.ctx.Parameters["quantity_max"].(int); ok {
		b.maxQty = int64(val)
	} else {
		b.maxQty = 50
	}

	if val, ok := b.ctx.Parameters["price_deviation_percent"].(float64); ok {
		b.deviation = val
	} else {
		b.deviation = 0.03
	}

	// 2. 首次启动时，立刻更新一次话题列表
	b.updateTradableTargets(ctx)

	// 3. 设置交易定时器
	tradeTicker := time.NewTicker(time.Duration(b.minIntervalSec) * time.Second)
	defer tradeTicker.Stop()
	defer b.updateTicker.Stop()

	// 4. 进入主循环
	for {
		select {
		case <-ctx.Done():
			log.Printf("[%s] 正在关闭...", b.ctx.Name)
			return
		case <-b.updateTicker.C:
			// 定时更新话题列表缓存
			b.updateTradableTargets(ctx)
		case <-tradeTicker.C:
			// 执行随机下单
			b.placeRandomOrder(ctx)

			// 重置定时器以实现随机间隔
			if b.maxIntervalSec <= b.minIntervalSec {
				b.maxIntervalSec = b.minIntervalSec + 1
			}
			randInterval := rand.Intn(b.maxIntervalSec-b.minIntervalSec) + b.minIntervalSec
			tradeTicker.Reset(time.Duration(randInterval) * time.Second)
		}
	}
}

// placeRandomOrder 执行一次随机下单逻辑，它从内部缓存读取数据，不再调用API
func (b *RandomTrader) placeRandomOrder(ctx context.Context) {
	b.mu.RLock() // 加读锁以安全地读取缓存
	if len(b.targets) == 0 {
		b.mu.RUnlock()
		log.Printf("[%s] 缓存中暂无可交易的话题。", b.ctx.Name)
		return
	}
	// 随机选择一个交易标的
	target := b.targets[rand.Intn(len(b.targets))]
	b.mu.RUnlock() // 读取完毕，立即解锁

	// 随机决定买卖方向和数量
	side := "BUY"
	if rand.Intn(2) == 1 {
		side = "SELL"
	}
	quantity := b.minQty + rand.Int63n(b.maxQty-b.minQty+1)

	// 基于最新成交价和偏移量生成一个智能价格
	priceDeviation := decimal.NewFromFloat(b.deviation)
	priceOffset := target.LatestPrice.Mul(priceDeviation).Mul(decimal.NewFromFloat(rand.Float64()*2 - 1)) // 随机正负偏移
	price := target.LatestPrice.Add(priceOffset)

	// 确保价格在 (0, 1) 的有效范围内
	if price.LessThanOrEqual(decimal.Zero) {
		price = decimal.NewFromFloat(0.01)
	}
	if price.GreaterThanOrEqual(decimal.NewFromInt(1)) {
		price = decimal.NewFromFloat(0.99)
	}

	// 构造S2S下单请求
	priceStr := price.StringFixed(4)
	orderReq := client.PartnerCreateOrderDataRequest{
		Uid:       b.uid,
		TopicID:   target.TopicID,
		OptionID:  target.OptionID,
		OrderType: side,
		Category:  "LIMIT",
		Quantity:  fmt.Sprintf("%d", quantity),
		Price:     &priceStr,
		RequestID: uuid.New().String(),
	}

	// 发送下单请求
	_, err := b.ctx.APIClient.CreateOrder(ctx, orderReq)
	if err != nil {
		log.Printf("[%s] 错误：下单失败: %v", b.ctx.Name, err)
	} else {
		log.Printf("[%s] 下单成功: Uid(%d) %s %s 股 @ %s (TopicID: %d, OptionID: %d)",
			b.ctx.Name, b.uid, side, orderReq.Quantity, *orderReq.Price, target.TopicID, target.OptionID)
	}
}
