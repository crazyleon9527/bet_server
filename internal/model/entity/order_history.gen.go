package entity

import (
	"time"

	"github.com/shopspring/decimal"
)

const TableNameOrderHistory = "order_history"

// OrderHistory 用户历史委托订单归档表（冷表）
type OrderHistory struct {
	BaseModel
	OriginalOrderID     uint64             `gorm:"column:original_order_id;not null;comment:原始订单ID (来自orders.id)" json:"originalOrderId" validate:"required,gt=0"`
	PartnerID           uint64             `gorm:"column:partner_id;not null;comment:关联的接入商ID" json:"partnerId" validate:"required,gt=0"`
	UID                 uint64             `gorm:"column:uid;not null;comment:接入商用户ID" json:"uid" validate:"required,gt=0"`
	Username            string             `gorm:"column:username;not null;comment:接入商用户名" json:"username" validate:"required,gt=0"`
	UserID              uint64             `gorm:"column:user_id;not null;comment:下单用户ID" json:"userId" validate:"required,gt=0"`
	TopicID             uint64             `gorm:"column:topic_id;not null;comment:话题ID" json:"topicId" validate:"required,gt=0"`
	OptionID            uint64             `gorm:"column:option_id;not null;comment:话题选项ID" json:"optionId" validate:"required,gt=0"`
	OrderType           OrderSide          `gorm:"column:order_type;type:varchar(20);not null;comment:订单类型" json:"orderType" validate:"required"`
	Category            OrderType          `gorm:"column:category;type:enum('LIMIT','MARKET');not null;default:LIMIT" json:"category"`
	Price               decimal.Decimal    `gorm:"column:price;not null;comment:委托价格" json:"price" validate:"required,gt=0"`
	TotalQuantity       uint64             `gorm:"column:total_quantity;not null;comment:委托的总股数" json:"totalQuantity" validate:"required,gt=0"`
	FinalFilledQuantity uint64             `gorm:"column:final_filled_quantity;not null;comment:最终成交的股数" json:"finalFilledQuantity" validate:"required,gte=0"`
	AvgFillPrice        decimal.Decimal    `gorm:"column:avg_fill_price;comment:成交的加权平均价格" json:"avgFillPrice,omitempty" validate:"omitempty,gte=0"`
	FinalStatus         OrderHistoryStatus `gorm:"column:final_status;type:varchar(50);not null;comment:订单的最终状态" json:"finalStatus" validate:"required"`
	CompletedAt         *time.Time         `gorm:"column:completed_at;comment:订单完成（进入此表）的时间" json:"completedAt,omitempty"`
}

// OrderHistoryStatus 定义了历史订单的最终状态
type OrderHistoryStatus string

const (
	OrderHistoryStatusCompleted                  OrderHistoryStatus = "COMPLETED"                     // 完成，不一定完全成交
	OrderHistoryStatusCanceled                   OrderHistoryStatus = "CANCELED"                      // 已取消
	OrderHistoryStatusPartiallyFilledAndCanceled OrderHistoryStatus = "PARTIALLY_FILLED_AND_CANCELED" // 部分成交后取消
)

// TableName OrderHistory's table name
func (*OrderHistory) TableName() string {
	return TableNameOrderHistory
}
