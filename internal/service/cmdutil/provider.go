package cmdutil

import "github.com/google/wire"

// ProviderSet 是 cmdutil 服务的 provider 集合
var ProviderSet = wire.NewSet(
	NewRecoveryService,
)
