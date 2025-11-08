package core

import (
	"context"

	"github.com/shopspring/decimal"
)

// OrderBooker 是撮合引擎中订单簿的通用接口。
// 该接口定义了订单簿的核心操作：订单提交、订单取消和价格查询。
// 该接口支持多种实现方式，如内存实现（MemeryOrderBook）和 Redis 实现（RedisOrderBook）。
type OrderBooker interface {
	Pair() string
	// Submit 提交一个新订单进行撮合或挂单。
	//
	// 参数:
	//   - ctx: 上下文，用于控制请求生命周期和取消操作
	//   - order: 待提交的订单指针。注意：该方法会直接使用传入的 order 指针进行内部操作，
	//     可能会修改 order 对象的 Amount 等字段。调用方应确保传入的 order 是安全的副本，
	//     或者通过 Engine.SubmitOrder 调用，Engine 层会创建副本。
	//
	// 返回值:
	//   - []Event: 撮合产生的事件列表，可能包含以下类型：
	//     * TradeEvent: 成交事件，表示订单发生了撮合成交
	//     * OrderCreatedEvent: 订单创建事件，表示订单被成功挂入订单簿
	//     * OrderCompleteEvent: 订单完全成交事件，表示订单已全部成交
	//   - error: 提交过程中可能出现的错误，如获取订单簿锁失败等
	//
	// 设计说明:
	//   - 此接口层不负责创建副本，直接使用传入的 order 指针进行操作（性能优先）
	//   - 所有内部操作（撮合、挂单等）统一使用传入的 order 指针
	//   - 上层调用者（如 Engine.SubmitOrder）负责创建副本以保护调用方数据
	//   - 这种设计实现了职责分离：接口层专注业务逻辑，上层负责数据保护
	//
	// 注意:
	//   - 该方法会自动进行价格匹配和撮合，如果订单无法立即成交，会挂入订单簿等待撮合
	//   - 如果直接调用此方法，需要确保传入的 order 是副本，否则原始数据可能被修改
	Submit(ctx context.Context, order *Order) ([]Event, error)

	// Cancel 根据订单ID取消一个挂单。
	//
	// 参数:
	//   - ctx: 上下文，用于控制请求生命周期和取消操作
	//   - orderID: 需要取消的订单ID
	//
	// 返回值:
	//   - *Order: 被取消的订单的原始信息（包括订单ID、交易对、价格、数量等）
	//   - error: 取消过程中可能出现的错误，如订单不存在或已成交
	//
	// 注意:
	//   - 该方法只能取消尚未完全成交的挂单，已成交的订单无法取消
	//   - 如果订单不存在或已经成交，会返回相应的错误信息
	Cancel(ctx context.Context, orderID uint64) ([]Event, error)

	// GetLastTradePrice 获取指定交易对和方向的最后一次成交价格。
	//
	// 参数:
	//   - ctx: 上下文，用于控制请求生命周期
	//
	// 返回值:
	//   - decimal.Decimal: 最后一次成交的价格
	//   - error: 查询过程中可能出现的错误，如没有成交记录
	//
	// 注意:
	//   - 如果该交易对从未发生过成交，会返回错误
	//   - 不同方向的订单可能有不同的最后成交价
	GetLastTradePrice(ctx context.Context) (decimal.Decimal, error)

	// GetPriceLevels 获取指定交易对的买单和卖单价格等级有序列表。
	//
	// 参数:
	//   - ctx: 上下文，用于控制请求生命周期
	//   - pair: 交易对标识符，如 "BTC/USD"
	//
	// 返回值:
	//   - *OrderBookLevels: 包含买单和卖单价格等级的结构体：
	//     * Bids: 买单价格等级列表，按价格从高到低排序，每个价格等级包含：
	//       - Price: 该价格水平的价格
	//       - Total: 该价格水平的总订单量
	//     * Asks: 卖单价格等级列表，按价格从低到高排序，每个价格等级包含：
	//       - Price: 该价格水平的价格
	//       - Total: 该价格水平的总订单量
	//   - error: 查询过程中可能出现的错误
	//
	// 注意:
	//   - 买单（Bids）按价格从高到低排序，卖单（Asks）按价格从低到高排序
	//   - 如果该交易对没有挂单，对应方向会返回空列表，不会返回错误
	GetPriceLevels(ctx context.Context, pair string) (*OrderBookLevels, error)
}
