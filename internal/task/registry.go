package task

import (
	"context"
	"github.com/hashrace/bet-server/internal/service/task"
	"github.com/robfig/cron/v3"
)

// AllJobs 函数是我们的“任务注册中心”
func AllJobs(
	topicJanitorService task.TopicJanitorService,
	reconciliationService task.ReconciliationService,
	klineJanitorService task.KlineJanitorService,
) map[string]cron.Job {
	return map[string]cron.Job{
		"CreateTopicJob": &GenericCronJob{
			JobName: "CreateTopicJob",
			Func: func(ctx context.Context) error {
				return topicJanitorService.CreateTopicFromTemplate(ctx)
			},
		},
		"CloseDueTopicsJob": &GenericCronJob{
			JobName: "CloseDueTopicsJob",
			Func: func(ctx context.Context) error {
				return topicJanitorService.CloseDueTopics(ctx)
			},
		},
		"ResolveClosedTopicsJob": &GenericCronJob{
			JobName: "ResolveClosedTopicsJob",
			Func: func(ctx context.Context) error {
				return topicJanitorService.ResolveClosedTopics(ctx)
			},
		},
		"DailyReconciliationJob": &GenericCronJob{
			JobName: "DailyReconciliationJob",
			Func: func(ctx context.Context) error {
				reconciliationService.CheckLastDay(ctx)
				return nil
			},
		},
		"AggregateKLinesJob": &GenericCronJob{
			JobName: "AggregateKLinesJob",
			Func: func(ctx context.Context) error {
				klineJanitorService.AggregateKLines(ctx)
				return nil
			},
		},
	}
}
