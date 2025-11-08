package task

import (
	"context"
	"github.com/hashrace/bet-server/pkg/logger"
	"go.uber.org/zap"
	"time"
)

// JobFunc 定义了一个通用的任务函数签名
type JobFunc func(ctx context.Context) error

// GenericCronJob 是一个通用的定时任务结构体
type GenericCronJob struct {
	JobName string  // 任务名称，用于日志
	Func    JobFunc // 要执行的具体任务函数
}

// Run 是通用的执行方法，它会自动处理计时和日志记录
func (j *GenericCronJob) Run() {
	startTime := time.Now()
	var err error
	ctx := context.Background() // 为任务创建一个新的上下文

	defer func() {
		duration := time.Since(startTime)
		if err != nil {
			logger.Error(ctx, "通用定时任务执行失败",
				zap.String("job", j.JobName),
				zap.Error(err),
				zap.Time("start", startTime),
				zap.Time("end", time.Now()),
				zap.Duration("duration", duration),
			)
		} else {
			logger.Info(ctx, "通用定时任务执行成功",
				zap.String("job", j.JobName),
				zap.Time("start", startTime),
				zap.Time("end", time.Now()),
				zap.Duration("duration", duration),
			)
		}
	}()

	logger.Info(ctx, "开始执行通用定时任务",
		zap.String("job", j.JobName),
		zap.Time("start", startTime),
	)

	// 执行被包裹的具体任务函数
	err = j.Func(ctx)
}
