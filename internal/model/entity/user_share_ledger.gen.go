package entity

const TableNameUserShareLedger = "user_share_ledgers"

// UserShareLedger 用户持仓流水总账本
type UserShareLedger struct {
	BaseModel
	PartnerID      uint64                    `gorm:"column:partner_id;not null;index:idx_partner_uid;comment:商户ID" json:"partnerId"`
	UID            uint64                    `gorm:"column:uid;not null;index:idx_partner_uid;comment:商户用户ID" json:"uid"`
	Username       string                    `gorm:"column:username;type:varchar(50);not null;comment:商户用户用户名" json:"username"`
	UserID         uint64                    `gorm:"column:user_id;not null;index:idx_user_option;comment:用户ID" json:"userId"`
	TopicID        uint64                    `gorm:"column:topic_id;not null;comment:话题ID" json:"topicId"`
	OptionID       uint64                    `gorm:"column:option_id;not null;index:idx_user_option;comment:话题选项ID" json:"optionId"`
	ChangeType     UserShareLedgerChangeType `gorm:"column:change_type;type:varchar(50);not null;comment:变动类型" json:"changeType"`
	ChangeAmount   int64                     `gorm:"column:change_amount;not null;comment:本次变动的股数" json:"changeAmount"`
	QuantityBefore uint64                    `gorm:"column:quantity_before;not null;comment:变动前可用股数" json:"quantityBefore"`
	QuantityAfter  uint64                    `gorm:"column:quantity_after;not null;comment:变动后可用股数" json:"quantityAfter"`
	FrozenBefore   uint64                    `gorm:"column:frozen_before;not null;comment:变动前冻结股数" json:"frozenBefore"`
	FrozenAfter    uint64                    `gorm:"column:frozen_after;not null;comment:变动后冻结股数" json:"frozenAfter"`
	RefID          uint64                    `gorm:"column:ref_id;not null;index:idx_ref;comment:关联的外部记录ID" json:"refId"`
	RefType        string                    `gorm:"column:ref_type;type:varchar(50);not null;comment:关联的外部记录类型" json:"refType"`
	Notes          string                    `gorm:"column:notes;type:varchar(255);comment:备注信息" json:"notes"`
}

func (*UserShareLedger) TableName() string {
	return TableNameUserShareLedger
}

// UserShareLedgerChangeType 定义持仓流水变动类型
type UserShareLedgerChangeType string

const (
	UserShareLedgerChangeTypeCancelUnfreeze UserShareLedgerChangeType = "CANCEL_UNFREEZE"
	UserShareLedgerChangeTypeSellFreeze     UserShareLedgerChangeType = "SELL_FREEZE"
	UserShareLedgerChangeTypeBuyTrade       UserShareLedgerChangeType = "BUY_TRADE"
	UserShareLedgerChangeTypeSellTradeDebit UserShareLedgerChangeType = "SELL_TRADE_DEBIT"
	UserShareLedgerChangeTypeSplitCredit    UserShareLedgerChangeType = "SPLIT_CREDIT"
	UserShareLedgerChangeTypeMergeDebit     UserShareLedgerChangeType = "MERGE_DEBIT"
)
