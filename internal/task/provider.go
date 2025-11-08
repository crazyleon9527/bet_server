package task

import "github.com/google/wire"

// ProviderSet 是 task 包的 provider 集合
var ProviderSet = wire.NewSet(NewScheduler)
