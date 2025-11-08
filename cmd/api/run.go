package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/hashrace/bet-server/internal/bootstrap"
	"github.com/hashrace/bet-server/internal/config"
	"github.com/hashrace/bet-server/pkg/logger"
	"github.com/urfave/cli/v2"
	"go.uber.org/zap"
)

// runCmd 启动服务器命令
var runCmd = &cli.Command{
	Name:    "run",
	Aliases: []string{"r"},
	Usage:   "启动服务器",
	Action: func(c *cli.Context) error {
		// 加载配置文件
		configPath := c.String("config")
		config.MustLoad(configPath)

		// 启动应用
		return Run()
	},
}

// Run 负责启动应用并监听系统信号以实现优雅关闭。
func Run() error {

	// =================================================================
	//                      1. 初始化所有依赖
	// =================================================================
	// 调用 wire 自动生成的 BuildInjector 函数，
	// 它会一次性地创建并连接好所有组件 (Config, Logger, DB, Redis, Gin Engine...)
	injector, cleanup, err := bootstrap.BuildInjector()
	if err != nil {
		return fmt.Errorf("依赖注入构建失败: %w", err)
	}
	// 使用 defer 来确保在 Run 函数退出时，无论成功或失败，
	// 都会调用 cleanup 函数，从而优雅地关闭所有资源 (DB连接, 日志文件等)。
	defer cleanup()

	// =================================================================
	//             1.1. 执行启动时引擎恢复 (冷启动)
	// =================================================================
	// 在启动任何消费者之前，必须先将数据库中的活动订单恢复到 Redis 引擎中
	// 这确保了服务重启时数据的一致性
	logger.Info(context.Background(), "开始执行启动时订单簿恢复...")
	if err := injector.RecoveryService.RestoreOrderBook(context.Background()); err != nil {
		// 如果恢复失败，这是一个严重的数据不一致问题，必须阻止服务启动
		return fmt.Errorf("订单簿恢复过程中发生致命错误: %w", err)
	}
	logger.Info(context.Background(), "订单簿恢复成功，准备启动消费者...")

	// =================================================================
	//             1.2. 启动账户缓存预热
	// =================================================================
	go func() {
		warmUpCtx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		logger.Info(warmUpCtx, "开始执行启动时接入商账户缓存预热...")
		if err := injector.PartnerAccountCache.WarmUp(warmUpCtx, injector.Mysql); err != nil {
			logger.Error(warmUpCtx, "接入商账户缓存预热失败", zap.Error(err))
		}
	}()

	// =================================================================
	//            1.4. 启动订单处理器
	// =================================================================
	// 1.3.1. 订单结算处理器，结算partner的费用
	go func() {
		workerCtx := context.Background()
		consumerName := fmt.Sprintf("order-settlement-processor-%d", os.Getpid())
		logger.Info(workerCtx, "启动【阶段三：数据库订单结算处理器】...")
		injector.SettlementProcessorService.StartProcessing(workerCtx, consumerName)
	}()

	// --- 结算处理器 ---
	// 1.3.2. 订单待结算处理器，将订单结算状态改成“待结算”，订单状态改成“完成”，
	go func() {
		workerCtx := context.Background()
		consumerName := fmt.Sprintf("order-settlement-pending-processor-%d", os.Getpid())
		logger.Info(workerCtx, "启动【阶段三：数据库订单结算处理器】...")
		injector.SettlementPendingProcessorService.StartProcessing(workerCtx, consumerName)
	}()

	// 1.3.3. 订单已结算，订单归档和订单回调处理器，将订单归档到 OrderHistory并执行回调
	go func() {
		// 创建一个独立的上下文，以免受HTTP服务关闭的影响
		workerCtx := context.Background()
		consumerName := fmt.Sprintf("callback-consumer-%d", os.Getpid())
		logger.Info(workerCtx, "在进程内启动回调处理器...")
		injector.ArchiveProcessorService.StartProcessing(workerCtx, consumerName)
	}()

	// =================================================================
	//            1.4. 启动标准定时任务调度器
	// =================================================================
	// 不再需要手动的 goroutine，直接启动由 Wire 构建好的调度器。
	// 调度器内部已经处理了 goroutine 的启动。
	injector.Scheduler.Start()

	// =================================================================
	//                      2. 启动 HTTP 服务
	// =================================================================
	// 从全局配置中获取监听地址
	addr := config.Get().ServiceSettings.ListenAddress
	srv := &http.Server{
		Addr:    addr,
		Handler: injector.Engine, // 使用由 wire 注入的 Gin Engine
	}

	// 在一个独立的 goroutine 中启动服务，避免阻塞主线程
	go func() {
		logger.Info(context.Background(), "HTTP 服务正在启动", zap.String("address", srv.Addr))
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			// 如果服务启动失败 (例如端口被占用)，则记录致命错误并终止程序
			logger.Fatal(context.Background(), "HTTP 服务启动失败", zap.Error(err))
		}
	}()

	// =================================================================
	//                      3. 监听关闭信号
	// =================================================================
	// 创建一个通道来接收操作系统的中断信号
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)

	// 阻塞在此，直到接收到一个信号
	sig := <-quit
	logger.Info(context.Background(), "接收到系统信号，准备优雅关闭...", zap.String("signal", sig.String()))

	// =================================================================
	//                      4. 执行优雅关闭
	// =================================================================
	// 创建一个有超时的上下文，给予服务器 10 秒的时间来处理完剩余的请求
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// 调用 http.Server 内置的 Shutdown 方法
	if err := srv.Shutdown(ctx); err != nil {
		logger.Error(context.Background(), "HTTP 服务关闭时发生错误", zap.Error(err))
	}

	logger.Info(context.Background(), "服务已成功关闭")
	return nil
}
