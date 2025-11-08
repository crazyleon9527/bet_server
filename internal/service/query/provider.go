package query

import "github.com/google/wire"

// ProviderSet 是 query 服务的 provider 集合
var ProviderSet = wire.NewSet(
	NewOrderQueryService,
	NewTradeQueryService,
	NewTopicService,
	NewUserShareService,
	NewTransactionTypeService,
	NewCategoryService,
	NewFavoriteService,
)
