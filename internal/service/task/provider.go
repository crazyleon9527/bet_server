package task

import "github.com/google/wire"

// ProviderSet 是 task 服务的 provider 集合
var ProviderSet = wire.NewSet(
	NewTopicJanitorService,
	NewReconciliationService,
	NewKlineJanitorService,
)
