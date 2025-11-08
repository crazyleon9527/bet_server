package metrics

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

var (
	// OrdersProcessedTotal 记录处理的总订单数（Taker 订单）
	//
	// 标签 (Labels):
	// - pair: 交易对, e.g., "BTC-USDT"
	// - side: 订单方向, "BUY" or "SELL"
	OrdersProcessedTotal = promauto.NewCounterVec(
		prometheus.CounterOpts{
			Name: "betserver_matching_orders_processed_total",
			Help: "处理的撮合订单总数",
		},
		[]string{"pair", "side"},
	)

	// TradesTotal 记录产生的总成交笔数
	//
	// 标签 (Labels):
	// - pair: 交易对, e.g., "BTC-USDT"
	TradesTotal = promauto.NewCounterVec(
		prometheus.CounterOpts{
			Name: "betserver_matching_trades_total",
			Help: "产生的总成交笔数",
		},
		[]string{"pair"},
	)

	// MatchingLatencySeconds 记录撮合操作 (Submit/Cancel) 的延迟
	//
	// 标签 (Labels):
	// - pair: 交易对, e.g., "BTC-USDT"
	// - operation: 操作类型, "submit" or "cancel"
	MatchingLatencySeconds = promauto.NewHistogramVec(
		prometheus.HistogramOpts{
			Name:    "betserver_matching_latency_seconds",
			Help:    "撮合操作的延迟分布 (秒)",
			Buckets: prometheus.ExponentialBuckets(0.001, 2, 15), // 1ms to ~16s
		},
		[]string{"pair", "operation"},
	)

	// LockLatencySeconds 记录获取分佈式锁的延迟
	//
	// 标签 (Labels):
	// - pair: 交易对, e.g., "BTC-USDT"
	LockLatencySeconds = promauto.NewHistogramVec(
		prometheus.HistogramOpts{
			Name:    "betserver_matching_lock_latency_seconds",
			Help:    "获取分佈式锁的延迟分布 (秒)",
			Buckets: prometheus.ExponentialBuckets(0.0005, 2, 12), // 0.5ms to ~1s
		},
		[]string{"pair"},
	)
)
