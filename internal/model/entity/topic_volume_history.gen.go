package entity

import (
	"github.com/shopspring/decimal"
	"time"
)

const TableNameTopicVolumeHistory = "topic_volume_history"

// TopicVolumeHistory 话题成交量历史聚合表
type TopicVolumeHistory struct {
	BaseModel
	TopicID  uint64          `gorm:"column:topic_id;not null;uniqueIndex:uk_topic_interval;comment:话题ID" json:"topicId" validate:"required,gt=0"`
	Start    time.Time       `gorm:"column:start;type:datetime;not null;uniqueIndex:uk_topic_interval;comment:统计区间的开始时间" json:"start" validate:"required"`
	End      time.Time       `gorm:"column:end;type:datetime;not null;uniqueIndex:uk_topic_interval;comment:统计区间的结束时间" json:"end" validate:"required"`
	Seconds  uint64          `gorm:"column:seconds;not null;comment:统计区间的时长（秒）" json:"seconds" validate:"required,gt=0"`
	Volume   uint64          `gorm:"column:volume;not null;comment:此区间内的总成交股数" json:"volume" validate:"gte=0"`
	Turnover decimal.Decimal `gorm:"column:turnover;type:decimal(20,6);not null;comment:此区间内的总成交额" json:"turnover" validate:"required,gte=0"`
}

// TableName TopicVolumeHistory's table name
func (*TopicVolumeHistory) TableName() string {
	return TableNameTopicVolumeHistory
}
