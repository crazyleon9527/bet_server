package entity

import (
	"github.com/shopspring/decimal"
)

// TransactionRefType 定义了流水关联的外部记录类型
type TransactionRefType string

const (
	TransactionRefTypeTrades       TransactionRefType = "trades"
	TransactionRefTypeOrderCancel  TransactionRefType = "orders_cancel"
	TransactionRefTypeOrderFreeze  TransactionRefType = "orders_freeze"
	TransactionRefTypeTradesDebit  TransactionRefType = "trades_debit"
	TransactionRefTypeTradesFee    TransactionRefType = "trades_fee"
	TransactionRefTypeTradesCredit TransactionRefType = "trades_credit"
	TransactionRefTypeOrderSplit   TransactionRefType = "orders_split"
	TransactionRefTypeTradesMerge  TransactionRefType = "trades_merge"
	TransactionRefTypeShareEvents  TransactionRefType = "share_events"
	TransactionRefTypeOrders       TransactionRefType = "orders"
)

const TableNameTransaction = "transactions"

// Transaction 接入商钱包交易流水总账本
// @Description 记录接入商钱包的每一笔资金变动，并追溯到触发该变动的具体用户。
type Transaction struct {
	BaseModel
	// 接入商ID
	PartnerID uint64 `gorm:"column:partner_id;not null;index;comment:接入商ID" json:"partnerId"`
	// 接入商账户ID (指向partner_accounts.id)
	AccountID uint64 `gorm:"column:account_id;not null;index;comment:接入商账户ID" json:"accountId"`
	// 触发用户ID (指向users.id)
	TriggerUserID uint64 `gorm:"column:trigger_user_id;not null;index;comment:触发用户ID" json:"triggerUserId"`
	// 触发用户的接入商侧UID
	TriggerUserUID *uint64 `gorm:"column:trigger_user_uid;comment:触发用户的接入商侧UID" json:"triggerUserUid,omitempty"`
	// 触发用户的用户名
	TriggerUserUsername *string `gorm:"column:trigger_user_username;type:varchar(50);comment:触发用户的用户名" json:"triggerUserUsername,omitempty"`
	// 账变类型ID
	TypeID uint64 `gorm:"column:type_id;not null;index;comment:账变类型ID" json:"typeId"`
	// 货币单位
	Currency string `gorm:"column:currency;type:varchar(20);not null;comment:货币单位" json:"currency"`
	// 变动金额
	Amount decimal.Decimal `gorm:"column:amount;type:decimal(20,6);not null;comment:变动金额" json:"amount"`
	// 本次变动前的余额
	BalanceBefore decimal.Decimal `gorm:"column:balance_before;type:decimal(20,6);not null;comment:本次变动前的余额" json:"balanceBefore"`
	// 本次变动后的余额
	BalanceAfter decimal.Decimal `gorm:"column:balance_after;type:decimal(20,6);not null;comment:本次变动后的余额" json:"balanceAfter"`
	// 关联的外部记录ID
	RefID uint64 `gorm:"column:ref_id;not null;index:idx_ref;comment:关联的外部记录ID" json:"refId"`
	// 关联的外部记录类型
	RefType TransactionRefType `gorm:"column:ref_type;type:varchar(50);not null;index:idx_ref;comment:关联的外部记录类型" json:"refType"`
	// 备注信息
	Notes *string `gorm:"column:notes;type:varchar(255);comment:备注信息" json:"notes,omitempty"`

	// 用于预加载账变类型的详细信息
	TransactionType *TransactionType `gorm:"foreignKey:TypeID" json:"transactionType,omitempty"`
}

// TableName Transaction's table name
func (*Transaction) TableName() string {
	return TableNameTransaction
}
