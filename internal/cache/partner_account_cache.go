package cache

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/hashrace/bet-server/internal/model/entity"
	"github.com/redis/go-redis/v9"
	"github.com/shopspring/decimal"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

// 将脚本文本定义为 const 字符串
const (
	scriptFreezeText = `
		local balance_str = redis.call('HGET', KEYS[1], 'balance')
		local frozen_str = redis.call('HGET', KEYS[1], 'frozen')
		if not balance_str then balance_str = '0' end
		if not frozen_str then frozen_str = '0' end
		local balance = tonumber(balance_str)
		local frozen = tonumber(frozen_str)
		local required_cost = tonumber(ARGV[1])
		if required_cost <= 0 then
			return -2
		end
		local available = balance - frozen
		if available >= required_cost then
			redis.call('HINCRBYFLOAT', KEYS[1], 'frozen', required_cost)
			return 1
		else
			return 0
		end
	`

	scriptUnfreezeText = `
		local release_cost = tonumber(ARGV[1])
		if release_cost <= 0 then
			return -2
		end
		local frozen_str = redis.call('HGET', KEYS[1], 'frozen')
		if not frozen_str then frozen_str = '0' end
		local frozen = tonumber(frozen_str)
		if frozen < release_cost then
			redis.call('HSET', KEYS[1], 'frozen', '0')
			return -1
		else
			redis.call('HINCRBYFLOAT', KEYS[1], 'frozen', -release_cost)
			return 1
		end
	`

	scriptSetCacheText = `
        redis.call('HMSET', KEYS[1], 'balance', ARGV[1], 'frozen', ARGV[2])
        return 1
    `
)

// 使用 const 字符串初始化 redis.Script 对象
var (
	scriptFreeze   = redis.NewScript(scriptFreezeText)
	scriptUnfreeze = redis.NewScript(scriptUnfreezeText)
	scriptSetCache = redis.NewScript(scriptSetCacheText)
)

// PartnerAccountCache 负责接入商账户余额的缓存操作
type PartnerAccountCache struct {
	client   redis.Cmdable
	cacheTTL time.Duration
	logger   *zap.Logger
}

// NewPartnerAccountCache 创建一个新的缓存实例
func NewPartnerAccountCache(client redis.Cmdable, logger *zap.Logger) *PartnerAccountCache {
	return &PartnerAccountCache{
		client:   client,
		cacheTTL: 10 * time.Minute, // 10分钟TTL，防止脏数据
		logger:   logger.With(zap.String("module", "PartnerAccountCache")),
	}
}

// generateCacheKey 生成统一的缓存键
func (c *PartnerAccountCache) generateCacheKey(partnerID uint64) string {
	return fmt.Sprintf("partner:cache:%d", partnerID)
}

// GetAccount 从缓存中获取账户的 Balance 和 Frozen
func (c *PartnerAccountCache) GetAccount(ctx context.Context, partnerID uint64) (decimal.Decimal, decimal.Decimal, error) {
	key := c.generateCacheKey(partnerID)

	// 使用 HMGET 一次性获取 balance 和 frozen
	vals, err := c.client.HMGet(ctx, key, "balance", "frozen").Result()
	if err != nil {
		return decimal.Zero, decimal.Zero, fmt.Errorf("cache miss or error: %w", err)
	}

	var balance, frozen decimal.Decimal

	// 解析 Balance
	if vals[0] == nil {
		// 键存在，但 'balance' 字段不存在
		balance = decimal.Zero
	} else if balanceStr, ok := vals[0].(string); ok {
		balance, err = decimal.NewFromString(balanceStr)
		if err != nil {
			c.logger.Warn("Failed to parse cached balance", zap.String("key", key), zap.String("value", balanceStr))
			balance = decimal.Zero
		}
	}

	// 解析 Frozen
	if vals[1] == nil {
		// 键存在，但 'frozen' 字段不存在
		frozen = decimal.Zero
	} else if frozenStr, ok := vals[1].(string); ok {
		frozen, err = decimal.NewFromString(frozenStr)
		if err != nil {
			c.logger.Warn("Failed to parse cached frozen", zap.String("key", key), zap.String("value", frozenStr))
			frozen = decimal.Zero
		}
	}

	return balance, frozen, nil
}

