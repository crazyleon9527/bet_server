package dao

import (
	"github.com/google/wire"
	"github.com/hashrace/bet-server/internal/config"
)

// ProviderSet 是所有 dao repository 的 provider 集合
// wire.Bind 将具体实现绑定到接口
var ProviderSet = wire.NewSet(
	NewPartnerRepository,
	NewPartnerAPIKeyRepository,
	NewPartnerAccountRepository,
	NewUserRepository,
	NewTopicRepository,
	NewTopicOptionRepository,
	NewTopicCategoryRepository,
	NewUserTopicFavoriteRepository,
	NewTransactionTypeRepository,
	NewTransactionRepository,
	NewOrderRepository,
	NewOrderHistoryRepository,
	NewUserShareRepository,
	NewPartnerConfigRepository,
	NewTradeRepository,
	NewShareEventRepository,
	NewUserShareLedgerRepository,
	NewTopicTemplateRepository,
	NewTopicOptionKlineRepository,
	NewTopicOptionKlineCacheRepository,
	NewTopicOptionKlineInfluxRepository,
	NewTradeInfluxRepository,
	NewPartnerCachedRepository,

	ProvideInfluxOrg,
	ProvideInfluxBucket,
)

// ProvideInfluxOrg 为 InfluxDBOrg 类型提供注入
func ProvideInfluxOrg(cfg *config.Config) InfluxDBOrg {
	return InfluxDBOrg(cfg.InfluxDBSettings.Org)
}

// ProvideInfluxBucket 为 InfluxDBBucket 类型提供注入
func ProvideInfluxBucket(cfg *config.Config) InfluxDBBucket {
	return InfluxDBBucket(cfg.InfluxDBSettings.Bucket)
}
