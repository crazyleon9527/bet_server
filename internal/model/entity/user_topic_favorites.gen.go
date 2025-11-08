package entity

// FavoriteStatus 定义了收藏记录的有效状态
type FavoriteStatus uint64

const (
	FavoriteStatusInactive FavoriteStatus = 0 // 无效（取消收藏）
	FavoriteStatusActive   FavoriteStatus = 1 // 有效（已收藏）
)

const TableNameUserTopicFavorite = "user_topic_favorites"

// UserTopicFavorite 用户收藏话题的关联表
type UserTopicFavorite struct {
	BaseModel
	UserID  uint64         `gorm:"column:user_id;not null;index;comment:用户ID" json:"userId" validate:"required,gt=0"`
	TopicID uint64         `gorm:"column:topic_id;not null;index;comment:话题ID" json:"topicId" validate:"required,gt=0"`
	Status  FavoriteStatus `gorm:"column:status;type:tinyint(1) unsigned;not null;default:1;comment:是否有效" json:"status" validate:"gte=0"`
}

// TableName UserTopicFavorite's table name
func (*UserTopicFavorite) TableName() string {
	return TableNameUserTopicFavorite
}
