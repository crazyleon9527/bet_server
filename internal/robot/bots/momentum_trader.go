package bots

import (
	"context"
	"fmt"
	"github.com/google/uuid"
	"github.com/hashrace/bet-server/internal/robot/client"
	"github.com/shopspring/decimal"
	"log"
	"sync"
	"time"
)

// PositionState 定义了机器人在某个市场上的持仓状态
type PositionState int

const (
	FLAT  PositionState = 0 // 无持仓
	LONG  PositionState = 1 // 持有多头（买入）
	SHORT PositionState = 2 // 持有空头（卖出）
)

// marketState 用于追踪每个市场的移动平均线和持仓状态
type marketState struct {
	PrevShortSMA decimal.Decimal
	PrevLongSMA  decimal.Decimal
	Position     PositionState
}

// tradeAction 封装了一个交易决策，在锁外执行
type tradeAction struct {
	ShouldTrade bool
	TopicID     uint64
	OptionID    uint64
	Side        string
	Price       decimal.Decimal
}

// MomentumTrader 机器人结构体
type MomentumTrader struct {
	ctx BotContext

	// 从配置文件加载的参数
	uid             uint64
	shortWindow     int
	longWindow      int
	tradeQuantity   int64
	checkInterval   time.Duration
	priceAggression decimal.Decimal // 下单积极性（滑点）

	// 内部状态
	marketStates map[uint64]*marketState // key: OptionID, value: state
	mu           sync.Mutex
}

func NewMomentumTrader(ctx BotContext) Bot {
	return &MomentumTrader{
		ctx:          ctx,
		marketStates: make(map[uint64]*marketState),
	}
}

func (b *MomentumTrader) Run(ctx context.Context) {
	log.Printf("[%s] 已启动...", b.ctx.Name)

	// 1. 解析参数
	if uid, ok := b.ctx.Parameters["uid"].(int); ok {
		b.uid = uint64(uid)
	} else {
		log.Printf("[%s] 错误: uid 无效或缺失", b.ctx.Name)
		return
	}
	if val, ok := b.ctx.Parameters["short_window"].(int); ok {
		b.shortWindow = val
	} else {
		b.shortWindow = 5
	}
	if val, ok := b.ctx.Parameters["long_window"].(int); ok {
		b.longWindow = val
	} else {
		b.longWindow = 20
	}
	if val, ok := b.ctx.Parameters["trade_quantity"].(int); ok {
		b.tradeQuantity = int64(val)
	} else {
		b.tradeQuantity = 50
	}
	if val, ok := b.ctx.Parameters["check_interval_seconds"].(int); ok {
		b.checkInterval = time.Duration(val) * time.Second
	} else {
		b.checkInterval = 30 * time.Second
	}
	// 新增参数：下单积极性，用于计算滑点
	if val, ok := b.ctx.Parameters["price_aggression"].(float64); ok {
		b.priceAggression = decimal.NewFromFloat(val)
	} else {
		b.priceAggression = decimal.NewFromFloat(0.005) // 默认0.5%
	}

	if b.shortWindow >= b.longWindow {
		log.Printf("[%s] 错误: short_window 必须小于 long_window", b.ctx.Name)
		return
	}

	ticker := time.NewTicker(b.checkInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			log.Printf("[%s] 正在关闭...", b.ctx.Name)
			return
		case <-ticker.C:
			b.analyzeMarketsAndTrade(ctx)
		}
	}
}

// analyzeMarketsAndTrade 是趋势机器人的核心逻辑
func (b *MomentumTrader) analyzeMarketsAndTrade(ctx context.Context) {
	targets := GetTradableTargets(ctx, b.ctx.APIClient)
	for _, target := range targets {
		topic := &client.Topic{ID: target.TopicID}
		option := &client.Option{ID: target.OptionID, LatestPrice: &target.LatestPrice}
		b.processSingleOption(ctx, topic, option)
	}
}

