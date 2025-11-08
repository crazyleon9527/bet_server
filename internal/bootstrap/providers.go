package bootstrap

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/wire"
	"github.com/hashrace/bet-server/internal/config"
	"github.com/hashrace/bet-server/internal/router"
	"github.com/hashrace/bet-server/internal/trader/engine"
	"github.com/hashrace/bet-server/internal/trader/engine/locker"
	"github.com/hashrace/bet-server/pkg/jwt"
	"github.com/hashrace/bet-server/pkg/logger"
	"github.com/hashrace/bet-server/pkg/tx"
	influxdb2 "github.com/influxdata/influxdb-client-go/v2"
	"github.com/redis/go-redis/v9"
	"go.uber.org/zap"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
	"gorm.io/gorm/schema"
	"gorm.io/plugin/dbresolver"
)

// TxManagerSet 用于事务管理器
var TxManagerSet = wire.NewSet(
	tx.NewManager,
)

// ProviderSet 是所有依赖提供者的集合，供 wire 使用
var ProviderSet = wire.NewSet(
	ProvideConfig,
	ProvideLogger,
	ProvideMysql,
	ProvideRedis,
	ProvideInfluxDB,

	ProvideJWT,
	ProvideGinEngine,
	ProvideRouterConfig,
	ProvideEngine,
	locker.NewRedisLocker,
)

// ProvideConfig 提供应用配置
func ProvideConfig() *config.Config {
	return config.Get()
}

// ProvideLogger 提供日志记录器
func ProvideLogger(cfg *config.Config) (*zap.Logger, func(), error) {
	logOpts := &logger.Options{
		LogDir:       "./logs",
		InfoLogName:  "info",
		ErrorLogName: "error",
		LogLevel:     cfg.ServiceSettings.Environment,
		MaxAge:       7,
		RotationTime: 24,
		IsDev:        gin.Mode() == gin.DebugMode,
	}

	zapLogger, err := logger.New(logOpts)
	if err != nil {
		return nil, nil, fmt.Errorf("logger.New 失敗: %w", err)
	}

	cleanup := func() {
		_ = zapLogger.Sync()
	}
	return zapLogger, cleanup, nil
}

// ProvideMysql 提供 GORM 数据库实例，并配置读写分离
func ProvideMysql(cfg *config.Config, zapLogger *zap.Logger) (*gorm.DB, func(), error) {
	dbSettings := &cfg.DBSettings

	// 根据环境动态设置日志级别
	var gormLogLevel gormlogger.LogLevel

	// 开发环境使用 Info，生产环境使用 Warn
	if cfg.ServiceSettings.Environment == "debug" {
		gormLogLevel = gormlogger.Info
	} else {
		gormLogLevel = gormlogger.Warn
	}

	//  建立 GormLogger 示例
	customGormLogger := logger.NewGormLogger(
		zapLogger,
		gormLogLevel,
		200*time.Millisecond, // 慢查询阀值
	)

	//  使用客制化 Logger
	db, err := gorm.Open(mysql.Open(dbSettings.DataSource), &gorm.Config{
		Logger: customGormLogger,
		NamingStrategy: schema.NamingStrategy{
			SingularTable: true,
		},
	})

	if err != nil {
		return nil, nil, fmt.Errorf("连接主数据库失败: %w", err)
	}

	sqlDB, _ := db.DB()
	sqlDB.SetMaxIdleConns(int(dbSettings.MaxIdleConn))
	sqlDB.SetMaxOpenConns(int(dbSettings.MaxOpenConn))
	sqlDB.SetConnMaxLifetime(time.Hour)

	// 配置读写分离
	readReplicas := make([]gorm.Dialector, len(dbSettings.DataSourceReplicas))
	for i, dsn := range dbSettings.DataSourceReplicas {
		readReplicas[i] = mysql.Open(dsn)
	}

	resolver := dbresolver.Register(dbresolver.Config{
		Replicas: readReplicas,
		Policy:   dbresolver.RandomPolicy{},
	})
	if err := db.Use(resolver); err != nil {
		return nil, nil, fmt.Errorf("注册读写分离插件失败: %w", err)
	}

	cleanup := func() {
		if err := sqlDB.Close(); err != nil {
			logger.Error(context.Background(), "关闭 MySQL 连接失败", zap.Error(err))
		}
	}

	return db, cleanup, nil
}

