package entity

import "github.com/shopspring/decimal"

const TableNameShareEvent = "share_events"

// EventType 定义了份额事件的类型
type EventType string

const (
	EventTypeSplit EventType = "SPLIT" // 拆分
	EventTypeMerge EventType = "MERGE" // 合并
)

// ShareEvent 用户份额自动拆分与合并事件记录表
type ShareEvent struct {
	BaseModel
	PartnerID      uint64          `gorm:"column:partner_id;not null;comment:商户ID" json:"partnerId"`
	UID            uint64          `gorm:"column:uid;not null;comment:商户用户ID" json:"uid"`
	Username       string          `gorm:"column:username;not null;comment:商户用户用户名" json:"username"`
	UserID         uint64          `gorm:"column:user_id;not null;index:idx_user_topic;comment:触发此事件的用户ID" json:"userId"`
	TopicID        uint64          `gorm:"column:topic_id;not null;index:idx_user_topic;comment:关联的话题ID" json:"topicId"`
	TriggerOrderID uint64          `gorm:"column:trigger_order_id;not null;index:idx_trigger_order_id;comment:触发此事件的订单ID" json:"triggerOrderId"`
	TriggerTradeID uint64          `gorm:"column:trigger_trade_id;index:idx_trigger_trade_id;comment:触发此事件的成交ID" json:"triggerTradeId"`
	EventType      EventType       `gorm:"column:event_type;type:enum('SPLIT','MERGE');not null;comment:事件类型: SPLIT-拆分, MERGE-合并" json:"eventType"`
	OptionYesID    uint64          `gorm:"column:option_yes_id;not null;comment:份额对中的选项Yes的ID" json:"optionYesId"`
	OptionNoID     uint64          `gorm:"column:option_no_id;not null;comment:份额对中的选项No的ID" json:"optionNoId"`
	Quantity       uint64          `gorm:"column:quantity;not null;comment:本次拆分/合并的份额对数量" json:"quantity"`
	AmountReturned decimal.Decimal `gorm:"column:amount_returned;type:decimal(20,6);comment:合并时返还给用户的代币金额" json:"amountReturned"`
}

func (*ShareEvent) TableName() string {
	return TableNameShareEvent
}
