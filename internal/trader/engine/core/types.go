package core

import (
	"errors"

	"github.com/shopspring/decimal"
)

// =================================================================================================
// Input Data Structures (输入数据结构)
// =================================================================================================

var (
	ErrInvalidPair = errors.New("invalid trading pair")
)

// OrderSide 定义订单的买卖方向
type OrderSide string

// OrderType 定义订单类型
type OrderType string

// TimeInForce 定义订单的有效时间策略
type TimeInForce string

const (
	Buy  OrderSide = "BUY"
	Sell OrderSide = "SELL"
)
const (
	// Limit 限价单（GTC），以特定或更优价格买入或卖出
	Limit OrderType = "LIMIT"

	// Market 市价单（IOC），以最佳市价买入或卖出
	Market OrderType = "MARKET"
)

const (
	// GTC - Good-'Til-Cancelled (当日有效，直到取消)
	// 挂单长期有效：订单将持续有效，直到用户主动取消，或者订单被完全成交。
	// 在许多交易所，GTC订单通常在每日收盘后仍然保留，并延续到下一个交易日，直到被取消或执行。
	GTC TimeInForce = "GTC"

	// IOC - Immediate-Or-Cancel (立即成交，否则取消)
	// 部分立即成交：订单提交后，交易所会立即尝试以可行的价格成交尽可能多的数量。
	// 任何未立即成交的剩余数量（无论多小）都会被系统立即自动取消，不会留在市场上等待。
	IOC TimeInForce = "IOC"

	// FOK - Fill-Or-Kill (全部成交，否则取消)
	// 全部立即成交：订单提交后，必须在提交的当下以指定价格完全成交全部数量。
	// 如果无法立即将所有数量全部成交，则整个订单（包括已经可以成交的部分）都会被系统立即自动取消。
	FOK TimeInForce = "FOK"
)

// Order 是提交给引擎的核心订单对象。
// 用户在与引擎交互时，需要创建并填充此结构。
type Order struct {
	ID     uint64
	Pair   string
	Side   OrderSide
	Type   OrderType
	Price  decimal.Decimal
	Amount decimal.Decimal
	Total  decimal.Decimal
}

// GetId 以下方法使得 *core.Order 实现了 skiplist.INodeValue 接口
func (o *Order) GetId() uint64               { return o.ID }
func (o *Order) GetAmount() decimal.Decimal  { return o.Amount }
func (o *Order) SetAmount(d decimal.Decimal) { o.Amount = d }

// =================================================================================================
// Output Event System (输出事件系统)
// =================================================================================================

// Event 是所有引擎操作结果的通用接口。
// 用户可以通过类型断言 (type switch) 来处理不同类型的事件。
type Event interface {
	// Type 返回事件的字符串表示形式, 如 "TRADE", "ORDER_CREATED"。
	Type() string
}

// TradeEvent 代表一笔成交。当一个买单和一个卖单匹配时，会产生此事件。
// Maker（挂单者）：订单已在订单簿中等待匹配的订单ID
// Taker（吃单者）：主动进入匹配流程的新订单ID
type TradeEvent struct {
	Pair      string          `json:"pair"`
	MakerID   uint64          `json:"makerId"`   // 挂单者订单ID，该订单已在订单簿中等待
	TakerID   uint64          `json:"takerId"`   // 吃单者订单ID，该订单主动与订单簿中的订单匹配
	Price     decimal.Decimal `json:"price"`     // 成交价格，通常采用Maker订单的价格
	Amount    decimal.Decimal `json:"amount"`    // 成交数量
	Timestamp uint64          `json:"timestamp"` // 成交时间戳
}

func (e TradeEvent) Type() string { return "TRADE" }

// OrderCreatedEvent 代表一个新订单被成功放入订单簿。
type OrderCreatedEvent struct {
	ID     uint64          `json:"id"`
	Pair   string          `json:"pair"`
	Side   OrderSide       `json:"side"`
	Price  decimal.Decimal `json:"price"`
	Amount decimal.Decimal `json:"amount"` // 订单剩余数量
}

func (e OrderCreatedEvent) Type() string { return "ORDER_CREATED" }

// OrderCancelledEvent 代表一个订单被成功取消。
type OrderCancelledEvent struct {
	ID     uint64          `json:"id"`
	Pair   string          `json:"pair"`
	Side   OrderSide       `json:"side"`
	Price  decimal.Decimal `json:"price"`
	Amount decimal.Decimal `json:"amount"` // 订单剩余数量
}

func (e OrderCancelledEvent) Type() string { return "ORDER_CANCELLED" }

// OrderCompleteEvent 代表一个订单完成，在引擎内完全成交。如果持久层丢失事件，则可能不完全成交。
type OrderCompleteEvent struct {
	ID   uint64 `json:"id"`
	Pair string `json:"pair"`
}

func (e OrderCompleteEvent) Type() string { return "ORDER_FULLY_FILLED" }

// =================================================================================================
// Price Level (价格等级)
// =================================================================================================

// PriceLevel 表示订单簿中的一个价格等级，包含该价格水平的价格和总订单量。
type PriceLevel struct {
	Price decimal.Decimal `json:"price"` // 该价格水平的价格
	Total decimal.Decimal `json:"total"` // 该价格水平的总订单量
}

// OrderBookLevels 包含买单和卖单的价格等级列表。
type OrderBookLevels struct {
	Bids []PriceLevel `json:"bids"` // 买单价格等级列表，按价格从高到低排序
	Asks []PriceLevel `json:"asks"` // 卖单价格等级列表，按价格从低到高排序
}
