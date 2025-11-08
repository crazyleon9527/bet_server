package entity

import (
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"github.com/go-playground/validator/v10"
	"github.com/hashrace/bet-server/pkg/common"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	"reflect"
	"runtime"
	"strings"
)

// BaseModel  自定义的基础模型
type BaseModel struct {
	ID        uint64           `gorm:"primarykey" json:"id"`
	CreatedAt common.Timestamp `gorm:"column:created_at;autoCreateTime" json:"-"`
	UpdatedAt common.Timestamp `gorm:"column:updated_at;autoUpdateTime" json:"-"`
	//DeletedAt gorm.DeletedAt `gorm:"index" json:"-"`
}

func (base *BaseModel) BeforeDelete(tx *gorm.DB) (err error) {
	// 设置DeletedAt字段为当前时间，以标记为“已删除”
	// now := time.Now()
	// base.DeletedAt = gorm.DeletedAt{Time: now, Valid: true}
	return nil
}

// CacheKey 生成一个唯一的缓存键，例如：cache:user:123
func (base *BaseModel) CacheKey() string {
	// 获取结构体的真实类型名称，并转为小写
	// 例如 *entity.User -> user
	modelName := reflect.TypeOf(base).Elem().Name()
	modelName = strings.ToLower(modelName)
	return fmt.Sprintf("cache:%s:%d", modelName, base.ID)
}

// ToMap 将结构体转换为 map[string]interface{}
// 只转换导出的字段
func (base *BaseModel) ToMap() map[string]interface{} {
	data := make(map[string]interface{})
	t := reflect.TypeOf(base).Elem()
	v := reflect.ValueOf(base).Elem()

	for i := 0; i < t.NumField(); i++ {
		field := t.Field(i)
		value := v.Field(i).Interface()

		// 只处理导出的字段
		if field.PkgPath == "" {
			data[field.Name] = value
		}
	}
	return data
}

var validate = validator.New()

// Validate 使用 validator 库来校验结构体
func (base *BaseModel) Validate() error {
	return validate.Struct(base)
}

// Save 检查模型是否有 ID，有则更新，无则创建
func (base *BaseModel) Save(db *gorm.DB) error {
	return db.Save(base).Error
}

// Delete 从数据库中删除记录（软删除或硬删除取决于您的 GORM 配置）
func (base *BaseModel) Delete(db *gorm.DB) error {
	return db.Delete(base).Error
}

// Paginate  分页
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

type KeyValues map[string]interface{}

func (p KeyValues) Value() (driver.Value, error) {
	// b, err := json.Marshal(p)
	return json.Marshal(p)
}

// Scan 实现方法
func (p *KeyValues) Scan(data interface{}) error {
	return json.Unmarshal(data.([]byte), &p)
}

func (p KeyValues) HasKey(key string) bool {
	_, ok := p[key]
	return ok
}

type IDReq struct {
	ID uint64 `json:"id"`
}

// ALTER TABLE your_table_name AUTO_INCREMENT = 80000; 这行命令将会把自增ID的起始值设置为80000，下一个插入的新记录的ID就会从80000开始。

func AddPrecise(base float64, val float64) float64 {
	decimalBase := decimal.NewFromFloat(base)
	decimalAdd := decimal.NewFromFloat(val)
	decimalResult := decimalBase.Add(decimalAdd).Round(3)
	result, _ := decimalResult.Float64() // Handle this error in production code

	if result < 0 {
		// Print the name of the function that called AddPrecise
		if pc, _, _, ok := runtime.Caller(1); ok {
			runtime.FuncForPC(pc)
			//logger.ZError("AddPrecise less than zero", zap.String("call", f.Name()), zap.Float64("base", base), zap.Float64("val", val))
		}
	}

	return result
}
