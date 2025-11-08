package cache

import (
	"context"
	"errors"
	"github.com/DATA-DOG/go-sqlmock"
	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap/zaptest"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"regexp"
	"testing"
	"time"
)

// setupTest 辅助函数，初始化所有测试依赖
func setupTest(t *testing.T) (
	*PartnerAccountCache, // 被测试的对象
	*miniredis.Miniredis, // 内存 Redis
	*gorm.DB, // GORM 实例
	sqlmock.Sqlmock, // Mock SQL
	func(), // 清理函数
) {
	// 1. 设置 miniredis
	mr, err := miniredis.Run()
	require.NoError(t, err)

	client := redis.NewClient(&redis.Options{
		Addr: mr.Addr(), // 连接到内存 Redis
	})

	// 2. 设置 Logger
	logger := zaptest.NewLogger(t)

	// 3. 设置 Mock GORM DB
	db, mock, err := sqlmock.New()
	require.NoError(t, err)

	// 4. (*** 关键修复 ***) 模拟 GORM V2 的握手查询
	// GORM 会在 Open 时调用 `SELECT VERSION()`
	mock.ExpectQuery("SELECT VERSION()").WillReturnRows(sqlmock.NewRows([]string{"VERSION()"}).AddRow("8.0.0"))

	gormDB, err := gorm.Open(mysql.New(mysql.Config{
		Conn:                      db,
		SkipInitializeWithVersion: true, // 保持
	}), &gorm.Config{
		Logger: nil, // 测试时保持安静
	})
	require.NoError(t, err)

	// 5. 创建被测试的实例
	cache := NewPartnerAccountCache(client, logger)

	// 6. 定义清理函数
	cleanup := func() {
		client.Close()
		mr.Close()
		sqlDB, _ := gormDB.DB()
		sqlDB.Close()
	}

	return cache, mr, gormDB, mock, cleanup
}

