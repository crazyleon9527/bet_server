package trader

import (
	"github.com/google/wire"
	"github.com/hashrace/bet-server/internal/trader/engine/core"
	"github.com/hashrace/bet-server/internal/trader/engine/locker"
	"github.com/hashrace/bet-server/internal/trader/engine/memery"
	"github.com/hashrace/bet-server/internal/trader/engine/metrics"
	"github.com/hashrace/bet-server/internal/trader/engine/redis"
)

// ProviderSet 是 trader 包中所有依赖注入提供者的集合
var ProviderSet = wire.NewSet(
	locker.NewRedisLocker,
	locker.NewMemeryLocker,

	redis.NewRedisOrderBook,
	memery.NewMemeryOrderBook,

	metrics.NewMetricsOrderBooker, // 提供带监控的装饰器
	wire.Bind(new(core.OrderBooker), new(*metrics.MetricsOrderBooker)),
)
