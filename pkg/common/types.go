package common

import (
	"database/sql/driver"
	"fmt"
	"strconv"
	"time"
)

// Timestamp 是一个自定义类型，用于将 time.Time 序列化为 Unix 时间戳
type Timestamp time.Time

// MarshalJSON 实现了 json.Marshaler 接口
// 当 gin.H 或者 c.JSON 对包含该类型的结构体进行序列化时，会自动调用此方法
func (t Timestamp) MarshalJSON() ([]byte, error) {
	// 转换为 time.Time 类型
	ts := time.Time(t)
	// 转换为 Unix 时间戳 (秒)
	unixTime := ts.Unix()

	// 如果时间是零值，则返回 JSON 的 null
	if unixTime < 0 {
		return []byte("null"), nil
	}

	return []byte(strconv.FormatInt(unixTime, 10)), nil
}

// UnmarshalJSON 实现了 json.Unmarshaler 接口
// 当从请求的 JSON body 中解析时间戳时，会自动调用此方法
func (t *Timestamp) UnmarshalJSON(data []byte) error {
	// 从 JSON 数字解析为 uint64
	unixTime, err := strconv.ParseInt(string(data), 10, 64)
	if err != nil {
		return err
	}

	// 将 uint64 转换为 time.Time，并赋值给自定义类型
	*t = Timestamp(time.Unix(unixTime, 0))
	return nil
}

// Value 实现了 driver.Valuer 接口
// GORM 在将数据写入数据库时，会调用此方法将我们的类型转换为数据库能识别的类型
func (t Timestamp) Value() (driver.Value, error) {
	return time.Time(t), nil // 直接存为数据库的 DATETIME/TIMESTAMP 类型
}

// Scan 实现了 sql.Scanner 接口
// GORM 在从数据库读取数据时，会调用此方法将数据库类型转换为我们的自定义类型
func (t *Timestamp) Scan(value interface{}) error {
	if value == nil {
		*t = Timestamp(time.Time{})
		return nil
	}
	if v, ok := value.(time.Time); ok {
		*t = Timestamp(v)
		return nil
	}
	return fmt.Errorf("can not convert %v to Timestamp", value)
}
