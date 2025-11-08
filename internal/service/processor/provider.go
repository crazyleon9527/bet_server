package processor

import "github.com/google/wire"

// ProviderSet 是 processor 服务的 provider 集合
var ProviderSet = wire.NewSet(
	NewOrderSettlementProcessorService,
	NewOrderSettlementPendingProcessorService,
	NewOrderArchiveProcessorService,
)
