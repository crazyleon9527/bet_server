package core

import (
	"fmt"

	"github.com/shopspring/decimal"
)

// BidsZSetKey 返回买盘 Sorted Set 的 Key
func BidsZSetKey(pair string) string {
	return fmt.Sprintf("trader:orderbook:{%s}:bids", pair)
}

// AsksZSetKey 返回卖盘 Sorted Set 的 Key
func AsksZSetKey(pair string) string {
	return fmt.Sprintf("trader:orderbook:{%s}:asks", pair)
}

// PriceLevelListKey 返回特定价格水平的订单队列 List 的 Key
func PriceLevelListKey(pair, side string, price decimal.Decimal) string {
	return fmt.Sprintf("trader:pricelevel:{%s}:%s:%s", pair, side, price.String())
}

// PriceLevelTotalHashKey 返回存储价格等级总量的 Hash 的 Key
// 用于优化 GetPriceLevels 性能，避免每次都遍历所有订单计算总量
func PriceLevelTotalHashKey(pair, side string) string {
	return fmt.Sprintf("trader:pricelevel_total:{%s}:%s", pair, side)
}

// OrdersHashKey 返回存储订单详情的 Hash 的 Key
func OrdersHashKey(pair string) string {
	return fmt.Sprintf("trader:orders:{%s}", pair)
}

// LockOrderBookKey 返回用于订单簿操作的分佈式锁的 Key
func LockOrderBookKey(pair string) string {
	return fmt.Sprintf("trader:lock:orderbook:{%s}", pair)
}

// LastTradePriceKey 返回最后一次成交价格的 Key
func LastTradePriceKey(pair string) string {
	return fmt.Sprintf("trader:last_trade_price:{%s}", pair)
}
