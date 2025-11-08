package locker

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/google/uuid"
)

// lockEntry 表示一个锁的条目
type lockEntry struct {
	mu        sync.Mutex // 保护该条目的互斥锁
	token     string     // 锁的唯一标识符
	expiresAt time.Time  // 锁的过期时间
}

// memeryLocker 是基于内存的 Locker 实现，使用 sync.RWMutex
type memeryLocker struct {
	mu    sync.RWMutex          // 保护 locks map 的读写锁
	locks map[string]*lockEntry // 存储所有锁的映射
}

// NewMemeryLocker 创建并返回一个新的内存 locker
func NewMemeryLocker() Locker {
	return &memeryLocker{
		locks: make(map[string]*lockEntry),
	}
}

// Lock 尝试获取一个锁
func (m *memeryLocker) Lock(ctx context.Context, key string, ttl time.Duration) (string, error) {
	// 生成唯一的 token
	token := uuid.New().String()
	expiresAt := time.Now().Add(ttl)

	// 获取写锁以修改 locks map
	m.mu.Lock()
	defer m.mu.Unlock()

	// 检查是否已存在锁
	entry, exists := m.locks[key]
	if exists {
		// 如果锁已存在，检查是否过期
		entry.mu.Lock()
		expired := time.Now().After(entry.expiresAt)
		entry.mu.Unlock()

		if !expired {
			// 锁未过期，无法获取
			return "", errors.New("获取锁失败，资源已被锁定")
		}
		// 锁已过期，可以覆盖，使用现有的 entry
	} else {
		// 创建新的锁条目
		entry = &lockEntry{}
		m.locks[key] = entry
	}

	// 更新条目的 token 和过期时间
	entry.mu.Lock()
	entry.token = token
	entry.expiresAt = expiresAt
	entry.mu.Unlock()

	return token, nil
}

// Unlock 尝试释放一个锁
func (m *memeryLocker) Unlock(ctx context.Context, key string, value string) error {
	// 获取读锁以访问 locks map
	m.mu.RLock()
	entry, exists := m.locks[key]
	m.mu.RUnlock()

	if !exists {
		return errors.New("锁不存在")
	}

	// 获取条目的互斥锁
	entry.mu.Lock()
	tokenMatch := entry.token == value
	entry.mu.Unlock()

	// 检查 token 是否匹配
	if !tokenMatch {
		return errors.New("锁的 token 不匹配，无法释放")
	}

	// token 匹配，从 map 中删除锁
	m.mu.Lock()
	// 再次检查确保 entry 没有被其他地方修改
	if entryInMap, stillExists := m.locks[key]; stillExists && entryInMap == entry {
		delete(m.locks, key)
	}
	m.mu.Unlock()

	return nil
}
