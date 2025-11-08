package entity

import (
	"time"

	"github.com/shopspring/decimal"
)

const TableNameTopicOptionKline = "topic_option_klines"

// TopicOptionKline 话题选项K线数据表
// @Description 存储每个话题选项在不同时间周期下的聚合K线数据 (OHLCV)
type TopicOptionKline struct {
	BaseModel
	// 所属话题ID (冗余字段)
	TopicID uint64 `gorm:"column:topic_id;not null;index;comment:所属话题ID (冗余字段，用于快速查询)" json:"topicId"`
	// 关联的话题选项ID
	TopicOptionID uint64 `gorm:"column:topic_option_id;not null;uniqueIndex:uk_option_period_time,priority:1;comment:关联的话题选项ID" json:"topicOptionId"`
	// K线周期 (1m, 5m, 1h, 1d)
	Period string `gorm:"column:period;type:varchar(10);not null;uniqueIndex:uk_option_period_time,priority:2;comment:K线周期" json:"period"`
	// 开盘价
	Open decimal.Decimal `gorm:"column:open;type:decimal(20,6);not null;comment:开盘价" json:"open"`
	// 最高价
	High decimal.Decimal `gorm:"column:high;type:decimal(20,6);not null;comment:最高价" json:"high"`
	// 最低价
	Low decimal.Decimal `gorm:"column:low;type:decimal(20,6);not null;comment:最低价" json:"low"`
	// 收盘价
	Close decimal.Decimal `gorm:"column:close;type:decimal(20,6);not null;comment:收盘价" json:"close"`
	// 成交量 (数量)
	Volume decimal.Decimal `gorm:"column:volume;type:decimal(20,6);not null;comment:成交量 (数量)" json:"volume"`
	// 成交额 (SUM(price * quantity))
	Turnover decimal.Decimal `gorm:"column:turnover;type:decimal(30,6);not null;default:0;comment:成交额" json:"turnover"`
	// 成交笔数
	TradeCount uint `gorm:"column:trade_count;not null;default:0;comment:成交笔数" json:"tradeCount"`
	// 成交量加权平均价 (Turnover / Volume)
	Vwap decimal.Decimal `gorm:"column:vwap;type:decimal(20,6);not null;default:0;comment:成交量加权平均价" json:"vwap"`
	// K线周期的开始时间 (UTC)
	StartTime time.Time `gorm:"column:start_time;not null;uniqueIndex:uk_option_period_time,priority:3;comment:K线周期的开始时间 (UTC)" json:"startTime"`
}

// TableName 指定 GORM 使用的表名
func (TopicOptionKline) TableName() string {
	return TableNameTopicOptionKline
}
