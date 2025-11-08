package entities

import (
	"database/sql/driver"
	"encoding/json"
	"runtime"
	"time"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

// BaseModel  自定义的基础模型
type BaseModel struct {
	ID        uint64 `gorm:"primarykey" redis:"id"  json:"id"`
	CreatedAt uint64 `json:"-"`
	UpdatedAt uint64 `json:"-"`
	// DeletedAt gorm.DeletedAt `gorm:"index;" json:"-"`
}

// BeforeCreate GORM钩子，在创建记录之前调用
func (base *BaseModel) BeforeCreate(tx *gorm.DB) (err error) {
	// 在创建之前生成UUID作为主键
	now := time.Now().Unix()
	base.CreatedAt = uint64(now)
	base.UpdatedAt = uint64(now)
	return nil
}

// BeforeUpdate GORM钩子，在更新记录之前调用
func (base *BaseModel) BeforeUpdate(tx *gorm.DB) (err error) {
	// 更新UpdatedAt字段为当前时间
	base.UpdatedAt = uint64(time.Now().Unix())
	return nil
}

func (base *BaseModel) BeforeDelete(tx *gorm.DB) (err error) {
	// 设置DeletedAt字段为当前时间，以标记为“已删除”
	// now := time.Now()
	// base.DeletedAt = gorm.DeletedAt{Time: now, Valid: true}
	return nil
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
			// logger.Error("AddPrecise less than zero", zap.String("call", f.Name()), zap.Float64("base", base), zap.Float64("val", val))
		}
	}

	// if result <= 0 {
	// 	result = 0.0000001 // Set to a minimum non-zero value to ensure DB update
	// }
	return result
}
