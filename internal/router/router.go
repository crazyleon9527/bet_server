package router

import (
	"context"

	"github.com/gin-gonic/gin"
	"github.com/gin-gonic/gin/binding"
	"github.com/go-playground/validator/v10"
	_ "github.com/hashrace/bet-server/docs"
	"github.com/hashrace/bet-server/internal/app/utils"
	"github.com/hashrace/bet-server/internal/middleware"
	"github.com/hashrace/bet-server/internal/router/route"
	"github.com/hashrace/bet-server/pkg/logger"
	swaggerFiles "github.com/swaggo/files"
	ginSwagger "github.com/swaggo/gin-swagger"
	"go.uber.org/zap"
	"golang.org/x/time/rate"
)

// Config 包含了初始化 Router 所需的所有配置
type Config struct {
	RateLimitRate    rate.Limit // 限流器：每秒生成的令牌数
	RateLimitBurst   uint64     // 限流器：令牌桶的容量
	CorsAllowOrigins []string   // CORS：允许的跨域来源列表
	EnableSwagger    bool       // 是否开启swagger
	EnablePprof      bool       // 是否开启pprof
}

// Router 结构体，用于管理路由和依赖
type Router struct {
	cfg        *Config
	handlers   *Handlers
	logger     *zap.Logger
	middleware *middleware.Middleware
}

// NewRouter 创建一个新的 Router 实例
// 现在它只接收两个参数：配置和包含所有依赖的容器
func NewRouter(cfg *Config, handlers *Handlers, logger *zap.Logger, mw *middleware.Middleware) *Router {
	return &Router{
		cfg:        cfg,
		handlers:   handlers,
		logger:     logger,
		middleware: mw,
	}
}

// Register 将所有路由和中间件注册到 Gin 引擎
func (r *Router) Register(app *gin.Engine) {

	// 注册自定义验证器和翻译
	r.registerValidator()

	// 注册全局中间件
	r.registerGlobalMiddlewares(app)

	// 注册非核心业务的路由，如文档和性能监控
	r.registerExtraRoutes(app)

	// 注册 API 业务路由
	r.registerAPIRoutes(app)
}

// registerValidator 负责注册自定义的参数验证器
func (r *Router) registerValidator() {
	if v, ok := binding.Validator.Engine().(*validator.Validate); ok {

		//在这里可以注册自定义的验证规则和翻译
		if err := utils.RegisterTranslations(v); err != nil {
			ctx := context.Background()
			logger.Error(ctx, "注册自定义验证器翻译失败: %s", zap.Error(err))
		}
	}
}

// registerGlobalMiddlewares 注册所有全局中间件
func (r *Router) registerGlobalMiddlewares(app *gin.Engine) {

	// 1. Recover: 捕获所有后续的 panic。
	app.Use(middleware.LoggerMiddleware(r.logger))
	app.Use(middleware.RecoverMiddleware())

	// 2. CORS: 处理跨域请求。
	app.Use(middleware.CORSMiddleware(r.cfg.CorsAllowOrigins))

	// 3. Trace: 为请求注入 trace_id 并开始计时。
	app.Use(middleware.TraceMiddleware())

	// 4. RateLimit: 在执行业务逻辑前进行速率限制。
	app.Use(middleware.RateLimitMiddleware(r.cfg.RateLimitRate, r.cfg.RateLimitBurst))

	// 5. RequestBody: 安全地读取和解析请求体。
	app.Use(middleware.RequestBodyMiddleware())
}

// registerExtraRoutes 注册非核心业务的路由，如文档和性能监控
func (r *Router) registerExtraRoutes(app *gin.Engine) {

	// --- 注册 Swagger API 文档路由 ---
	app.GET("/swagger/*any", ginSwagger.WrapHandler(swaggerFiles.Handler))

	// --- 注册 pprof 性能监控路由 ---
	// 只在开发或测试模式下开启，以防在生产环境暴露敏感信息
	if gin.Mode() != gin.ReleaseMode {
		route.RegisterPprofRoutes(app)
	}
}

// registerAPIRoutes 注册所有业务相关的 API 路由
func (r *Router) registerAPIRoutes(app *gin.Engine) {

	rootGroup := app.Group("/")
	route.RegisterSystemRoutes(rootGroup, r.handlers.SystemHandler)

	apiGroup := app.Group("/api")
	route.RegisterTopicRoutes(apiGroup, r.handlers.TopicHandler, r.middleware)
	route.RegisterCategoryRoutes(apiGroup, r.handlers.CategoryHandler)
	route.RegisterFavoriteRoutes(apiGroup, r.handlers.FavoriteHandler, r.middleware)
	route.RegisterTransactionTypeRoutes(apiGroup, r.handlers.TransactionTypeHandler)
	route.RegisterTransactionRoutes(apiGroup, r.handlers.TransactionHandler, r.middleware)
	route.RegisterOrderQueryRoutes(apiGroup, r.handlers.OrderQueryHandler, r.middleware)
	route.RegisterUserShareRoutes(apiGroup, r.handlers.UserShareHandler, r.middleware)
	route.RegisterAdminRoutes(apiGroup, r.handlers.PartnerAdminHandler, r.handlers.AdminHandler)
	route.RegisterPartnerOrderRoutes(apiGroup, r.handlers.PartnerAuthHandler, r.handlers.PartnerOrderHandler, r.handlers.PartnerShareHandler)
	route.RegisterTradeQueryRoutes(apiGroup, r.handlers.TradeQueryHandler, r.middleware)
}
