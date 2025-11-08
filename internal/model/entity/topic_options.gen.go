package entity

import "github.com/shopspring/decimal"

// OptionSettlementStatus 定义了话题选项的结算状态
type OptionSettlementStatus string

const (
	OptionSettlementStatusWaiting OptionSettlementStatus = "WAITING" // 等待结果
	OptionSettlementStatusWin     OptionSettlementStatus = "WIN"     // 胜出
	OptionSettlementStatusLose    OptionSettlementStatus = "LOSE"    // 未胜出
)

type OptionType uint64

const (
	OptionTypeYes OptionType = 1 // 胜
	OptionTypeNo  OptionType = 0 // 负
)

const TableNameTopicOption = "topic_options"

// TopicOption 预测话题的可交易选项表
// @Description 代表一个话题下的具体可交易选项，例如“是”或“否”。
type TopicOption struct {
	BaseModel
	// 所属话题ID
	TopicID uint64 `gorm:"column:topic_id;not null;index;comment:所属话题ID" json:"topicId"`
	// 选项类型 (例如 1 代表'是', 0 代表'否')
	// example: 1
	Type OptionType `gorm:"column:type;not null;index;comment:选项类型" json:"type"`
	// 选项的显示文字
	// example: 是
	Text string `gorm:"column:text;type:varchar(100);not null;comment:选项的显示文字" json:"text"`
	// 在撮合引擎中对应的唯一交易对代码
	MarketSymbol string `gorm:"column:market_symbol;type:varchar(100);uniqueIndex;comment:在撮合引擎中对应的唯一交易对代码" json:"marketSymbol,omitempty"`
	// 结算操作状态 (WIN: 胜出, WAITING: 待结算, LOSE: 未胜出)
	// example: WIN
	Status OptionSettlementStatus `gorm:"column:status;type:enum('WIN','LOSE','WAITING');not null;default:WAITING;comment:结算操作状态" json:"status"`

	// 该选项的最新一笔成交价格，如果从未成交则为预设值
	// example: 0.5
	LatestPrice *decimal.Decimal `gorm:"-" json:"latestPrice,omitempty"`
}

// TableName TopicOption's table name
func (*TopicOption) TableName() string {
	return TableNameTopicOption
}
