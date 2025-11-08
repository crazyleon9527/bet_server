package entity

import (
	"github.com/hashrace/bet-server/pkg/common"
)

// TopicStatus 定义了话题的状态
type TopicStatus string

const (
	TopicStatusDraft     TopicStatus = "DRAFT"     // 草稿
	TopicStatusOpen      TopicStatus = "OPEN"      // 开放交易
	TopicStatusClosed    TopicStatus = "CLOSED"    // 交易结束
	TopicStatusResolving TopicStatus = "RESOLVING" // 结算中
	TopicStatusResolved  TopicStatus = "RESOLVED"  // 已结算
	TopicStatusCanceled  TopicStatus = "CANCELED"  // 已取消
)

//MULTIPLE 代表主话题（pid）下有多个话题，本身不可交易
//SINGLE   代表主话题（pid）下只有单个话题，本身不可交易
//NONE     代表一个独立的话题，它自己就是主话题（pid = 0），可直接交易
//所有的交易的可交易时间区间都以主话题的 start和end之内交易，其他时间段禁止交易

// TopicType 定义了话题的类型
type TopicType string

const (
	TopicTypeMultiple TopicType = "MULTIPLE" // 合集话题
	TopicTypeSingle   TopicType = "SINGLE"   // 独立话题
	TopicTypeNone     TopicType = "NONE"     // 主话题
)

const TableNameTopic = "topics"

// Topic 预测话题的主表
// @Description 话题的主表。
type Topic struct {
	BaseModel
	// 父话题ID
	Pid uint64 `gorm:"column:pid;not null;default:0;index;comment:父话题ID" json:"pid"`
	// 父话题的标题
	ParentTitle *string `gorm:"-" json:"parentTitle,omitempty"`
	// 父话题的类型 (非数据库字段)
	ParentType *TopicType `gorm:"-" json:"parentType,omitempty"`
	// 主分类ID
	CategoryID uint64 `gorm:"column:category_id;not null;index;comment:所属分类ID" json:"categoryId"`
	// 子分类ID
	CategoryPID *uint64 `gorm:"column:category_pid;index;comment:主分类ID" json:"categoryPID,omitempty"`
	// 分类树
	CategoryTree *string `gorm:"column:category_tree;type:varchar(255);index;comment:分类树" json:"categoryTree,omitempty"`
	// 是否热点(1是/0否)
	Hot uint64 `gorm:"column:hot;not null;default:0;comment:是否热点" json:"hot"`
	// 排序
	Sort uint64 `gorm:"column:sort;not null;default:0;index;comment:排序" json:"sort"`
	// 话题的标题
	Title string `gorm:"column:title;type:varchar(255);not null;comment:话题的标题" json:"title"`
	// 话题的详细描述
	Description *string `gorm:"column:description;type:text;comment:话题的详细描述" json:"description,omitempty"`
	// 合集的封面/缩略图
	Thumb *string `gorm:"column:thumb;type:varchar(512);comment:合集的封面/缩略图" json:"thumb,omitempty"`
	// 话题状态
	// example: OPEN
	Status TopicStatus `gorm:"column:status;type:enum('DRAFT','OPEN','CLOSED','RESOLVING','RESOLVED','CANCELED');not null;default:DRAFT;index;comment:话题状态" json:"status"`
	// 话题类型 (multiple:多话题, single:单话题, none:子话题)
	// example: single
	Type TopicType `gorm:"column:type;type:enum('MULTIPLE','SINGLE','NONE');not null;default:single;index;comment:话题类型" json:"type"`
	// IsFavorite 标记当前用户是否收藏了此话题
	IsFavorite bool `gorm:"-" json:"isFavorite"`
	// 交易开始时间
	Start *common.Timestamp `gorm:"column:start;comment:交易开始时间" json:"start,omitempty"`
	// 交易结束时间
	End *common.Timestamp `gorm:"column:end;comment:交易结束时间" json:"end,omitempty"`
	// 结果判定的官方依据说明
	Resolution *string `gorm:"column:resolution;type:text;comment:结果判定的官方依据说明" json:"resolution,omitempty"`
	// 最终胜出的选项ID
	WinOptionID *uint64 `gorm:"column:win_option_id;comment:最终胜出的选项ID" json:"winOptionId,omitempty"`
	// 此话题的总成交额
	TotalVolume float64 `gorm:"column:total_volume;type:decimal(20,8);not null;default:0.00;comment:此话题的总成交额" json:"totalVolume"`
	// 此话题的总成交股数
	TotalShares uint64 `gorm:"column:total_shares;not null;default:0;comment:此话题的总成交股数" json:"totalShares"`

	// 话题包含的选项列表
	Options []*TopicOption `gorm:"foreignKey:TopicID" json:"options"`

	// 子话题列表 (非数据库字段)
	Children []*Topic `gorm:"-" json:"children,omitempty"`
}

// TableName Topic's table name
func (*Topic) TableName() string {
	return TableNameTopic
}

// TopicListFilter 结构体
type TopicListFilter struct {
	Page        uint64
	PageSize    uint64
	CategoryID  *uint64
	CategoryPID *uint64
	Hot         *uint64
	SortBy      string
	PTopicName  string
	IsFavorite  *bool
}
