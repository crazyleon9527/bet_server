package entity

// APIKeyStatus 定义了API凭证的状态
type APIKeyStatus string

const (
	APIKeyStatusActive  APIKeyStatus = "ACTIVE"  // 有效
	APIKeyStatusRevoked APIKeyStatus = "REVOKED" // 已吊销
)

const TableNamePartnerAPIKey = "partner_api_keys"

// PartnerAPIKey 接入商API凭证表
type PartnerAPIKey struct {
	BaseModel
	PartnerID  uint64       `gorm:"column:partner_id;not null;comment:关联的接入商ID" json:"partnerId" validate:"required,gt=0"`
	APIKey     string       `gorm:"column:api_key;type:varchar(128);not null;uniqueIndex;comment:API Key (公开)" json:"apiKey" validate:"required"`
	APISecret  string       `gorm:"column:api_secret;not null;comment:API Secret (需哈希存储)" json:"-"`
	AllowedIps string       `gorm:"column:allowed_ips;comment:允许调用API的IP白名单，JSON数组格式" json:"allowedIps,omitempty" validate:"omitempty,json"`
	Status     APIKeyStatus `gorm:"column:status;type:varchar(20);not null;default:ACTIVE;comment:凭证状态" json:"status" validate:"required"`
}

// TableName PartnerAPIKey's table name
func (*PartnerAPIKey) TableName() string {
	return TableNamePartnerAPIKey
}
