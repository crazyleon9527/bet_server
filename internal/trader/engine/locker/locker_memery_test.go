package locker

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// TestMemeryLocker_Lock_Success 测试成功获取锁的场景
func TestMemeryLocker_Lock_Success(t *testing.T) {
	locker := NewMemeryLocker()
	ctx := context.Background()
	key := "test-key"
	ttl := 5 * time.Second

	// 获取锁
	token, err := locker.Lock(ctx, key, ttl)
	require.NoError(t, err, "获取锁时不应出错")
	require.NotEmpty(t, token, "token 不应为空")
}

// TestMemeryLocker_Lock_Duplicate 测试尝试获取已存在锁的场景
func TestMemeryLocker_Lock_Duplicate(t *testing.T) {
	locker := NewMemeryLocker()
	ctx := context.Background()
	key := "test-key"
	ttl := 5 * time.Second

	// 第一次获取锁
	token1, err := locker.Lock(ctx, key, ttl)
	require.NoError(t, err, "第一次获取锁时不应出错")

	// 尝试再次获取同一个锁（应该失败）
	token2, err := locker.Lock(ctx, key, ttl)
	require.Error(t, err, "尝试获取已存在的锁时应返回错误")
	require.Empty(t, token2, "获取失败时不应返回 token")
	require.Contains(t, err.Error(), "资源已被锁定", "错误信息应包含提示")

	// 释放第一个锁
	err = locker.Unlock(ctx, key, token1)
	require.NoError(t, err, "释放锁时不应出错")

	// 现在应该可以获取锁了
	token3, err := locker.Lock(ctx, key, ttl)
	require.NoError(t, err, "锁释放后应能再次获取")
	require.NotEmpty(t, token3, "新的 token 不应为空")
	require.NotEqual(t, token1, token3, "新 token 应与旧 token 不同")
}

// TestMemeryLocker_Unlock_Success 测试成功释放锁的场景
func TestMemeryLocker_Unlock_Success(t *testing.T) {
	locker := NewMemeryLocker()
	ctx := context.Background()
	key := "test-key"
	ttl := 5 * time.Second

	// 获取锁
	token, err := locker.Lock(ctx, key, ttl)
	require.NoError(t, err)

	// 释放锁
	err = locker.Unlock(ctx, key, token)
	require.NoError(t, err, "使用正确的 token 释放锁时不应出错")

	// 再次释放应该失败（锁已不存在）
	err = locker.Unlock(ctx, key, token)
	require.Error(t, err, "释放已不存在的锁时应返回错误")
	require.Contains(t, err.Error(), "锁不存在", "错误信息应包含提示")
}

// TestMemeryLocker_Unlock_InvalidToken 测试使用错误 token 释放锁的场景
func TestMemeryLocker_Unlock_InvalidToken(t *testing.T) {
	locker := NewMemeryLocker()
	ctx := context.Background()
	key := "test-key"
	ttl := 5 * time.Second

	// 获取锁
	token, err := locker.Lock(ctx, key, ttl)
	require.NoError(t, err)

	// 使用错误的 token 尝试释放锁
	wrongToken := "wrong-token"
	err = locker.Unlock(ctx, key, wrongToken)
	require.Error(t, err, "使用错误的 token 释放锁时应返回错误")
	require.Contains(t, err.Error(), "token 不匹配", "错误信息应包含提示")

	// 使用正确的 token 应该能成功释放
	err = locker.Unlock(ctx, key, token)
	require.NoError(t, err, "使用正确的 token 释放锁时应成功")
}

// TestMemeryLocker_Unlock_NonExistent 测试释放不存在锁的场景
func TestMemeryLocker_Unlock_NonExistent(t *testing.T) {
	locker := NewMemeryLocker()
	ctx := context.Background()
	key := "non-existent-key"
	token := "some-token"

	// 尝试释放不存在的锁
	err := locker.Unlock(ctx, key, token)
	require.Error(t, err, "释放不存在的锁时应返回错误")
	require.Contains(t, err.Error(), "锁不存在", "错误信息应包含提示")
}

// TestMemeryLocker_Lock_Expired 测试锁过期后可以重新获取的场景
func TestMemeryLocker_Lock_Expired(t *testing.T) {
	locker := NewMemeryLocker()
	ctx := context.Background()
	key := "test-key"
	shortTTL := 100 * time.Millisecond // 很短的过期时间

	// 获取锁
	token1, err := locker.Lock(ctx, key, shortTTL)
	require.NoError(t, err)

	// 等待锁过期
	time.Sleep(150 * time.Millisecond)

	// 现在应该可以重新获取锁了（因为已过期）
	token2, err := locker.Lock(ctx, key, 5*time.Second)
	require.NoError(t, err, "锁过期后应能重新获取")
	require.NotEqual(t, token1, token2, "新的 token 应与旧 token 不同")

	// 释放新锁
	err = locker.Unlock(ctx, key, token2)
	require.NoError(t, err)
}