func (b *MomentumTrader) processSingleOption(ctx context.Context, topic *client.Topic, option *client.Option) {
	trades, err := b.ctx.APIClient.ListRecentTrades(ctx, option.ID, b.longWindow)
	if err != nil {
		log.Printf("[%s] 错误: %v", b.ctx.Name, err)
		return
	}
	if len(trades) < b.longWindow {
		return
	}

	currentShortSMA := calculateSMA(trades, b.shortWindow)
	currentLongSMA := calculateSMA(trades, b.longWindow)

	// 在锁内完成所有状态检查和决策
	b.mu.Lock()
	state, exists := b.marketStates[option.ID]
	if !exists {
		state = &marketState{Position: FLAT}
		b.marketStates[option.ID] = state
	}

	// 预设一个空的交易动作
	action := tradeAction{ShouldTrade: false}

	isGoldenCross := state.PrevShortSMA.LessThanOrEqual(state.PrevLongSMA) && currentShortSMA.GreaterThan(currentLongSMA)
	isDeathCross := state.PrevShortSMA.GreaterThanOrEqual(state.PrevLongSMA) && currentShortSMA.LessThan(currentLongSMA)

	// 更新历史SMA值
	state.PrevShortSMA = currentShortSMA
	state.PrevLongSMA = currentLongSMA

	if isGoldenCross && state.Position != LONG {
		log.Printf("[%s] 检测到期权 %d 出现金叉，准备买入（追涨）", b.ctx.Name, option.ID)
		state.Position = LONG
		action = tradeAction{
			ShouldTrade: true,
			TopicID:     topic.ID,
			OptionID:    option.ID,
			Side:        "BUY",
			// --- 使用最新价计算一个有竞争力的价格 ---
			Price: option.LatestPrice.Add(b.priceAggression),
		}
	} else if isDeathCross && state.Position != SHORT {
		log.Printf("[%s] 检测到期权 %d 出现死叉，准备卖出（杀跌）", b.ctx.Name, option.ID)
		state.Position = SHORT
		action = tradeAction{
			ShouldTrade: true,
			TopicID:     topic.ID,
			OptionID:    option.ID,
			Side:        "SELL",
			// --- 使用最新价计算一个有竞争力的价格 ---
			Price: option.LatestPrice.Sub(b.priceAggression),
		}
	}

	b.mu.Unlock() // 决策完成，释放锁

	// 在锁外根据决策执行交易
	if action.ShouldTrade {
		b.executeTrade(ctx, action)
	}
}

func (b *MomentumTrader) executeTrade(ctx context.Context, action tradeAction) {
	// 确保价格在 (0, 1) 的有效范围内
	price := action.Price
	if price.LessThanOrEqual(decimal.Zero) {
		price = decimal.NewFromFloat(0.0001)
	}
	if price.GreaterThanOrEqual(decimal.NewFromInt(1)) {
		price = decimal.NewFromFloat(0.9999)
	}
	priceStr := price.StringFixed(4)

	orderReq := client.PartnerCreateOrderDataRequest{
		Uid:       b.uid,
		TopicID:   action.TopicID,
		OptionID:  action.OptionID,
		OrderType: action.Side,
		Category:  "LIMIT",
		Quantity:  fmt.Sprintf("%d", b.tradeQuantity),
		Price:     &priceStr,
		RequestID: uuid.New().String(),
	}

	_, err := b.ctx.APIClient.CreateOrder(ctx, orderReq)
	if err != nil {
		log.Printf("[%s] 错误: 执行 %s 订单失败: %v", b.ctx.Name, action.Side, err)
		// 如果下单失败，重置仓位状态，以便下次可以重新决策
		b.mu.Lock()
		if state, ok := b.marketStates[action.OptionID]; ok {
			state.Position = FLAT
		}
		b.mu.Unlock()
	} else {
		log.Printf("[%s] 成功执行 %s 订单，期权 %d，价格 %s，数量 %d", b.ctx.Name, action.Side, action.OptionID, priceStr, b.tradeQuantity)
	}
}

// calculateSMA 计算简单移动平均线
func calculateSMA(trades []*client.Trade, window int) decimal.Decimal {
	if len(trades) < window {
		return decimal.Zero
	}
	sum := decimal.Zero
	// --- 小优化: 从最近的交易开始计算 ---
	for i := 0; i < window; i++ {
		sum = sum.Add(trades[i].Price)
	}
	return sum.Div(decimal.NewFromInt(int64(window)))
}
