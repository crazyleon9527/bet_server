package robot

import (
	"context"
	"fmt"
	"github.com/hashrace/bet-server/internal/robot/bots"
	"github.com/hashrace/bet-server/internal/robot/client"
	"log"
	"sync"
)

type Manager struct {
	config *Config
	ctx    context.Context
	cancel context.CancelFunc
	wg     *sync.WaitGroup
}

func NewManager(cfg *Config) *Manager {
	ctx, cancel := context.WithCancel(context.Background())
	return &Manager{
		config: cfg,
		ctx:    ctx,
		cancel: cancel,
		wg:     new(sync.WaitGroup),
	}
}

func (m *Manager) StartAll() {
	log.Println("机器人管理器启动...")
	for _, botCfg := range m.config.Bots {
		if !botCfg.Enabled {
			log.Printf("机器人 [%s] 已被禁用，跳过启动。", botCfg.Name)
			continue
		}

		// 1. 创建客户端实例
		apiClient, err := client.NewClient(
			m.config.ServerURL,
			botCfg.Credentials.ApiKey,
			botCfg.Credentials.ApiSecret,
		)
		if err != nil {
			log.Printf("错误：为机器人 [%s] 创建客户端失败: %v", botCfg.Name, err)
			continue
		}

		// 2. 执行S2S认证获取JWT
		uid := uint64(botCfg.Parameters["uid"].(int))
		username := fmt.Sprintf("robot_user_%d", uid)
		err = apiClient.Authenticate(m.ctx, uid, username)
		if err != nil {
			log.Printf("错误：机器人 [%s] S2S认证失败: %v", botCfg.Name, err)
			continue
		}
		log.Printf("机器人 [%s] S2S认证成功，已获取JWT。", botCfg.Name)

		// 3. 创建并启动机器人
		botCtx := bots.BotContext{
			Name:       botCfg.Name,
			APIClient:  apiClient,
			Parameters: botCfg.Parameters,
		}

		var bot bots.Bot
		switch botCfg.Strategy {
		case "RANDOM":
			bot = bots.NewRandomTrader(botCtx)
		case "MARKET_MAKER":
			bot = bots.NewMarketMaker(botCtx)
		case "MOMENTUM":
			bot = bots.NewMomentumTrader(botCtx)
		default:
			log.Printf("警告：未知的机器人策略 [%s]，跳过启动。", botCfg.Strategy)
			continue
		}

		m.wg.Add(1)
		go func(b bots.Bot) {
			defer m.wg.Done()
			b.Run(m.ctx)
		}(bot)
	}
}

func (m *Manager) StopAll() {
	log.Println("正在关闭所有机器人...")
	m.cancel()  // 发送关闭信号
	m.wg.Wait() // 等待所有机器人goroutine优雅退出
	log.Println("所有机器人已成功关闭。")
}
