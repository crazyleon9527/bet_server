package task

import (
	"context"
	"github.com/hashrace/bet-server/internal/config"
	"github.com/hashrace/bet-server/internal/service/task"
	"github.com/hashrace/bet-server/pkg/logger"
	"github.com/robfig/cron/v3"
	"go.uber.org/zap"
	"time"
)

// ScheduledJob 定义了一个定时任务的结构
type ScheduledJob struct {
	Name        string // 任务的唯一名称 (对应 AllJobs map 中的 key)
	Spec        string // Cron 表达式
	Description string // 任务的描述
	Enabled     bool   // 是否启用此任务
}

// IScheduler 定义了调度器的接口
type IScheduler interface {
	Start()
}

// Scheduler 结构体
type Scheduler struct {
	cfg                   *config.Config
	logger                *zap.Logger
	cron                  *cron.Cron
	topicJanitorService   task.TopicJanitorService
	reconciliationService task.ReconciliationService
	klineJanitorService   task.KlineJanitorService
}

// NewScheduler 构造函数
func NewScheduler(
	cfg *config.Config,
	logger *zap.Logger,
	topicJanitorService task.TopicJanitorService,
	reconciliationService task.ReconciliationService,
	klineJanitorService task.KlineJanitorService,
) IScheduler {
	loc, err := time.LoadLocation(cfg.ServiceSettings.Timezone)
	if err != nil {
		logger.Fatal("加载时区失败", zap.Error(err))
		return nil
	}

	c := cron.New(
		cron.WithLocation(loc),
		cron.WithChain(
			cron.DelayIfStillRunning(cron.DefaultLogger),
			cron.Recover(cron.DefaultLogger),
		),
	)
	return &Scheduler{
		cfg:                   cfg,
		logger:                logger,
		cron:                  c,
		topicJanitorService:   topicJanitorService,
		reconciliationService: reconciliationService,
		klineJanitorService:   klineJanitorService,
	}
}

// Start 启动所有已启用的定时任务
func (s *Scheduler) Start() {
	// 1. 从注册中心获取所有可用的任务实现
	allJobs := AllJobs(s.topicJanitorService, s.reconciliationService, s.klineJanitorService)

	// 2. 定义调度清单
	schedule := []ScheduledJob{
		{
			Name:        "ReEnqueueStuckOrdersJob",
			Spec:        "@every 5m", // 每5分钟执行一次
			Description: "巡检并重新入队卡住的 PENDING 订单",
			Enabled:     true,
		},
		{
			Name:        "CreateTopicJob",
			Spec:        "0 2 * * *", // 每天凌晨2点执行
			Description: "从模板库自动创建新话题",
			Enabled:     false,
		},
		{
			Name:        "CloseDueTopicsJob",
			Spec:        "@every 1m", // 每分钟执行一次
			Description: "扫描并关闭到期的话题",
			Enabled:     false,
		},
		{
			Name:        "ResolveClosedTopicsJob",
			Spec:        "@every 5m", // 每5分钟执行一次
			Description: "扫描并结算已关闭的话题",
			Enabled:     false,
		},
		{
			Name:        "DailyReconciliationJob",
			Spec:        "0 3 * * *", // 每天凌晨3点执行
			Description: "执行份额和手续费的每日对账",
			Enabled:     true,
		},
		{
			Name:        "AggregateKLinesJob",
			Spec:        "@every 1m", // 每分钟聚合K线数据
			Description: "每分钟聚合K线数据",
			Enabled:     true,
		},
	}

	// 3. 遍历调度清单，查找并注册任务
	for _, jobDef := range schedule {
		if jobDef.Enabled {
			jobToRun, ok := allJobs[jobDef.Name]
			if !ok {
				logger.Error(context.Background(), "定时任务错误：在注册中心找不到任务", zap.String("name", jobDef.Name))
			} else {
				entryID, err := s.cron.AddJob(jobDef.Spec, jobToRun)
				if err != nil {
					logger.Error(context.Background(), "添加定时任务失败", zap.String("desc", jobDef.Description), zap.Error(err))
				} else {
					logger.Info(context.Background(), "定时任务已添加",
						zap.String("description", jobDef.Description),
						zap.String("spec", jobDef.Spec),
						zap.Any("entryID", entryID),
					)
				}
			}
		} else {
			logger.Warn(context.Background(), "定时任务已禁用", zap.String("description", jobDef.Description))
		}
	}

	go s.cron.Start()
	logger.Info(context.Background(), "定时任务调度器已启动")
}
