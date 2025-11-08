//go:build wireinject
// +build wireinject

package bootstrap

import (
	"github.com/google/wire"
	"github.com/hashrace/bet-server/internal/cache"
	"github.com/hashrace/bet-server/internal/dao"
	"github.com/hashrace/bet-server/internal/handler"
	"github.com/hashrace/bet-server/internal/middleware"
	"github.com/hashrace/bet-server/internal/router"
	"github.com/hashrace/bet-server/internal/service"
	"github.com/hashrace/bet-server/internal/task"
	"github.com/hashrace/bet-server/pkg/email"
	"github.com/hashrace/bet-server/pkg/sms"
)

// BuildInjector 是 wire 的入口
func BuildInjector() (*Injector, func(), error) {
	// wire.Build 告诉 wire 如何构建一个 Injector 实例
	wire.Build(
		ProviderSet,
		dao.ProviderSet,
		service.ProviderSet,
		handler.ProviderSet,
		router.ProviderSet,
		middleware.ProviderSet,
		email.ProviderSet,
		sms.ProviderSet,
		task.ProviderSet,
		cache.ProviderSet,
		TxManagerSet,
		InjectorSet,
	)
	return new(Injector), nil, nil
}