// TestMemeryLocker_Concurrent 测试并发场景下的锁行为
func TestMemeryLocker_Concurrent(t *testing.T) {
	locker := NewMemeryLocker()
	ctx := context.Background()
	key := "concurrent-key"
	ttl := 5 * time.Second
	numGoroutines := 100

	var wg sync.WaitGroup
	var startWg sync.WaitGroup
	var successCount int64
	var failureCount int64
	var mu sync.Mutex
	var tokens []string // 存储成功获取的 token

	// 让所有 goroutine 同时开始
	startWg.Add(1)

	// 启动多个 goroutine 同时尝试获取锁
	wg.Add(numGoroutines)
	for i := 0; i < numGoroutines; i++ {
		go func() {
			defer wg.Done()
			// 等待所有 goroutine 准备就绪
			startWg.Wait()

			token, err := locker.Lock(ctx, key, ttl)
			mu.Lock()
			if err == nil {
				successCount++
				tokens = append(tokens, token)
			} else {
				failureCount++
			}
			mu.Unlock()
		}()
	}

	// 所有 goroutine 同时开始竞争锁
	startWg.Done()
	wg.Wait()

	// 应该只有一个 goroutine 成功获取锁
	require.Equal(t, int64(1), successCount, "并发场景下应该只有一个 goroutine 能获取锁")
	require.Equal(t, int64(numGoroutines-1), failureCount, "其他 goroutine 应该获取失败")
	require.Len(t, tokens, 1, "应该只有一个 token")

	// 清理：释放获取到的锁
	if len(tokens) > 0 {
		err := locker.Unlock(ctx, key, tokens[0])
		require.NoError(t, err, "释放锁时不应出错")
	}
}

// TestMemeryLocker_MultipleKeys 测试不同 key 的锁互不影响的场景
func TestMemeryLocker_MultipleKeys(t *testing.T) {
	locker := NewMemeryLocker()
	ctx := context.Background()
	ttl := 5 * time.Second

	// 获取不同 key 的锁
	token1, err := locker.Lock(ctx, "key1", ttl)
	require.NoError(t, err)

	token2, err := locker.Lock(ctx, "key2", ttl)
	require.NoError(t, err)

	token3, err := locker.Lock(ctx, "key3", ttl)
	require.NoError(t, err)

	// 验证所有 token 都不相同
	require.NotEqual(t, token1, token2)
	require.NotEqual(t, token2, token3)
	require.NotEqual(t, token1, token3)

	// 释放所有锁
	err = locker.Unlock(ctx, "key1", token1)
	require.NoError(t, err)

	err = locker.Unlock(ctx, "key2", token2)
	require.NoError(t, err)

	err = locker.Unlock(ctx, "key3", token3)
	require.NoError(t, err)

	// 验证锁释放后可以重新获取
	token1New, err := locker.Lock(ctx, "key1", ttl)
	require.NoError(t, err)
	require.NotEqual(t, token1, token1New, "新 token 应与旧 token 不同")
}

// TestMemeryLocker_TokenUniqueness 测试每次获取锁时 token 的唯一性
func TestMemeryLocker_TokenUniqueness(t *testing.T) {
	locker := NewMemeryLocker()
	ctx := context.Background()
	key := "uniqueness-key"
	ttl := 5 * time.Second
	numLocks := 50

	tokens := make(map[string]bool)

	// 多次获取和释放锁，收集所有 token
	for i := 0; i < numLocks; i++ {
		token, err := locker.Lock(ctx, key, ttl)
		require.NoError(t, err)

		// 验证 token 是唯一的
		require.False(t, tokens[token], "每个 token 应该是唯一的")
		tokens[token] = true

		// 立即释放锁
		err = locker.Unlock(ctx, key, token)
		require.NoError(t, err)
	}

	// 验证收集到的 token 数量正确
	require.Len(t, tokens, numLocks, "应该收集到所有唯一的 token")
}

// TestMemeryLocker_ContextCancellation 测试 context 取消的情况（虽然当前实现不使用 context，但确保不会出错）
func TestMemeryLocker_ContextCancellation(t *testing.T) {
	locker := NewMemeryLocker()
	key := "context-key"
	ttl := 5 * time.Second

	// 使用已取消的 context
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	// 即使 context 已取消，也应该能正常工作（因为当前实现不使用 context）
	token, err := locker.Lock(ctx, key, ttl)
	require.NoError(t, err, "即使 context 已取消也不应影响锁的获取")

	err = locker.Unlock(ctx, key, token)
	require.NoError(t, err, "即使 context 已取消也不应影响锁的释放")
}
