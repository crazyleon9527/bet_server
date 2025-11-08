package entity

// CategoryStatus 定义了分类的激活状态
type CategoryStatus uint64

const (
	CategoryStatusInactive CategoryStatus = 0 // 未激活
	CategoryStatusActive   CategoryStatus = 1 // 已激活
)

// CategoryStyle 定义了分类的前端展示样式
type CategoryStyle string

const (
	CategoryStyleDefault   CategoryStyle = "DEFAULT"   // 默认
	CategoryStyleHighlight CategoryStyle = "HIGHLIGHT" // 高亮
	CategoryStyleCard      CategoryStyle = "CARD"      // 卡片
	CategoryStyleMinimal   CategoryStyle = "MINIMAL"   // 简约
)

const TableNameTopicCategory = "topic_categories"

// TopicCategory 话题的分类表
// @Description 定义了话题的分类信息，用于组织和展示不同类型的话题。
type TopicCategory struct {
	BaseModel
	// 父分类ID，为0表示是根分类
	ParentID uint64 `gorm:"column:parent_id;not null;default:0;index;comment:父分类ID" json:"parentId"`
	// 分类名称
	Name string `gorm:"column:name;type:varchar(50);not null;comment:分类名称" json:"name"`
	// 分类的简要描述
	Description *string `gorm:"column:description;type:varchar(255);comment:分类的简要描述" json:"description,omitempty"`
	// 排序值，数值越大越靠前
	Sort uint64 `gorm:"column:sort;not null;default:0;comment:排序值，数值越小越靠前" json:"sort"`
	// 是否激活 (0: 未激活, 1: 已激活)
	// example: 1
	Status CategoryStatus `gorm:"column:status;type:tinyint(1);not null;default:1;comment:是否激活" json:"status"`
	// 前端展示样式
	// example: DEFAULT
	Style CategoryStyle `gorm:"column:style;type:enum('DEFAULT','HIGHLIGHT','CARD','MINIMAL');not null;default:DEFAULT;comment:前端展示样式" json:"style"`

	Children []*TopicCategory `json:"children,omitempty" gorm:"-"` // gorm:"-" 此字段不映射到数据库
}

// TableName TopicCategory's table name
func (*TopicCategory) TableName() string {
	return TableNameTopicCategory
}
