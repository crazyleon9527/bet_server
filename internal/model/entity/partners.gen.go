package entity

// PartnerStatus 定义了接入商的状态
type PartnerStatus string

const (
	PartnerStatusPending    PartnerStatus = "PENDING"    // 待审核
	PartnerStatusActive     PartnerStatus = "ACTIVE"     // 已激活
	PartnerStatusSuspended  PartnerStatus = "SUSPENDED"  // 已暂停
	PartnerStatusTerminated PartnerStatus = "TERMINATED" // 已终止
)

const TableNamePartner = "partners"

// Partner 接入商信息表
type Partner struct {
	BaseModel
	EventCallbackURL *string       `gorm:"column:event_callback_url;comment:接收订单和结算等事件的S2S回调URL"`
	PartnerCode      string        `gorm:"column:partner_code;type:varchar(50);not null;uniqueIndex;comment:接入商唯一代码" json:"partnerCode" validate:"required"`
	Name             string        `gorm:"column:name;type:varchar(100);not null;comment:接入商团队名称" json:"name" validate:"required,min=2"`
	ContactPerson    *string       `gorm:"column:contact_person;type:varchar(50);comment:主要联系人姓名" json:"contactPerson,omitempty"`
	ContactEmail     *string       `gorm:"column:contact_email;type:varchar(100);comment:联系邮箱" json:"contactEmail,omitempty" validate:"omitempty,email"`
	Status           PartnerStatus `gorm:"column:status;type:enum('PENDING','ACTIVE','SUSPENDED','TERMINATED');not null;default:PENDING;comment:状态" json:"status" validate:"required"`
}

// TableName Partner's table name
func (*Partner) TableName() string {
	return TableNamePartner
}
