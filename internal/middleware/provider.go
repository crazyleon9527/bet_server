package middleware

import "github.com/google/wire"

// ProviderSet 是 middleware 层的 provider 集合
var ProviderSet = wire.NewSet(NewMiddleware)