// SetBalanceAndFrozen 将数据库中的数据原子性地设置到缓存中（用于预热或缓存失效后的回写）
func (c *PartnerAccountCache) SetBalanceAndFrozen(ctx context.Context, partnerID uint64, balance decimal.Decimal, frozen decimal.Decimal) error {
	key := c.generateCacheKey(partnerID)
	args := []interface{}{
		balance.String(),
		frozen.String(),
	}

	// 执行 Lua 脚本 (HMSET)
	_, err := scriptSetCache.Run(ctx, c.client, []string{key}, args...).Result()
	if err != nil {
		c.logger.Error("执行 SetBalanceAndFrozen Lua 脚本失败",
			zap.Error(err),
			zap.Uint64("partnerID", partnerID),
		)
		return errors.New("设置缓存失败")
	}

	// 设置过期时间
	c.client.Expire(ctx, key, c.cacheTTL)
	return nil
}

// Delete 在数据库更新成功后，删除缓存 (Write-Invalidation 策略)
func (c *PartnerAccountCache) Delete(ctx context.Context, partnerID uint64) error {
	key := c.generateCacheKey(partnerID)
	if err := c.client.Del(ctx, key).Err(); err != nil {
		c.logger.Error("failed to delete cache (invalidation)",
			zap.String("key", key),
			zap.Error(err),
		)
		return err
	}
	return nil
}

// Freeze 原子性冻结缓存
func (c *PartnerAccountCache) Freeze(ctx context.Context, partnerID uint64, amount decimal.Decimal) error {
	keys := []string{c.generateCacheKey(partnerID)}
	args := []interface{}{amount.String()}

	result, err := scriptFreeze.Run(ctx, c.client, keys, args...).Result()
	if err != nil {
		c.logger.Error("执行 Freeze Lua 脚本失败",
			zap.Error(err),
			zap.Uint64("partnerID", partnerID),
		)
		return errors.New("服务暂时不可用，请稍后重试")
	}

	retCode, ok := result.(int64)
	if !ok {
		return errors.New("服务内部错误：无法解析脚本返回值")
	}

	switch retCode {
	case 1:
		return nil // 成功
	case 0:
		return errors.New("接入商可用余额不足")
	case -2:
		return errors.New("冻结金额非法")
	default:
		return errors.New("服务内部错误：未知的脚本返回码")
	}
}

// Unfreeze 原子性解冻缓存
func (c *PartnerAccountCache) Unfreeze(ctx context.Context, partnerID uint64, amount decimal.Decimal) error {
	keys := []string{c.generateCacheKey(partnerID)}
	args := []interface{}{amount.String()}

	result, err := scriptUnfreeze.Run(ctx, c.client, keys, args...).Result()
	if err != nil {
		c.logger.Error("执行 Unfreeze Lua 脚本失败",
			zap.Error(err),
			zap.Uint64("partnerID", partnerID),
		)
		return errors.New("服务暂时不可用，请稍后重试")
	}

	retCode, ok := result.(int64)
	if !ok {
		return errors.New("服务内部错误：无法解析脚本返回值")
	}

	switch retCode {
	case 1:
		return nil // 成功
	case -1:
		c.logger.Warn("接入商缓存发生过度解冻 (已修正为0)",
			zap.Uint64("partnerID", partnerID),
			zap.String("amount", amount.String()),
		)
		return nil
	case -2:
		return errors.New("解冻金额非法")
	default:
		return errors.New("服务内部错误：未知的脚本返回码")
	}
}

// WarmUp 在应用启动时预热缓存
func (c *PartnerAccountCache) WarmUp(ctx context.Context, db *gorm.DB) error {
	c.logger.Info("开始预热接入商账户缓存...")

	var accounts []*entity.PartnerAccount
	// 1. 从数据库读取所有账户
	if err := db.Model(&entity.PartnerAccount{}).Select("partner_id", "balance", "frozen").Find(&accounts).Error; err != nil {
		c.logger.Error("预热缓存失败：无法从数据库读取账户", zap.Error(err))
		return err
	}

	if len(accounts) == 0 {
		c.logger.Info("没有接入商账户需要预热")
		return nil
	}

	// 2. 使用 Redis Pipeline 批量写入
	pipe := c.client.Pipeline()
	count := 0

	for _, acc := range accounts {
		key := c.generateCacheKey(acc.PartnerID)
		args := []interface{}{
			acc.Balance.String(),
			acc.Frozen.String(),
		}

		pipe.Eval(ctx, scriptSetCacheText, []string{key}, args...)
		pipe.Expire(ctx, key, c.cacheTTL) // 为每个键设置过期时间
		count++
	}

	// 3. 执行 Pipeline
	if _, err := pipe.Exec(ctx); err != nil {
		c.logger.Error("预热缓存失败：执行 Redis Pipeline 失败", zap.Error(err))
		return err
	}

	c.logger.Info("接入商账户缓存预热成功", zap.Int("totalAccounts", count))
	return nil
}
