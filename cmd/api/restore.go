package main

import (
	"fmt"
	"os"

	"github.com/hashrace/bet-server/internal/bootstrap"
	"github.com/urfave/cli/v2"
)

var restoreCmd = &cli.Command{
	Name:  "restore",
	Usage: "数据恢复功能",
	Subcommands: []*cli.Command{
		{
			Name:  "orderbook",
			Usage: "从数据库恢复 Redis 订单簿",
			Description: "从 MySQL 数据库查询所有活动订单，并将其恢复到 Redis 订单簿中。\n" +
				"此操作会清空 Redis 中现有的订单簿数据，然后从数据库重新构建。",
			Flags: []cli.Flag{
				&cli.BoolFlag{
					Name:    "yes",
					Aliases: []string{"y"},
					Usage:   "跳过确认提示，直接执行恢复操作",
				},
			},
			Action: func(c *cli.Context) error {
				// 显示警告信息
				fmt.Println("╔════════════════════════════════════════════════════════════╗")
				fmt.Println("║                      警告 (Warning)                        ║")
				fmt.Println("╠════════════════════════════════════════════════════════════╣")
				fmt.Println("║ 此操作将会：                                               ║")
				fmt.Println("║ 1. 清空 Redis 中所有现有的订单簿数据                      ║")
				fmt.Println("║ 2. 从 MySQL 数据库重新加载所有活动订单                    ║")
				fmt.Println("║ 3. 重建 Redis 订单簿                                       ║")
				fmt.Println("║                                                             ║")
				fmt.Println("║ 这是一个不可逆的操作！请确保您知道自己在做什么。           ║")
				fmt.Println("╚════════════════════════════════════════════════════════════╝")
				fmt.Println()

				// 确认操作
				if !c.Bool("yes") {
					fmt.Print("确认继续？(y/N): ")
					var confirm string
					if _, err := fmt.Scanln(&confirm); err != nil {
						return fmt.Errorf("读取用户输入失败: %w", err)
					}
					if confirm != "y" && confirm != "Y" {
						fmt.Println("操作已取消。")
						return nil
					}
					fmt.Println()
				} else {
					fmt.Println("使用 --yes 参数，跳过确认，直接执行...")
					fmt.Println()
				}

				// 加载配置并构建依赖
				configPath := c.String("config")
				bootstrap.MustLoadConfig(configPath)

				injector, cleanup, err := bootstrap.BuildInjector()
				if err != nil {
					return fmt.Errorf("依赖注入构建失败: %w", err)
				}
				defer cleanup()

				fmt.Println("开始恢复订单簿...")
				fmt.Println()

				// 获取 RecoveryService 并执行
				recoveryService := injector.RecoveryService
				if err := recoveryService.RestoreOrderBook(c.Context); err != nil {
					fmt.Fprintf(os.Stderr, "\n错误: 恢复订单簿失败: %v\n", err)
					return err
				}

				fmt.Println()
				fmt.Println("✓ 订单簿恢复成功完成！")
				return nil
			},
		},
	},
}
