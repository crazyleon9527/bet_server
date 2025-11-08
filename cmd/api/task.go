package main

import (
	"context"
	"fmt"
	"github.com/hashrace/bet-server/internal/bootstrap"
	"github.com/hashrace/bet-server/internal/config"
	"github.com/hashrace/bet-server/internal/task"
	"github.com/hashrace/bet-server/pkg/logger"
	"github.com/urfave/cli/v2"
	"go.uber.org/zap"
	"strings"
)

// taskCmd 启动服务器命令
var taskCmd = &cli.Command{
	Name:      "task",
	Aliases:   []string{"t"},
	Usage:     "手动执行一个已注册的定时任务",
	ArgsUsage: "<task_name>",
	Action: func(c *cli.Context) error {
		taskName := c.Args().First()
		if taskName == "" {
			return fmt.Errorf("错误: 请提供要执行的任务名称")
		}

		// 1. 加载配置并初始化日志，与 Run() 流程一致
		configPath := c.String("config")
		config.MustLoad(configPath)

		// 2. 构建依赖注入容器，以获取所有需要的 service 实例
		injector, cleanup, err := bootstrap.BuildInjector()
		if err != nil {
			return fmt.Errorf("依赖注入构建失败: %w", err)
		}
		defer cleanup()

		// 3. 从注册中心获取所有可用的任务
		allJobs := task.AllJobs(
			injector.TopicJanitorService,
			injector.ReconciliationService,
			injector.KlineJanitorService,
		)

		// 4. 查找并执行指定的任务
		jobToRun, ok := allJobs[taskName]
		if !ok {
			// 如果找不到任务，打印出所有可用的任务名以供参考
			var availableJobs []string
			for name := range allJobs {
				availableJobs = append(availableJobs, name)
			}
			logger.Error(context.Background(), "找不到指定的任务",
				zap.String("taskName", taskName),
				zap.String("available_tasks", strings.Join(availableJobs, ", ")),
			)
			return fmt.Errorf("错误: 任务 '%s' 未在注册中心定义", taskName)
		}

		logger.Info(context.Background(), "开始手动执行任务...", zap.String("taskName", taskName))

		// GenericCronJob 实现了 Run() 方法，该方法包含了完整的日志和计时逻辑
		jobToRun.Run()

		logger.Info(context.Background(), "任务执行完毕。", zap.String("taskName", taskName))
		return nil
	},
}
