package redislock

import (
	"context"
	"errors"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"time"
)

type Locker interface {
	Lock(ctx context.Context, key string, ttl time.Duration) (string, error)
	Unlock(ctx context.Context, key string, value string) error
}

type redisLocker struct {
	client redis.Cmdable
}

func NewRedisLocker(client redis.Cmdable) Locker {
	return &redisLocker{client: client}
}

func (r *redisLocker) Lock(ctx context.Context, key string, ttl time.Duration) (string, error) {
	token := uuid.New().String()
	ok, err := r.client.SetNX(ctx, key, token, ttl).Result()
	if err != nil || !ok {
		return "", errors.New("failed to acquire lock")
	}
	return token, nil
}

func (r *redisLocker) Unlock(ctx context.Context, key string, value string) error {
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