// ProvideRedis 提供 Redis 客户端实例
func ProvideRedis(cfg *config.Config) (redis.Cmdable, func(), error) {
	rdbSettings := &cfg.RDBSettings
	rdb := redis.NewClient(&redis.Options{
		Addr:         rdbSettings.DataSource,
		Password:     rdbSettings.Password,
		DB:           int(rdbSettings.DB),
		PoolSize:     int(rdbSettings.PoolSize),
		MinIdleConns: int(rdbSettings.MinIdleConn),
	})

	if err := rdb.Ping(context.Background()).Err(); err != nil {
		return nil, nil, fmt.Errorf("连接 Redis 失败: %w", err)
	}

	cleanup := func() {
		if err := rdb.Close(); err != nil {
			logger.Error(context.Background(), "关闭 Redis 连接失败", zap.Error(err))
		}
	}
	return rdb, cleanup, nil
}

// ProvideJWT 提供 JWT 操作实例
func ProvideJWT(cfg *config.Config) *jwt.JWT {
	return jwt.NewJWT(cfg.ServiceSettings.JwtSecret)
}

// ProvideRouterConfig 提供路由配置
func ProvideRouterConfig(cfg *config.Config) *router.Config {
	return &router.Config{
		RateLimitRate:    1000,
		RateLimitBurst:   10,
		CorsAllowOrigins: []string{"*"},
		EnableSwagger:    true,
		EnablePprof:      true,
	}
}

// ProvideGinEngine 提供 Gin Web 引擎
func ProvideGinEngine(appRouter *router.Router) *gin.Engine {
	app := gin.Default()
	appRouter.Register(app)
	return app
}

// ProvideEngine 提供交易引擎单例。
func ProvideEngine(
	cfg *config.Config,
	client redis.Cmdable,
	locker locker.Locker,
	logger *zap.Logger,
) (*engine.Engine, error) {
	// 1. 从配置中获取订单簿模式
	mode := engine.OrderBookMode(cfg.ServiceSettings.OrderBookMode)
	if mode == "" {
		// 如果配置文件中没有指定，默认使用 redis
		mode = engine.OrderBookModeRedis
	}

	// 2. 创建引擎实例，并将具体的 orderBooker 实现注入
	e := engine.NewEngine(
		&engine.Config{
			OrderBookMode: mode,
			MinPrice:      0,
			MaxPrice:      1,
			PriceDecimal:  4,
		},
		client,
		locker,
		logger,
	)
	logger.Info("撮合引擎初始化成功",
		zap.String("mode", string(mode)))

	// 3. 确保所有从数据库恢复订单到内存的逻辑都已被删除
	return e, nil
}

// ProvideInfluxDB 提供 InfluxDB 客户端实例
func ProvideInfluxDB(cfg *config.Config, log *zap.Logger) (influxdb2.Client, func(), error) {
	influxSettings := &cfg.InfluxDBSettings

	// 如果配置中没有提供 URL，则直接跳过
	if influxSettings.URL == "" {
		log.Warn("InfluxDB URL 未配置, 将跳过初始化。")
		return nil, func() {}, nil
	}

	client := influxdb2.NewClient(influxSettings.URL, influxSettings.AuthToken)

	// 只有在不是云端 URL 的情况下才执行健康检查
	if !strings.Contains(influxSettings.URL, "influxdata.com") {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		health, err := client.Health(ctx)
		if err != nil || health.Status != "pass" {
			log.Error("InfluxDB (非云) 健康检查失败，服务将继续启动...", zap.Error(err))
			return nil, func() { client.Close() }, nil
		}
	}

	log.Info("成功连接到 InfluxDB", zap.String("url", influxSettings.URL))

	cleanup := func() {
		client.Close()
		log.Info("InfluxDB 连接已关闭")
	}

	return client, cleanup, nil
}

// MustLoadConfig 为了给其他命令使用，我们创建一个导出的加载函数
func MustLoadConfig(path string) {
	config.MustLoad(path)
}
