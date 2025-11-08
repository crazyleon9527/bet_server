package entity

// UserType 定义了用户的类型
type UserType string

const (
	UserTypeNormal        UserType = "NORMAL"         // 普通用户
	UserTypeInternalStaff UserType = "INTERNAL_STAFF" // 内部员工
)

// UserStatus 定义了用户的账户状态
type UserStatus uint64

const (
	UserStatusActive   UserStatus = 1 // 正常
	UserStatusInactive UserStatus = 2 // 未激活/禁用
	UserStatusBanned   UserStatus = 3 // 已封禁
)

const TableNameUser = "users"

// User 用户表
type User struct {
	BaseModel
	Username       string     `gorm:"column:username;type:varchar(50);not null;uniqueIndex;comment:用户名" json:"username" validate:"required,min=2,max=50"`
	Nickname       string     `gorm:"column:nickname;type:varchar(50);not null;comment:用户的显示昵称" json:"nickname" validate:"required,min=2,max=50"`
	UID            uint64     `gorm:"column:uid;not null;comment:接入商用户ID" json:"uid" validate:"required,gt=0"`
	PartnerID      uint64     `gorm:"column:partner_id;not null;comment:接入商ID" json:"partnerId" validate:"required,gt=0"`
	Avatar         *string    `gorm:"column:avatar;type:varchar(512);comment:用户头像的URL" json:"avatar,omitempty" validate:"omitempty,url"`
	UserType       UserType   `gorm:"column:user_type;type:enum('NORMAL','INTERNAL_STAFF');not null;default:NORMAL;comment:用户类型" json:"userType" validate:"required"`
	Status         UserStatus `gorm:"column:status;type:tinyint(5);not null;default:1;comment:账户状态" json:"status" validate:"required"`
	RegistrationIP *string    `gorm:"column:registration_ip;type:varchar(45);comment:注册时使用的IP地址" json:"registrationIp,omitempty" validate:"omitempty,ip"`
}

// TableName User's table name
func (*User) TableName() string {
	return TableNameUser
}
