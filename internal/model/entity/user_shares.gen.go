package entity

import (
	"github.com/shopspring/decimal"
)

const TableNameUserShare = "user_shares"

// SettlementShareStatus 新增结算状态枚举
type SettlementShareStatus string

const (
	SettlementStatusUnsettled SettlementShareStatus = "UNSETTLED"
	SettlementShareStatusWin  SettlementShareStatus = "WIN"
	SettlementShareStatusLose SettlementShareStatus = "LOSE"
)

// UserShare 用户话题选项持仓快照表
type UserShare struct {
	BaseModel
	PartnerID        uint64                `gorm:"column:partner_id;not null;comment:关联的接入商ID" json:"partnerId" validate:"required,gt=0"`
	UID              uint64                `gorm:"column:uid;not null;comment:接入商用户ID" json:"uid" validate:"required,gt=0"`
	Username         string                `gorm:"column:username;not null;comment:接入商用户名" json:"username" validate:"required,gt=0"`
	UserID           uint64                `gorm:"column:user_id;not null;uniqueIndex:uk_user_option;comment:用户ID" json:"userId" validate:"required,gt=0"`
	TopicID          uint64                `gorm:"column:topic_id;not null;index;comment:话题ID" json:"topicId" validate:"required,gt=0"`
	OptionID         uint64                `gorm:"column:option_id;not null;uniqueIndex:uk_user_option;comment:话题选项ID" json:"optionId" validate:"required,gt=0"`
	Quantity         uint64                `gorm:"column:quantity;not null;default:0;comment:当前持有的股数" json:"quantity" validate:"gte=0"`
	FrozenQuantity   uint64                `gorm:"column:frozen_quantity;not null;default:0;comment:因挂出卖单而被冻结的股数" json:"frozenQuantity" validate:"gte=0"`
	AvgBuyPrice      decimal.Decimal       `gorm:"column:avg_buy_price;type:decimal(10,8);not null;comment:持仓的加权平均买入成本" json:"avgBuyPrice" validate:"required"`
	SettlementStatus SettlementShareStatus `gorm:"column:settlement_status;type:enum('UNSETTLED','WIN','LOSE');not null;default:UNSETTLED;comment:结算状态" json:"settlementStatus"`
	Profit           decimal.Decimal       `gorm:"column:profit;type:decimal(20,6);not null;default:0;comment:结算获利金额" json:"profit"`
	Version          uint64                `gorm:"column:version;not null;default:0;comment:版本号，用于乐观锁" json:"version" validate:"gte=0"`
}

// TableName UserShare's table name
func (*UserShare) TableName() string {
	return TableNameUserShare
}
