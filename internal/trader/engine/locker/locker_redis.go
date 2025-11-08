package locker

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

// redisLocker 是 Locker 接口基于 Redis 的实现
type redisLocker struct {
	client redis.Cmdable
}

// NewRedisLocker 是 redisLocker 的构造函数
func NewRedisLocker(client redis.Cmdable) Locker {
	return &redisLocker{client: client}
}

// Lock 使用 "SET key value NX PX milliseconds" 命令来原子性地获取锁
func (r *redisLocker) Lock(ctx context.Context, key string, ttl time.Duration) (string, error) {
	// 生成一个唯一的 token 作为锁的值，确保只有锁的持有者才能解锁
	token := uuid.New().String()

	// SetNX 会在 key 不存在时设置 key，并返回 true；如果 key 已存在，则什么都不做并返回 false
	ok, err := r.client.SetNX(ctx, key, token, ttl).Result()
	if err != nil {
		// Redis 命令执行出错
		return "", err
	}
	if !ok {
		// 锁已被其他进程持有
		return "", errors.New("获取锁失败，资源已被锁定")
	}

	return token, nil
}

// Unlock 使用 Lua 脚本来保证操作的原子性
func (r *redisLocker) Unlock(ctx context.Context, key string, value string) error {
	// 这个 Lua 脚本确保了“检查锁的值”和“删除锁”这两个操作是原子性的。
	// 它防止了以下情况：一个客户端的锁过期后，另一个客户端获取了锁，
	// 而第一个客户端此时却错误地释放了新客户端的锁。
	script := `
	if redis.call("get", KEYS[1]) == ARGV[1] then
		return redis.call("del", KEYS[1])
	else
		return 0
	end
	`
	_, err := r.client.Eval(ctx, script, []string{key}, value).Result()
	return err
}
