package bots

import (
	"context"
	"github.com/hashrace/bet-server/internal/robot/client"
	"github.com/shopspring/decimal"
	"log"
)

// TradableTarget 定义了一个可交易的标的 (从 random_trader.go 移动到此处)
type TradableTarget struct {
	TopicID     uint64
	OptionID    uint64
	LatestPrice decimal.Decimal
}

// GetTradableTargets 【新】从API获取所有可交易的标的
// 这个函数会处理分页和 "SINGLE" / "MULTIPLE" 的话题类型
func GetTradableTargets(ctx context.Context, apiClient *client.Client) []TradableTarget {
	targets := make([]TradableTarget, 0)

	// 1. 调用新的 ListAllOpenTopics 获取所有话题（已处理分页）
	allTopics, err := apiClient.ListAllOpenTopics(ctx)
	if err != nil {
		log.Printf("通用工具：获取所有话题失败: %v", err)
		return targets
	}

	// 2. 遍历和“扁平化”话题列表
	for _, topic := range allTopics {
		// 只有 "OPEN" 状态的话题才能交易
		if topic.Status != "OPEN" {
			continue
		}

		if topic.Type == "SINGLE" && topic.Options != nil {
			// --- 处理独立话题 (Type="SINGLE", Pid=0) ---
			for _, option := range topic.Options {
				targets = append(targets, createTradableTarget(topic, option))
			}
		} else if topic.Type == "MULTIPLE" && topic.Children != nil {
			// --- 处理合集话题（遍历子话题）---
			for _, childTopic := range topic.Children {
				// 子话题也必须是 "OPEN" 状态
				if childTopic.Status != "OPEN" {
					continue
				}
				for _, option := range childTopic.Options {
					targets = append(targets, createTradableTarget(childTopic, option))
				}
			}
		}
	}

	return targets
}

// createTradableTarget 是一个辅助函数，用于从 Topic 和 Option 安全地创建 TradableTarget
func createTradableTarget(topic *client.Topic, option *client.Option) TradableTarget {
	var latestPrice = decimal.NewFromFloat(0.5) // 如果没有最新价，则使用0.5作为默认中间价
	if option.LatestPrice != nil && option.LatestPrice.IsPositive() {
		latestPrice = *option.LatestPrice
	}
	return TradableTarget{
		TopicID:     topic.ID,
		OptionID:    option.ID,
		LatestPrice: latestPrice,
	}
}
