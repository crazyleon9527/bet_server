package queue

import "github.com/google/wire"

// ProviderSet 是 queue 服务的 provider 集合
var ProviderSet = wire.NewSet(
	NewOrderSettlementPendingQueueService,
	NewOrderArchiveQueueService,
	NewPartnerCallbackService,
)
