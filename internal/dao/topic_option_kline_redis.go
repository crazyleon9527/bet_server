package dao

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

const (
	// klineCacheKeyPrefix 是 K线缓存在 Redis 中的 key 前缀
	klineCacheKeyPrefix = "kline"
	// klineCacheDuration 是 K线数据的缓存过期时间
	klineCacheDuration = 60 * time.Second
)

// TopicOptionKlineCacheRepository 定义了K线缓存仓库的接口
type TopicOptionKlineCacheRepository interface {
	// Get 从缓存中获取K线数据
	Get(ctx context.Context, key string) (map[uint64][][]interface{}, error)
	// Set 将K线数据存入缓存
	Set(ctx context.Context, key string, data map[uint64][][]interface{}) error
	// GenerateCacheKey 根据查询参数生成一个唯一的缓存键
	GenerateCacheKey(optionIDs []uint64, period string, limit int) string
}

// topicOptionKlineCacheRepository 是 TopicOptionKlineCacheRepository 的 Redis 实现
type topicOptionKlineCacheRepository struct {
	redis redis.Cmdable
}

// NewTopicOptionKlineCacheRepository 创建一个新的 TopicOptionKlineCacheRepository 实例
func NewTopicOptionKlineCacheRepository(redis redis.Cmdable) TopicOptionKlineCacheRepository {
	return &topicOptionKlineCacheRepository{redis: redis}
}

// Get 实现了从缓存中获取K线数据的功能
func (r *topicOptionKlineCacheRepository) Get(ctx context.Context, key string) (map[uint64][][]interface{}, error) {
	result, err := r.redis.Get(ctx, key).Bytes()
	if err != nil {
		if err == redis.Nil {
			return nil, nil
		}
		return nil, fmt.Errorf("从 Redis 获取 K线缓存失败: %w", err)
	}

	var data map[uint64][][]interface{}
	if err := json.Unmarshal(result, &data); err != nil {
		return nil, fmt.Errorf("反序列化 K线缓存数据失败: %w", err)
	}
	return data, nil
}

// Set 实现了将K线数据存入缓存的功能
func (r *topicOptionKlineCacheRepository) Set(ctx context.Context, key string, data map[uint64][][]interface{}) error {
	jsonData, err := json.Marshal(data)
	if err != nil {
		return fmt.Errorf("序列化 K线数据失败: %w", err)
	}

	return r.redis.Set(ctx, key, jsonData, klineCacheDuration).Err()
}

// GenerateCacheKey 根据查询参数生成一个唯一的、确定性的缓存键
func (r *topicOptionKlineCacheRepository) GenerateCacheKey(optionIDs []uint64, period string, limit int) string {
	var keyBuilder strings.Builder
	keyBuilder.WriteString(klineCacheKeyPrefix)
	sort.Slice(optionIDs, func(i, j int) bool {
		return optionIDs[i] < optionIDs[j]
	})
	keyBuilder.WriteString(":options:")
	for i, id := range optionIDs {
		if i > 0 {
			keyBuilder.WriteString(",")
		}
		keyBuilder.WriteString(strconv.FormatUint(id, 10))
	}

	keyBuilder.WriteString(fmt.Sprintf(":period:%s:limit:%d", period, limit))
	return keyBuilder.String()
}