// TestPartnerAccountCache 包含了所有测试用例的套件
func TestPartnerAccountCache(t *testing.T) {
	cache, mr, gormDB, mock, cleanup := setupTest(t)
	defer cleanup()

	ctx := context.Background()
	partnerID_1 := uint64(1)
	partnerID_2 := uint64(2)

	// --- 预定义 Decimal 常量 ---
	d_1000 := decimal.NewFromInt(1000)
	d_100 := decimal.NewFromInt(100)
	d_50 := decimal.NewFromInt(50)
	d_150 := decimal.NewFromInt(150)
	d_850 := decimal.NewFromInt(850)
	d_101 := decimal.NewFromInt(101)
	d_0 := decimal.Zero

	// (*** 关键修复 ***)
	// 封装一个断言助手，使用 cache.GetAccount 来验证状态
	assertCacheState := func(t *testing.T, id uint64, expectedBalance, expectedFrozen decimal.Decimal) {
		balance, frozen, err := cache.GetAccount(ctx, id)
		require.NoError(t, err, "GetAccount 应该成功")
		assert.Truef(t, expectedBalance.Equal(balance), "Balance 不匹配. 期望: %s, 得到: %s", expectedBalance, balance)
		assert.Truef(t, expectedFrozen.Equal(frozen), "Frozen 不匹配. 期望: %s, 得到: %s", expectedFrozen, frozen)
	}

	// 在每个子测试后清理 Redis，确保隔离性
	t.Cleanup(func() {
		mr.FlushAll()
	})

	t.Run("1. SetBalanceAndFrozen 和 GetAccount", func(t *testing.T) {
		err := cache.SetBalanceAndFrozen(ctx, partnerID_1, d_1000, d_100)
		require.NoError(t, err)

		// 使用我们的可靠助手进行验证
		assertCacheState(t, partnerID_1, d_1000, d_100)

		// 检查 TTL
		key := cache.generateCacheKey(partnerID_1)
		ttl := mr.TTL(key)
		require.NoError(t, err)
		assert.Greater(t, ttl, (9 * time.Minute)) // 10分钟TTL
	})

	t.Run("2. GetAccount - 不存在或部分存在", func(t *testing.T) {
		// 2a. 完全不存在
		_, _, err := cache.GetAccount(ctx, 999)
		require.Error(t, err, "获取不存在的 key 应该返回错误 (cache miss)")

		// 2b. 字段不完整 (例如只有 balance)
		key := cache.generateCacheKey(partnerID_2)
		mr.HSet(key, "balance", "500") // 手动设置一个损坏的 HASH

		// GetAccount 应该能优雅地处理
		balance, frozen, err := cache.GetAccount(ctx, partnerID_2)
		require.NoError(t, err)
		assert.True(t, decimal.NewFromInt(500).Equal(balance))
		assert.True(t, d_0.Equal(frozen), "不完整的字段 'frozen' 应该默认为 0")
	})

	t.Run("3. Delete 缓存", func(t *testing.T) {
		// 先设置
		err := cache.SetBalanceAndFrozen(ctx, partnerID_1, d_1000, d_100)
		require.NoError(t, err)
		key := cache.generateCacheKey(partnerID_1)
		require.True(t, mr.Exists(key))

		// 再删除
		err = cache.Delete(ctx, partnerID_1)
		require.NoError(t, err)
		require.False(t, mr.Exists(key), "删除后 key 仍存在")
	})

	t.Run("4. Freeze - 核心冻结逻辑 (Lua)", func(t *testing.T) {
		// 准备数据：Balance=1000, Frozen=100 (Available=900)
		err := cache.SetBalanceAndFrozen(ctx, partnerID_1, d_1000, d_100)
		require.NoError(t, err)

		// 4a. 正常冻结
		err = cache.Freeze(ctx, partnerID_1, d_50) // 冻结 50
		require.NoError(t, err)
		assertCacheState(t, partnerID_1, d_1000, d_150) // Frozen 变为 150

		// 4b. 冻结可用余额的全部
		err = cache.Freeze(ctx, partnerID_1, d_850) // 冻结 850
		require.NoError(t, err)
		assertCacheState(t, partnerID_1, d_1000, d_1000) // Frozen 变为 1000

		// 4c. 余额不足
		err = cache.Freeze(ctx, partnerID_1, decimal.NewFromInt(1)) // 可用为0，冻结 1
		require.Error(t, err)
		assert.Equal(t, "接入商可用余额不足", err.Error())
		assertCacheState(t, partnerID_1, d_1000, d_1000) // Frozen 不变
	})

	t.Run("5. Freeze - 边缘情况", func(t *testing.T) {
		// 5a. 冻结 0
		err := cache.Freeze(ctx, partnerID_1, d_0)
		require.Error(t, err)
		assert.Equal(t, "冻结金额非法", err.Error())

		// 5b. 冻结负数
		err = cache.Freeze(ctx, partnerID_1, decimal.NewFromInt(-10))
		require.Error(t, err)
		assert.Equal(t, "冻结金额非法", err.Error())

		// 5c. 从空缓存冻结 (Balance=0, Frozen=0)
		err = cache.Freeze(ctx, 999, d_50)
		require.Error(t, err)
		assert.Equal(t, "接入商可用余额不足", err.Error(), "从空缓存冻结应该失败")
	})

	t.Run("6. Unfreeze - 核心解冻逻辑 (Lua)", func(t *testing.T) {
		// 准备数据：Balance=1000, Frozen=100
		err := cache.SetBalanceAndFrozen(ctx, partnerID_1, d_1000, d_100)
		require.NoError(t, err)

		// 6a. 正常解冻
		err = cache.Unfreeze(ctx, partnerID_1, d_50) // 解冻 50
		require.NoError(t, err)
		assertCacheState(t, partnerID_1, d_1000, d_50) // Frozen 变为 50

		// 6b. 全部解冻
		err = cache.Unfreeze(ctx, partnerID_1, d_50) // 解冻 50
		require.NoError(t, err)
		assertCacheState(t, partnerID_1, d_1000, d_0) // Frozen 变为 0
	})

	t.Run("7. Unfreeze - 边缘情况 (过度解冻)", func(t *testing.T) {
		// 准备数据：Balance=1000, Frozen=100
		err := cache.SetBalanceAndFrozen(ctx, partnerID_1, d_1000, d_100)
		require.NoError(t, err)

		// 7a. 过度解冻 (解冻 101)
		// Go 代码会捕获 -1，打印 Warn 日志，并返回 nil
		err = cache.Unfreeze(ctx, partnerID_1, d_101)
		require.NoError(t, err, "过度解冻应该被优雅处理，返回 nil")
		assertCacheState(t, partnerID_1, d_1000, d_0) // Frozen 应该被修正为 0

		// 7b. 解冻 0
		err = cache.Unfreeze(ctx, partnerID_1, d_0)
		require.Error(t, err)
		assert.Equal(t, "解冻金额非法", err.Error())
	})

	t.Run("8. WarmUp - 数据库到缓存", func(t *testing.T) {
		// 准备 Mock 数据库返回
		rows := sqlmock.NewRows([]string{"partner_id", "balance", "frozen"}).
			AddRow(partnerID_1, "1000.50", "100.25").
			AddRow(partnerID_2, "500.00", "0.00")

		// (*** 关键修复 ***)
		// 我们预期 GORM 会发送一个被我们 .Select() 修改过的查询
		expectedSQL := "SELECT `partner_id`,`balance`,`frozen` FROM `partner_accounts`"
		mock.ExpectQuery(regexp.QuoteMeta(expectedSQL)).
			WillReturnRows(rows)

		// 执行 WarmUp
		err := cache.WarmUp(ctx, gormDB)
		require.NoError(t, err)

		// 验证数据是否已写入 Redis
		assertCacheState(t, partnerID_1, decimal.NewFromFloat(1000.50), decimal.NewFromFloat(100.25))
		assertCacheState(t, partnerID_2, decimal.NewFromInt(500), d_0)

		// 验证 TTL 是否设置
		ttl := mr.TTL(cache.generateCacheKey(1))
		require.NoError(t, err)
		assert.Greater(t, ttl, (9 * time.Minute)) // 应该接近10分钟

		// 确保 mock DB 的所有预期都已满足
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("9. WarmUp - 数据库为空", func(t *testing.T) {
		rows := sqlmock.NewRows([]string{"partner_id", "balance", "frozen"})

		expectedSQL := "SELECT `partner_id`,`balance`,`frozen` FROM `partner_accounts`"
		mock.ExpectQuery(regexp.QuoteMeta(expectedSQL)).
			WillReturnRows(rows)

		err := cache.WarmUp(ctx, gormDB)
		require.NoError(t, err)
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("10. WarmUp - 数据库出错", func(t *testing.T) {
		expectedSQL := "SELECT `partner_id`,`balance`,`frozen` FROM `partner_accounts`"
		mock.ExpectQuery(regexp.QuoteMeta(expectedSQL)).
			WillReturnError(errors.New("DB connection lost"))

		err := cache.WarmUp(ctx, gormDB)
		require.Error(t, err)
		assert.Equal(t, "DB connection lost", err.Error())
		require.NoError(t, mock.ExpectationsWereMet())
	})
}
