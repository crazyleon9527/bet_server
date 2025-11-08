package core

import "github.com/google/wire"

// ProviderSet 是 core 服务的 provider 集合
var ProviderSet = wire.NewSet(
	NewUserService,
	NewOrderService,
	NewOrderExecutionService,
	NewTransactionService,
	NewUserShareActionService,
	NewUserShareMergeService,
	NewUserShareLedgerService,
	NewPartnerConfigService,
)
