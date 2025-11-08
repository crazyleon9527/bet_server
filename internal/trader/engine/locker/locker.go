package locker

import (
	"context"
	"time"
)

// Locker 定义了engine锁的接口
type Locker interface {
	// Lock 尝试获取一个锁。
	// key 是锁的唯一标识，ttl 是锁的自动过期时间。
	// 成功时返回一个唯一的锁值 (token)，用于安全地释放锁。
	// 失败时返回错误。
	Lock(ctx context.Context, key string, ttl time.Duration) (string, error)

	// Unlock 尝试释放一个锁。
	// 必须传入由 Lock 方法返回的唯一的锁值，以防止错误地释放了不属于自己的锁。
	Unlock(ctx context.Context, key string, value string) error
}
