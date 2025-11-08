package sms

import "github.com/google/wire"

// ProviderSet 是 sms 包的 provider 集合
var ProviderSet = wire.NewSet(NewMockSmsService)
