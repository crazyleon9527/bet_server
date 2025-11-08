package dao

import (
	"context"
	"gorm.io/gorm"
)

// IBaseRepository 定义了所有模型通用的基础数据库操作接口
// [T any] 表示这是一个泛型接口，T 代表任何模型结构体（例如 entity.User）
type IBaseRepository[T any] interface {

	// Create 创建一条记录 (非事务)
	Create(ctx context.Context, m *T) (*T, error)
	// CreateInTransaction 在指定事务中创建一条记录
	CreateInTransaction(ctx context.Context, tx *gorm.DB, m *T) (*T, error)

	// FindByID 根据主键ID查找记录
	FindByID(ctx context.Context, id uint64) (*T, error)
	// FindOneBy 根据单个条件查找第一条记录
	FindOneBy(ctx context.Context, column string, value interface{}) (*T, error)
	// FindInBatch 根据ids返回记录列表
	FindInBatch(ctx context.Context, ids []uint64) ([]*T, error)
	// FindByIDInTx 事务内查找指定ID返回记录
	FindByIDInTx(ctx context.Context, tx *gorm.DB, id uint64) (*T, error)

	Update(ctx context.Context, m *T) error
	// UpdateInTransaction 在指定事务中更新一条记录的所有字段。
	// 同样，此方法会更新所有字段，包括零值。
	UpdateInTransaction(ctx context.Context, tx *gorm.DB, m *T) error
	// UpdateColumnsInTransaction 在指定事务中更新指定字段，效率更高。
	UpdateColumnsInTransaction(ctx context.Context, tx *gorm.DB, id uint64, values map[string]interface{}) error

	// DeleteByID 根据主键ID删除记录
	DeleteByID(ctx context.Context, id uint64) error
	// DeleteByIDInTransaction 在指定事务中根据主键ID删除记录
	DeleteByIDInTransaction(ctx context.Context, tx *gorm.DB, id uint64) error

	// FindAll 用于简单的列表查询
	FindAll(ctx context.Context, page, pageSize, categoryID, pid uint64, sortBy string) ([]*T, int64, error)
}

// baseRepository 是 IBaseRepository 的泛型实现
type baseRepository[T any] struct {
	db *gorm.DB
}

// NewBaseRepository 是 baseRepository 的构造函数
func NewBaseRepository[T any](db *gorm.DB) IBaseRepository[T] {
	return &baseRepository[T]{db: db}
}

// Create 实现创建方法
func (r *baseRepository[T]) Create(ctx context.Context, m *T) (*T, error) {
	err := r.db.WithContext(ctx).Create(m).Error
	return m, err
}

// CreateInTransaction 实现事务创建方法
func (r *baseRepository[T]) CreateInTransaction(ctx context.Context, tx *gorm.DB, m *T) (*T, error) {
	err := tx.WithContext(ctx).Create(m).Error
	return m, err
}

// FindByID 实现根据ID查找方法
func (r *baseRepository[T]) FindByID(ctx context.Context, id uint64) (*T, error) {
	var m T
	err := r.db.WithContext(ctx).First(&m, id).Error
	if err != nil {
		return nil, err
	}
	return &m, nil
}

// FindOneBy 实现通用单条件查询
func (r *baseRepository[T]) FindOneBy(ctx context.Context, column string, value interface{}) (*T, error) {
	var m T
	// GORM会正确地转义column名，防止SQL注入
	err := r.db.WithContext(ctx).Where(column+" = ?", value).First(&m).Error
	if err != nil {
		return nil, err
	}
	return &m, nil
}

// Update 实现了非事务的、全字段更新的方法
func (r *baseRepository[T]) Update(ctx context.Context, m *T) error {
	// .Model(m) 会根据 m 的主键来定位需要更新的记录
	// .Select("*") 确保所有字段都被纳入更新范围
	// .Omit(...) 防止 id 和 created_at 这种不应被修改的字段被更新
	return r.db.WithContext(ctx).Model(m).Select("*").Omit("id", "created_at").Updates(m).Error
}

// UpdateInTransaction 实现了在事务中、全字段更新的方法
func (r *baseRepository[T]) UpdateInTransaction(ctx context.Context, tx *gorm.DB, m *T) error {
	// 逻辑与非事务版本相同，但使用的是传入的 tx 对象
	return tx.WithContext(ctx).Model(m).Select("*").Omit("id", "created_at").Updates(m).Error
}

// UpdateColumnsInTransaction 实现了在事务中更新指定列的功能，效率更高
func (r *baseRepository[T]) UpdateColumnsInTransaction(ctx context.Context, tx *gorm.DB, id uint64, values map[string]interface{}) error {
	// 使用一个零值实例来指定表名
	var m T
	return tx.WithContext(ctx).Model(&m).Where("id = ?", id).Updates(values).Error
}

// DeleteByID 实现非事务的删除方法
func (r *baseRepository[T]) DeleteByID(ctx context.Context, id uint64) error {
	var m T
	return r.db.WithContext(ctx).Delete(&m, id).Error
}

// DeleteByIDInTransaction 实现了在事务中根据ID删除记录的方法
func (r *baseRepository[T]) DeleteByIDInTransaction(ctx context.Context, tx *gorm.DB, id uint64) error {
	var m T
	// 邏輯與非事務版本相同，但使用的是傳入的 tx 物件
	return tx.WithContext(ctx).Delete(&m, id).Error
}

// FindAll 实现查找所有记录（带分页）
func (r *baseRepository[T]) FindAll(ctx context.Context, page, pageSize, categoryID, pid uint64, sortBy string) ([]*T, int64, error) {
	var models []*T
	var total int64

	// 创建一个 T 类型的实例来获取表名等信息
	var m T

	model := r.db.WithContext(ctx).Model(&m)
	if categoryID > 0 {
		model.Where("category_id = ?", categoryID)
	}

	if pid > 0 {
		model.Where("pid = ?", pid)
	}

	if len(sortBy) > 0 {
		model.Order(sortBy)
	}

	// 先计算总数（不带分页）
	err := model.Count(&total).Error
	if err != nil {
		return nil, 0, err
	}

	// 再执行分页查询
	err = model.Scopes(Paginate(page, pageSize)).Find(&models).Error
	if err != nil {
		return nil, 0, err
	}

	return models, total, nil
}

// FindInBatch 实现查找根据ids查找所有记录
func (r *baseRepository[T]) FindInBatch(ctx context.Context, ids []uint64) ([]*T, error) {
	var models []*T
	var m T

	model := r.db.WithContext(ctx).Model(&m)
	if len(ids) > 0 {
		model.Where("id in ?", ids)
	}

	err := model.Find(&models).Error
	if err != nil {
		return nil, err
	}

	return models, nil
}

// FindByIDInTx 根据主键ID查找持仓记录
func (r *baseRepository[T]) FindByIDInTx(ctx context.Context, tx *gorm.DB, id uint64) (*T, error) {
	var m T
	err := tx.WithContext(ctx).First(&m, id).Error
	if err != nil {
		return nil, err
	}
	return &m, nil
}

// Paginate 是一个 GORM Scope，用于实现分页（我们之前讨论过的辅助函数）
func Paginate(page uint64, pageSize uint64) func(db *gorm.DB) *gorm.DB {
	return func(db *gorm.DB) *gorm.DB {
		if page <= 0 {
			page = 1
		}
		if pageSize <= 0 {
			pageSize = 10
		}
		offset := (page - 1) * pageSize
		return db.Offset(int(offset)).Limit(int(pageSize))
	}
}
