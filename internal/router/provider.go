package router

import (
	"github.com/google/wire"
	"github.com/hashrace/bet-server/internal/handler"
)

// Handlers 是所有 API 处理器（API Handlers）的依赖容器。
// 这样可以避免向 NewRouter 传递大量的参数。
type Handlers struct {
	SystemHandler          *handler.SystemHandler
	TopicHandler           *handler.TopicHandler
	CategoryHandler        *handler.CategoryHandler
	FavoriteHandler        *handler.TopicFavoriteHandler
	TransactionTypeHandler *handler.TransactionTypeHandler
	TransactionHandler     *handler.TransactionHandler
	OrderQueryHandler      *handler.OrderQueryHandler
	UserShareHandler       *handler.UserShareHandler
	PartnerAdminHandler    *handler.PartnerAdminHandler
	PartnerOrderHandler    *handler.PartnerOrderHandler
	PartnerAuthHandler     *handler.PartnerAuthHandler
	TradeQueryHandler      *handler.TradeQueryHandler
	AdminHandler           *handler.AdminHandler
	PartnerShareHandler    *handler.PartnerShareHandler
}

// NewHandlers 是 Handlers 容器的构造函数
func NewHandlers(
	systemHandler *handler.SystemHandler,
	topicHandler *handler.TopicHandler,
	categoryHandler *handler.CategoryHandler,
	favoriteHandler *handler.TopicFavoriteHandler,
	transactionTypeHandler *handler.TransactionTypeHandler,
	transactionHandler *handler.TransactionHandler,
	orderQueryHandler *handler.OrderQueryHandler,
	userShareHandler *handler.UserShareHandler,
	partnerAdminHandler *handler.PartnerAdminHandler,
	partnerOrderHandler *handler.PartnerOrderHandler,
	partnerAuthHandler *handler.PartnerAuthHandler,
	tradeQueryHandler *handler.TradeQueryHandler,
	adminHandler *handler.AdminHandler,
	partnerShareHandler *handler.PartnerShareHandler,
) *Handlers {
	return &Handlers{
		SystemHandler:          systemHandler,
		TopicHandler:           topicHandler,
		CategoryHandler:        categoryHandler,
		FavoriteHandler:        favoriteHandler,
		TransactionTypeHandler: transactionTypeHandler,
		TransactionHandler:     transactionHandler,
		OrderQueryHandler:      orderQueryHandler,
		UserShareHandler:       userShareHandler,
		PartnerAdminHandler:    partnerAdminHandler,
		PartnerOrderHandler:    partnerOrderHandler,
		PartnerAuthHandler:     partnerAuthHandler,
		TradeQueryHandler:      tradeQueryHandler,
		AdminHandler:           adminHandler,
		PartnerShareHandler:    partnerShareHandler,
	}
}

// ProviderSet 是 router 层的 provider 集合
var ProviderSet = wire.NewSet(NewHandlers, NewRouter)
