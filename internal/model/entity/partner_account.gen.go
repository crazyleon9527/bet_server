// 文件路径: internal/model/entity/partner_account.gen.go
package entity

import (
	"github.com/shopspring/decimal"
)

const TableNamePartnerAccount = "partner_accounts"

// PartnerAccount 接入商资金账户表
// @Description 存储每個接入商的资金，币种，余额等核心信息。
type PartnerAccount struct {
	BaseModel
	// 接入商ID (关联 partners.id)
	PartnerID uint64 `gorm:"column:partner_id;not null;uniqueIndex:uk_partner_currency;comment:接入商ID" json:"partnerId"`
	// 货币 (例如: TWD, USD, POINTS)
	Currency string `gorm:"column:currency;type:varchar(20);not null;uniqueIndex:uk_partner_currency;comment:货币" json:"currency"`
	// 可用余额
	Balance decimal.Decimal `gorm:"column:balance;type:decimal(20,6);not null;comment:可用余额" json:"balance"`
	// 冻结金额
	Frozen decimal.Decimal `gorm:"column:frozen;type:decimal(20,6);not null;comment:冻结金额" json:"frozen"`
	// 版本号，用于乐观锁
	Version uint64 `gorm:"column:version;not null;default:0;comment:版本号，用于乐观锁" json:"version"`
	// 账户状态: 1-正常, 0-禁用
	Status bool `gorm:"column:status;not null;default:1;comment:账户状态" json:"status"`
}

// TableName PartnerAccount's table name
func (*PartnerAccount) TableName() string {
	return TableNamePartnerAccount
}
