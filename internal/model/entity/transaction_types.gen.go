package entity

// TransactionTypeCode 定义了账变类型的程序代码
type TransactionTypeCode string

const (
	TransactionTypeCodeDeposit       TransactionTypeCode = "DEPOSIT"        // 用户充值
	TransactionTypeCodeWithdrawal    TransactionTypeCode = "WITHDRAWAL"     // 用户提现
	TransactionTypeCodeTradeDebit    TransactionTypeCode = "TRADE_DEBIT"    // 交易支出 (买入)
	TransactionTypeCodeTradeCredit   TransactionTypeCode = "TRADE_CREDIT"   // 交易收入 (卖出)
	TransactionTypeCodeTradeFee      TransactionTypeCode = "TRADE_FEE"      // 交易手续费
	TransactionTypeCodeTradeFreeze   TransactionTypeCode = "TRADE_FREEZE"   // 交易冻结
	TransactionTypeCodeTradeUnfreeze TransactionTypeCode = "TRADE_UNFREEZE" // 交易解冻
	TransactionTypeCodeSettleCredit  TransactionTypeCode = "SETTLE_CREDIT"  // 结算收入 (盈利)
	TransactionTypeCodeSplitDebit    TransactionTypeCode = "SPLIT_DEBIT"    // 分拆支出
	TransactionTypeCodeMergeCredit   TransactionTypeCode = "MERGE_CREDIT"   // 合并支出
)

// TransactionIOType 定义了收支类型
type TransactionIOType string

// ChangeType 定义了余额的变动类型
type ChangeType string

const (
	ChangeTypeIncrease ChangeType = "INCREASE" // 增加
	ChangeTypeDecrease ChangeType = "DECREASE" // 减少
	ChangeTypeNone     ChangeType = "NONE"     // 无影响
)

const (
	TransactionIOTypeIn  TransactionIOType = "IN"  // 收入
	TransactionIOTypeOut TransactionIOType = "OUT" // 支出
)

const TableNameTransactionType = "transaction_types"

// TransactionType 账变类型定义表
type TransactionType struct {
	BaseModel
	Code        TransactionTypeCode `gorm:"column:code;type:varchar(50);not null;uniqueIndex;comment:程序代码中使用的唯一标识符" json:"code" validate:"required"`
	Name        string              `gorm:"column:name;type:varchar(100);not null;comment:在界面上显示的中文名称" json:"name" validate:"required"`
	Type        TransactionIOType   `gorm:"column:type;type:enum('IN','OUT');not null;comment:收支类型" json:"type" validate:"required"`
	Description *string             `gorm:"column:description;type:varchar(255);comment:关于此类型的详细描述" json:"description,omitempty"`
	// 定义对余额的具体操作
	BalanceChangeType ChangeType `gorm:"column:balance_change_type;type:enum('INCREASE','DECREASE','NONE');not null;default:NONE;comment:可用余额变动类型" json:"balanceChangeType"`
	// 定义对冻结金额的具体操作
	FrozenChangeType ChangeType `gorm:"column:frozen_change_type;type:enum('INCREASE','DECREASE','NONE');not null;default:NONE;comment:冻结余额变动类型" json:"frozenChangeType"`
}

// TableName TransactionType's table name
func (*TransactionType) TableName() string {
	return TableNameTransactionType
}
