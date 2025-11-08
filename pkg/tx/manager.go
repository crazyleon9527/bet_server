package tx

import (
	"context"
	"fmt"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

// txCallbackKey 是一个私有键，用于在 GORM 的 tx 会话中存储回调列表
const txCallbackKey = "tx_post_commit_callbacks"

// PostCommitCallback 定义了回调函数的类型
type PostCommitCallback func()

// RegisterPostCommitCallback 允许任何服务向当前事务注册一个“提交后”回调
// tx *gorm.DB 必须是一个事务对象
func RegisterPostCommitCallback(tx *gorm.DB, callback PostCommitCallback) {
	// 1. 从 GORM 事务会话中获取已存在的回调列表
	callbacks := []PostCommitCallback{}
	if val, ok := tx.Get(txCallbackKey); ok {
		if cbs, ok := val.([]PostCommitCallback); ok {
			callbacks = cbs
		}
	}

	// 2. 添加新的回调
	callbacks = append(callbacks, callback)

	// 3. 将更新后的列表存回 GORM 事务会话
	tx.Set(txCallbackKey, callbacks)
}

// Manager 负责管理 GORM 事务的生命周期和“提交后”回调
type Manager struct {
	db     *gorm.DB
	logger *zap.Logger
}

func NewManager(db *gorm.DB, logger *zap.Logger) *Manager {
	return &Manager{db: db, logger: logger}
}

// Execute 运行一个包含业务逻辑的函数 fn。
// 它会自动处理事务的开始、提交、回滚，以及在提交成功后触发回调。
func (m *Manager) Execute(ctx context.Context, fn func(tx *gorm.DB) error) error {
	// 1. 开启事务
	tx := m.db.WithContext(ctx).Begin()
	if tx.Error != nil {
		return fmt.Errorf("failed to begin transaction: %w", tx.Error)
	}

	// 2. 保证在 panic 或 fn 错误时回滚
	defer func() {
		if r := recover(); r != nil {
			tx.Rollback()
			panic(r) // 保持 panic 链
		}
	}()

	// 3. 执行核心业务逻辑
	if err := fn(tx); err != nil {
		// 业务逻辑出错，回滚
		if rbErr := tx.Rollback().Error; rbErr != nil {
			m.logger.Error("Transaction rollback failed", zap.Error(rbErr), zap.NamedError("original_error", err))
			return fmt.Errorf("rollback error: %v (original error: %v)", rbErr, err)
		}
		return err
	}

	// 4. 业务逻辑成功，提交事务
	if cErr := tx.Commit().Error; cErr != nil {
		m.logger.Error("Transaction commit failed", zap.Error(cErr))
		return cErr
	}

	// 5. ***** 提交成功，执行所有已注册的回调 *****
	if val, ok := tx.Get(txCallbackKey); ok {
		if callbacks, ok := val.([]PostCommitCallback); ok {

			// 在后台 goroutine 中执行回调，避免阻塞主流程
			// 并使用一个新的 context，因为它已经脱离了原始请求的生命周期
			go func() {
				m.logger.Debug("Executing post-commit callbacks", zap.Int("count", len(callbacks)))
				for _, callback := range callbacks {
					callback()
				}
			}()
		}
	}

	return nil
}
