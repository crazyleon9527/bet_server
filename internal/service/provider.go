package service

import (
	"github.com/google/wire"
	"github.com/hashrace/bet-server/internal/service/cmdutil"
	"github.com/hashrace/bet-server/internal/service/core"
	"github.com/hashrace/bet-server/internal/service/processor"
	"github.com/hashrace/bet-server/internal/service/query"
	"github.com/hashrace/bet-server/internal/service/queue"
	"github.com/hashrace/bet-server/internal/service/s2s"
	"github.com/hashrace/bet-server/internal/service/task"
)

// ProviderSet 聚合了 service 层所有子包的 provider 集合
var ProviderSet = wire.NewSet(
	core.ProviderSet,
	s2s.ProviderSet,
	query.ProviderSet,
	queue.ProviderSet,
	processor.ProviderSet,
	task.ProviderSet,
	cmdutil.ProviderSet,
)
