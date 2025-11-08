package s2s

import (
	"github.com/google/wire"
)

// ProviderSet 是 s2s 服务的 provider 集合
var ProviderSet = wire.NewSet(
	NewPartnerOrderService,
	NewPartnerShareService,
	NewPartnerAuthService,
	NewPartnerAdminService,
	NewS2SBaseService,
)
