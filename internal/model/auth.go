package model

// PartnerLoginRequest 是接入商发起登录请求的加密荷载结构体
type PartnerLoginRequest struct {
	Data string `json:"data" validate:"required"` // 加密后的用户数据
}

// PartnerLoginPayload 是被加密在 Data 字段内的实际用户数据
type PartnerLoginPayload struct {
	UID       uint64 `json:"uid" validate:"required"`       // 接入商系统的用户ID
	Username  string `json:"username" validate:"required"`  // 接入商系统的用户名
	Nickname  string `json:"nickname,omitempty"`            // 用户的显示昵称
	Avatar    string `json:"avatar,omitempty"`              // 用户头像URL
	Timestamp uint64 `json:"timestamp" validate:"required"` // 防止重放攻击
}

// PartnerLoginResponse 是成功登录后返回给接入商的数据
type PartnerLoginResponse struct {
	Token     string `json:"token"`
	ExpiresIn uint64 `json:"expiresIn"`
}
