package bootstrap

import (
	"github.com/gin-gonic/gin"
	"github.com/google/wire"
	"github.com/hashrace/bet-server/internal/cache"
	"github.com/hashrace/bet-server/internal/dao"
	"github.com/hashrace/bet-server/internal/service/cmdutil"
	"github.com/hashrace/bet-server/internal/service/core"
	"github.com/hashrace/bet-server/internal/service/processor"
	"github.com/hashrace/bet-server/internal/service/queue"
	task2 "github.com/hashrace/bet-server/internal/service/task"
	"github.com/hashrace/bet-server/internal/task"
	"github.com/hashrace/bet-server/internal/trader/engine"
	"github.com/hashrace/bet-server/internal/trader/engine/locker"
	"github.com/hashrace/bet-server/pkg/tx"
	influxdb2 "github.com/influxdata/influxdb-client-go/v2"
	redisgo "github.com/redis/go-redis/v9"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

// InjectorSet 是 Injector 自身的 provider 集合
var InjectorSet = wire.NewSet(wire.Struct(new(Injector), "*"))

// Injector 是最终的依赖注入容器，包含了应用启动所需的所有顶级组件
type Injector struct {
	Engine *gin.Engine
	Logger *zap.Logger
	Mysql  *gorm.DB
	Redis  redisgo.Cmdable
	Influx influxdb2.Client

	// 暴露交易引擎
	TraderEngine *engine.Engine

	// 暴露给顶层的服务
	OrderService          core.OrderService
	TopicJanitorService   task2.TopicJanitorService
	ReconciliationService task2.ReconciliationService
	KlineJanitorService   task2.KlineJanitorService
	RecoveryService       cmdutil.RecoveryService

	ArchiveProcessorService processor.OrderArchiveProcessorService

	SettlementProcessorService processor.OrderSettlementProcessorService

	SettlementPendingQueueService     queue.OrderSettlementPendingQueueService
	SettlementPendingProcessorService processor.OrderSettlementPendingProcessorService

	// 为 Janitor 协程暴露所需的依赖
	OrderRepository dao.OrderRepository

	// 暴露 IScheduler
	Scheduler           task.IScheduler
	Locker              locker.Locker
	TxManager           *tx.Manager
	PartnerAccountCache *cache.PartnerAccountCache
}
