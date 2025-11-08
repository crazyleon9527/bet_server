package handler

import "github.com/google/wire"

// ProviderSet 是所有 handler 的 provider 集合
var ProviderSet = wire.NewSet(
	NewSystemHandler,
	NewTopicHandler,
	NewCategoryHandler,
	NewTopicFavoriteHandler,
	NewTransactionTypeHandler,
	NewTransactionHandler,
	NewOrderQueryHandler,
	NewUserShareHandler,
	NewPartnerAdminHandler,
	NewPartnerAuthHandler,
	NewPartnerOrderHandler,
	NewTradeQueryHandler,
	NewAdminHandler,
	NewPartnerShareHandler,
)
