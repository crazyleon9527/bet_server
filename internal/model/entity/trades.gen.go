package entity

import (
	"github.com/hashrace/bet-server/pkg/common"
	"github.com/shopspring/decimal"
)

const TableNameTrade = "trades"

// Trade 交易成交记录表
type Trade struct {
	BaseModel
	TopicID        uint64           `gorm:"column:topic_id;not null;comment:话题ID" json:"topicId"`                                            // 话题ID
	OptionID       uint64           `gorm:"column:option_id;not null;comment:话题选项ID" json:"optionId"`                                        // 话题选项ID
	BuyerID        uint64           `gorm:"column:buyer_id;not null;comment:买方用户ID" json:"buyerId"`                                          // 买方用户ID
	SellerID       uint64           `gorm:"column:seller_id;not null;comment:卖方用户ID" json:"sellerId"`                                        // 卖方用户ID
	BuyOrderID     uint64           `gorm:"column:buy_order_id;not null;comment:买方订单ID" json:"buyOrderId"`                                   // 买方订单ID
	SellOrderID    uint64           `gorm:"column:sell_order_id;not null;comment:卖方订单ID" json:"sellOrderId"`                                 // 卖方订单ID
	BuyerUsername  string           `gorm:"column:buyer_username;type:varchar(50);not null;comment:买方用户名" json:"buyerUsername"`              //买家用户名
	SellerUsername string           `gorm:"column:seller_username;type:varchar(50);not null;comment:卖方用户名" json:"sellerUsername"`            //卖家用户名
	Quantity       uint64           `gorm:"column:quantity;not null;comment:本次成交的股数" json:"quantity"`                                        // 本次成交的股数
	Price          decimal.Decimal  `gorm:"column:price;type:decimal(10,8);not null;comment:本次成交的价格" json:"price"`                           //成交的单价
	Turnover       decimal.Decimal  `gorm:"column:turnover;->;type:decimal(20,8);not null;comment:交易总额" json:"turnover"`                     // 本次成交的价格
	TradeTime      common.Timestamp `gorm:"column:trade_time;not null;default:CURRENT_TIMESTAMP(6);comment:成交的精确时间" json:"tradeTime"`        // 成交的精确时间
	IsTakerBuy     bool             `gorm:"column:is_taker_buy;not null;comment:是否是买方作为Taker（主动吃单）: 1-是, 0-否 (即卖方是Taker)" json:"isTakerBuy"` // 是否是买方作为Taker（主动吃单）: 1-是, 0-否 (即卖方是Taker)
}

// TableName Trade's table name
func (*Trade) TableName() string {
	return TableNameTrade
}
