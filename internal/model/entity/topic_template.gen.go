package entity

const TableNameTopicTemplate = "topic_templates"

// TopicTemplate 话题生成模板表
type TopicTemplate struct {
	BaseModel
	Pid                  uint64    `gorm:"column:pid;not null;default:0;comment:父模板ID" json:"pid"`
	TopicType            TopicType `gorm:"column:topic_type;type:enum('MULTIPLE','SINGLE','NONE');not null;default:MULTIPLE;comment:主话题类型" json:"topicType"`
	CategoryID           uint64    `gorm:"column:category_id;not null;comment:分类ID" json:"categoryId"`
	CategoryPID          *uint64   `gorm:"column:category_pid;index;comment:主分类ID" json:"categoryPID,omitempty"`
	TitleTemplate        string    `gorm:"column:title_template;not null;comment:标题模板" json:"titleTemplate"`
	DescriptionTemplate  string    `gorm:"column:description_template;comment:描述模板" json:"descriptionTemplate"`
	DefaultDurationHours uint      `gorm:"column:default_duration_hours;not null;default:24;comment:交易持续小时数" json:"defaultDurationHours"`
	Status               bool      `gorm:"column:status;not null;default:1;comment:状态: 1-启用, 0-禁用" json:"status"`
}

// TableName TopicTemplate's table name
func (*TopicTemplate) TableName() string {
	return TableNameTopicTemplate
}
