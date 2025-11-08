package email

import "github.com/google/wire"

// ProviderSet 是 email 包的 provider 集合。
var ProviderSet = wire.NewSet(NewMockEmailService)
