package entity

import (
	"github.com/shopspring/decimal"
)

// OrderSide 定义了订单的类型 (可与 order_history 共用)
type OrderSide string

const (
	OrderSideBuy  OrderSide = "BUY"  // 买入
	OrderSideSell OrderSide = "SELL" // 卖出
)

// OrderStatus 定义了当前有效订单的状态
type OrderStatus string

const (
	OrderStatusOpen            OrderStatus = "OPEN"             // 开放中
	OrderStatusUserCancel      OrderStatus = "USER_CANCEL"      // 用户取消
	OrderStatusSystemCancel    OrderStatus = "SYSTEM_CANCEL"    // 用户取消
	OrderStatusPartiallyFilled OrderStatus = "PARTIALLY_FILLED" // 订单部分成交
	OrderStatusComplete        OrderStatus = "COMPLETE"         // 订单完成
)

type OrderSettlementStatus string

const (
	OrderSettlementStatusTrading OrderSettlementStatus = "TRADING" // 交易中
	OrderSettlementStatusPending OrderSettlementStatus = "PENDING" // 待结算
	OrderSettlementStatusSettled OrderSettlementStatus = "SETTLED" // 结算完成

)

type OrderType string

const (
	OrderTypeLimit  OrderType = "LIMIT"
	OrderTypeMarket OrderType = "MARKET"
)

const TableNameOrder = "orders"

// Order 用户当前有效的委托订单表（热表）
type Order struct {
	BaseModel
	PartnerID        uint64          `gorm:"column:partner_id;not null;comment:关联的接入商ID" json:"partnerId" validate:"required,gt=0"`
	UID              uint64          `gorm:"column:uid;not null;comment:接入商用户ID" json:"uid" validate:"required,gt=0"`
	Username         string          `gorm:"column:username;not null;comment:接入商用户名" json:"username" validate:"required,gt=0"`
	UserID           uint64          `gorm:"column:user_id;not null;index:idx_user_topic;comment:用户ID" json:"userId" validate:"required,gt=0"`
	TopicID          uint64          `gorm:"column:topic_id;not null;index:idx_user_topic;comment:话题ID" json:"topicId" validate:"required,gt=0"`
	OptionID         uint64          `gorm:"column:option_id;not null;comment:话题选项ID" json:"optionId" validate:"required,gt=0"`
	OrderType        OrderType       `gorm:"column:order_type;type:enum('LIMIT','MARKET');not null;default:LIMIT" json:"orderType"`
	OrderSide        OrderSide       `gorm:"column:order_side;type:enum('BUY','SELL');not null;index:idx_status_type;comment:订单类型" json:"orderSide" validate:"required"`
	Price            decimal.Decimal `gorm:"column:price;type:decimal(10,8);not null;comment:委托价格" json:"price" validate:"required"`
	TotalQuantity    uint64          `gorm:"column:total_quantity;not null;comment:委托的总股数" json:"totalQuantity" validate:"required,gt=0"`
	FilledQuantity   uint64          `gorm:"column:filled_quantity;not null;default:0;comment:已成交的股数" json:"filledQuantity" validate:"gte=0"`
	UnfilledQuantity uint64          `gorm:"column:unfilled_quantity;not null;comment:尚未成交的股数" json:"unfilledQuantity" validate:"gte=0"`
	RequestID        string          `gorm:"column:request_id;index:idx_request_id;comment:幂等性检查的唯一请求ID" json:"requestId"`
	Note             string          `gorm:"column:note;comment:订单备注" json:"note"`
	AutoSplit        bool            `gorm:"column:auto_split;not null;default:0;comment:是否自动拆分" json:"autoSplit"`
	Total            decimal.Decimal `gorm:"column:total;type:decimal(20,6);comment:总额(拆分最大金额)" json:"total"`

	Status           OrderStatus           `gorm:"column:status;type:enum('OPEN','USER_CANCEL','SYSTEM_CANCEL','COMPLETE');not null;default:OPEN;index:idx_status_type;comment:订单状态" json:"status" validate:"required"`
	SettlementStatus OrderSettlementStatus `gorm:"column:settlement_status;type:enum('TRADING','PENDING','SETTLED');not null;default:PENDING;index:idx_status_type;comment:订单结算状态" json:"settlementStatus" validate:"required"`
}

// TableName Order's table name
func (*Order) TableName() string {
	return TableNameOrder
}
