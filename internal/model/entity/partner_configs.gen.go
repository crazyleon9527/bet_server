package entity

// PartnerConfigKey 定义了接入商配置项的键
type PartnerConfigKey string

const (
	PartnerConfigKeyFeeRate       PartnerConfigKey = "FEE_RATE"       // 印花税率
	PartnerConfigKeyWithdrawalFee PartnerConfigKey = "WITHDRAWAL_FEE" // 提现手续费
)

const TableNamePartnerConfig = "partner_configs"

// PartnerConfig 接入商配置表
type PartnerConfig struct {
	BaseModel
	PartnerID   uint64           `gorm:"column:partner_id;not null;uniqueIndex:uk_partner_config;comment:关联的接入商ID" json:"partnerId" validate:"required,gt=0"`
	ConfigKey   PartnerConfigKey `gorm:"column:config_key;type:varchar(100);not null;uniqueIndex:uk_partner_config;comment:配置项键" json:"configKey" validate:"required"`
	ConfigValue string           `gorm:"column:config_value;type:text;not null;comment:配置项的值" json:"configValue" validate:"required"`
	Description *string          `gorm:"column:description;type:varchar(255);comment:配置项说明" json:"description,omitempty"`
}

// TableName PartnerConfig's table name
func (*PartnerConfig) TableName() string {
	return TableNamePartnerConfig
}
