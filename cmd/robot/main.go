package main

import (
	"flag"
	"github.com/hashrace/bet-server/internal/robot"
	"log"
	"os"
	"os/signal"
	"syscall"
)

func main() {
	// 1. 设置命令行参数
	configFile := flag.String("c", "./configs/bots.yaml", "机器人配置文件路径")
	flag.Parse()

	// 2. 加载配置
	cfg, err := robot.LoadConfig(*configFile)
	if err != nil {
		log.Fatalf("加载机器人配置失败: %v", err)
	}

	// 3. 创建并启动机器人管理器
	manager := robot.NewManager(cfg)
	manager.StartAll()

	// 4. 监听系统信号，实现优雅关闭
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit // 阻塞直到接收到信号

	manager.StopAll()
}
