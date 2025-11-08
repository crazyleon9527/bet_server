// @title           Bet Server API
// @version         1.0
// @description     一个为预测市场打造的高性能、多租户交易 API 中心。
// @description     This is the API documentation for the Bet Server project.

// @contact.name   API Support
// @contact.url    http://www.example.com/support
// @contact.email  support@example.com

// @license.name  MIT License
// @license.url   https://opensource.org/licenses/MIT

// @host      bet-server.hashrace.dev

// @securityDefinitions.apikey BearerAuth
// @in header
// @name Authorization
// @description Type "Bearer" followed by a space and a JWT token.
package main

import (
	"log"
	"os"

	"github.com/urfave/cli/v2"

	_ "github.com/hashrace/bet-server/docs"
)

// main 是应用程序的唯一入口。
func main() {
	app := &cli.App{
		Name:  "bet-server",
		Usage: "一个为预测市场打造的高性能、多租户交易 API 中心",
		Flags: []cli.Flag{
			&cli.StringFlag{
				Name:    "config",
				Aliases: []string{"c"},
				Value:   "./configs/config-local.yaml",
				Usage:   "配置文件路径",
			},
		},
		Commands: []*cli.Command{
			runCmd,
			versionCmd,
			taskCmd,
			restoreCmd,
		},
		// 设置默认命令为 run
		DefaultCommand: "run",
	}

	if err := app.Run(os.Args); err != nil {
		// 使用标准库 log 记录致命错误，因为此时 zap 可能还未初始化
		log.Fatalf("服务启动失败: %v", err)
	}
}
