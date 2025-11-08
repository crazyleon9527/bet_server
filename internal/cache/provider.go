package cache

import (
	"github.com/google/wire"
)

// ProviderSet 包含了 cache 包中所有的 GWire provider
var ProviderSet = wire.NewSet(
	NewPartnerAccountCache,
)
