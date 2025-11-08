package bots

import (
	"context"
	"github.com/hashrace/bet-server/internal/robot/client"
)

// Bot 定义了所有机器人都必须实现的接口
type Bot interface {
	// Run 是机器人的主循环，会阻塞运行
	Run(ctx context.Context)
}

// BotContext 包含了机器人运行时所需的所有上下文信息
type BotContext struct {
	Name       string
	APIClient  *client.Client
	Parameters map[string]interface{}
}
