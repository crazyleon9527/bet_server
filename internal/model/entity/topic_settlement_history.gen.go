package entity

import (
	"gorm.io/datatypes"
)

// SettlementHistoryStatus 定义了结算操作的状态
type SettlementHistoryStatus string

const (
	SettlementHistoryStatusSuccess  SettlementHistoryStatus = "SUCCESS"  // 成功
	SettlementHistoryStatusFailure  SettlementHistoryStatus = "FAILURE"  // 失败
	SettlementHistoryStatusRollback SettlementHistoryStatus = "ROLLBACK" // 回滚
)

const TableNameTopicSettlementHistory = "topic_settlement_history"

// TopicSettlementHistory 话题结算操作的审计日志表
type TopicSettlementHistory struct {
	BaseModel
	TopicID          uint64                  `gorm:"column:topic_id;not null;index;comment:被结算的话题ID" json:"topicId" validate:"required,gt=0"`
	SettledByAdminID uint64                  `gorm:"column:settled_by_admin_id;not null;comment:执行结算操作的管理员ID" json:"settledByAdminId" validate:"required,gt=0"`
	WinOptionID      uint64                  `gorm:"column:win_option_id;not null;comment:本次操作指定的胜出选项ID" json:"winOptionId" validate:"required,gt=0"`
	PayoutDetails    datatypes.JSON          `gorm:"column:payout_details;type:json;comment:结算详情的JSON存档" json:"payoutDetails,omitempty"`
	Notes            *string                 `gorm:"column:notes;type:text;comment:管理员填写的关于此次结算的备注信息" json:"notes,omitempty"`
	Status           SettlementHistoryStatus `gorm:"column:status;type:enum('SUCCESS','FAILURE','ROLLBACK');not null;comment:结算操作状态" json:"status" validate:"required"`
}

// TableName TopicSettlementHistory's table name
func (*TopicSettlementHistory) TableName() string {
	return TableNameTopicSettlementHistory
}
