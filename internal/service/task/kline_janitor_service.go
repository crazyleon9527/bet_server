package task

import (
	"context"
	"github.com/redis/go-redis/v9"
	"strconv"
	"time"

	"github.com/hashrace/bet-server/internal/dao"
	"github.com/hashrace/bet-server/internal/model/entity"
	"github.com/shopspring/decimal"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

// SupportedKlinePeriods 定义支持的K线周期
var SupportedKlinePeriods = map[string]int{
	"1m":  60,
	"5m":  300,
	"15m": 900,
	"1h":  3600,
	"2h":  7200,
	"4h":  14400,
	"6h":  21600,
	"1d":  86400,
}

// KlineJanitorService 定义了K线数据聚合服务的接口
type KlineJanitorService interface {
	// AggregateKLines 聚合所有周期的K线数据
	AggregateKLines(ctx context.Context)
}

// klineJanitorService 是 KlineJanitorService 的实现
type klineJanitorService struct {
	logger    *zap.Logger
	db        *gorm.DB
	klineRepo dao.TopicOptionKlineInfluxRepository
	redis     redis.Cmdable
}

// NewKlineJanitorService 创建一个新的 KlineJanitorService 实例
func NewKlineJanitorService(
	logger *zap.Logger,
	db *gorm.DB,
	influxRepo dao.TopicOptionKlineInfluxRepository,
	redis redis.Cmdable) KlineJanitorService {
	return &klineJanitorService{
		logger:    logger,
		db:        db,
		klineRepo: influxRepo,
		redis:     redis,
	}
}

// klineAggregationResult 用于接收从数据库原始查询中聚合的结果
type klineAggregationResult struct {
	TopicID       uint64          `gorm:"column:topic_id"`
	TopicOptionID uint64          `gorm:"column:topic_option_id"`
	Open          decimal.Decimal `gorm:"column:open"`
	High          decimal.Decimal `gorm:"column:high"`
	Low           decimal.Decimal `gorm:"column:low"`
	Close         decimal.Decimal `gorm:"column:close"`
	Volume        decimal.Decimal `gorm:"column:volume"`
	Turnover      decimal.Decimal `gorm:"column:turnover"`
	TradeCount    uint            `gorm:"column:trade_count"`
	Vwap          decimal.Decimal `gorm:"column:vwap"`
	StartTime     time.Time       `gorm:"column:start_time"`
}

// aggregationStep 定义了分层聚合中的一个步骤
type aggregationStep struct {
	TargetPeriod string // 目标周期，例如 "5m"
	SourcePeriod string // 源周期，例如 "1m"
	Seconds      int    // 目标周期的秒数
}

// aggregationHierarchy 定义了完整的聚合依赖链
var aggregationHierarchy = []aggregationStep{
	{TargetPeriod: "1m", SourcePeriod: "trades", Seconds: 60},
	{TargetPeriod: "5m", SourcePeriod: "1m", Seconds: 300},
	{TargetPeriod: "15m", SourcePeriod: "5m", Seconds: 900},
	{TargetPeriod: "1h", SourcePeriod: "15m", Seconds: 3600},
	{TargetPeriod: "2h", SourcePeriod: "1h", Seconds: 7200},
	{TargetPeriod: "4h", SourcePeriod: "2h", Seconds: 14400},
	{TargetPeriod: "6h", SourcePeriod: "4h", Seconds: 21600},
	{TargetPeriod: "1d", SourcePeriod: "6h", Seconds: 86400},
}

const (
	klineLastProcessedKey = "kline:last_processed_ts"
	// 首次运行时，默认向前追溯的时间
	klineDefaultLookBack = 15 * time.Minute
)

//// AggregateKLines 按预设的层级顺序，执行K线聚合
//func (s *klineJanitorService) AggregateKLines(ctx context.Context) {
//	s.logger.Info("K-line hierarchical aggregation task started")
//
//	if s.klineRepo == nil {
//		s.logger.Warn("KlineJanitorService 的依赖 (InfluxDB) 未初始化，跳过本次K线聚合任务")
//		return
//	}
//
//	// 从Redis获取所有周期的上次处理时间戳，只需一次IO
//	lastTimestamps, err := s.redis.HGetAll(ctx, klineLastProcessedKey).Result()
//	if err != nil && err != redis.Nil {
//		s.logger.Error("Failed to get last processed timestamps from Redis", zap.Error(err))
//		return
//	}
//
//	// 按照预定义的层级顺序依次执行聚合
//	for _, step := range aggregationHierarchy {
//		log := s.logger.With(zap.String("targetPeriod", step.TargetPeriod), zap.String("sourcePeriod", step.SourcePeriod))
//
//		// 1. 确定本次聚合的起始时间 'since'
//		var since time.Time
//		lastTsStr, ok := lastTimestamps[step.TargetPeriod]
//		if ok {
//			lastTs, _ := strconv.ParseInt(lastTsStr, 10, 64)
//			since = time.Unix(lastTs, 0)
//		} else {
//			since = time.Now().Add(-klineDefaultLookBack)
//		}
//
//		// 2. 根据源类型，调用不同的聚合方法
//		var results []*entity.TopicOptionKline
//		var aggErr error
//		if step.SourcePeriod == "trades" {
//			// 基础层聚合仍然从 MySQL 的 trades 表获取数据
//			results, aggErr = s.aggregateTradesForPeriod(ctx, since, step.TargetPeriod, step.Seconds)
//		} else {
//			// 关键修正：分层聚合现在调用 InfluxDB 的新方法
//			targetDuration := time.Duration(step.Seconds) * time.Second
//			results, aggErr = s.klineRepo.AggregateFromLowerPeriod(ctx, since, step.SourcePeriod, step.TargetPeriod, targetDuration)
//		}
//
//		if aggErr != nil {
//			log.Error("Failed to aggregate K-line data for period", zap.Error(aggErr))
//			continue // 当前周期失败，继续处理下一个周期
//		}
//
//		if len(results) == 0 {
//			log.Info("No new data to aggregate for period")
//			continue
//		}
//
//		// 3. 批量写入数据库
//		if err := s.klineRepo.WriteBatch(ctx, results); err != nil {
//			log.Error("Failed to batch write K-line data to InfluxDB, timestamp will not be updated", zap.Error(err))
//			continue
//		}
//
//		// 4. 数据库写入成功后，更新该周期的Redis时间戳
//		latestStartTime := results[0].StartTime
//		for _, r := range results {
//			if r.StartTime.After(latestStartTime) {
//				latestStartTime = r.StartTime
//			}
//		}
//		newTimestamp := strconv.FormatInt(latestStartTime.Unix(), 10)
//		if err := s.redis.HSet(ctx, klineLastProcessedKey, step.TargetPeriod, newTimestamp).Err(); err != nil {
//			log.Error("CRITICAL: K-line data was written, but failed to update last processed timestamp in Redis", zap.Error(err))
//		} else {
//			log.Info("Successfully aggregated and updated timestamp", zap.String("newTimestamp", newTimestamp), zap.Int("count", len(results)))
//		}
//	}
//
//	s.logger.Info("K-line hierarchical aggregation task finished")
//}
//
//// aggregateTradesForPeriod 从原始交易记录聚合K线 (基础层)
//func (s *klineJanitorService) aggregateTradesForPeriod(ctx context.Context, since time.Time, period string, seconds int) ([]*entity.TopicOptionKline, error) {
//	var rawResults []*klineAggregationResult
//
//	sql := `
//        WITH trades_with_window AS (
//            SELECT
//                t.id, o.topic_id, t.option_id AS topic_option_id, t.price, t.quantity, t.created_at,
//                FROM_UNIXTIME(FLOOR(UNIX_TIMESTAMP(t.created_at) / ?) * ?) AS start_time
//            FROM trades t JOIN topic_options o ON t.option_id = o.id
//            WHERE t.created_at >= ?
//        ),
//        trades_with_ohlc_values AS (
//            SELECT
//                *,
//                FIRST_VALUE(price) OVER (PARTITION BY topic_option_id, start_time ORDER BY created_at ASC, id ASC) AS open_price,
//                LAST_VALUE(price) OVER (PARTITION BY topic_option_id, start_time ORDER BY created_at ASC, id ASC RANGE BETWEEN UNBOUNDED PRECEDING AND UNBOUNDED FOLLOWING) AS close_price
//            FROM trades_with_window
//        )
//        SELECT
//            topic_id, topic_option_id, MIN(open_price) AS open, MAX(price) AS high, MIN(price) AS low, MAX(close_price) AS close,
//            SUM(quantity) AS volume, SUM(price * quantity) AS turnover, COUNT(id) AS trade_count,
//            IF(SUM(quantity) = 0, 0, SUM(price * quantity) / SUM(quantity)) AS vwap,
//            start_time
//        FROM trades_with_ohlc_values
//        GROUP BY topic_id, topic_option_id, start_time;
//    `
//	err := s.db.WithContext(ctx).Raw(sql, seconds, seconds, since).Scan(&rawResults).Error
//	if err != nil {
//		return nil, fmt.Errorf("执行K线聚合SQL(from trades)失败: %w", err)
//	}
//
//	kLines := make([]*entity.TopicOptionKline, 0, len(rawResults))
//	for _, res := range rawResults {
//		kLines = append(kLines, &entity.TopicOptionKline{
//			TopicID: res.TopicID, TopicOptionID: res.TopicOptionID, Period: period,
//			Open: res.Open, High: res.High, Low: res.Low, Close: res.Close,
//			Volume: res.Volume, Turnover: res.Turnover, TradeCount: res.TradeCount,
//			Vwap: res.Vwap, StartTime: res.StartTime,
//		})
//	}
//	return kLines, nil
//}
//
//// aggregateKLinesFromPeriod 从一个小周期的K线聚合出一个大周期的K线 (分层)
//func (s *klineJanitorService) aggregateKLinesFromPeriod(ctx context.Context, since time.Time, sourcePeriod string, targetPeriod string, targetSeconds int) ([]*entity.TopicOptionKline, error) {
//	var rawResults []*klineAggregationResult
//
//	sql := `
//		WITH klines_with_window AS (
//			SELECT *, FROM_UNIXTIME(FLOOR(UNIX_TIMESTAMP(start_time) / ?) * ?) AS new_start_time
//			FROM topic_option_klines
//			WHERE period = ? AND start_time >= ?
//		),
//		klines_with_ohlc_values AS (
//			SELECT
//				*,
//				FIRST_VALUE(open) OVER (PARTITION BY topic_option_id, new_start_time ORDER BY start_time ASC) AS open_price,
//				LAST_VALUE(close) OVER (PARTITION BY topic_option_id, new_start_time ORDER BY start_time ASC RANGE BETWEEN UNBOUNDED PRECEDING AND UNBOUNDED FOLLOWING) AS close_price
//			FROM klines_with_window
//		)
//		SELECT
//			topic_id, topic_option_id, MIN(open_price) AS open, MAX(high) AS high, MIN(low) AS low,
//			MAX(close_price) AS close, SUM(volume) AS volume, SUM(turnover) AS turnover,
//			SUM(trade_count) AS trade_count, IF(SUM(volume) = 0, 0, SUM(turnover) / SUM(volume)) AS vwap,
//			new_start_time AS start_time
//		FROM klines_with_ohlc_values
//		GROUP BY topic_id, topic_option_id, start_time;
//	`
//	err := s.db.WithContext(ctx).Raw(sql, targetSeconds, targetSeconds, sourcePeriod, since).Scan(&rawResults).Error
//	if err != nil {
//		return nil, fmt.Errorf("执行K线聚合SQL(from %s)失败: %w", sourcePeriod, err)
//	}
//
//	kLines := make([]*entity.TopicOptionKline, 0, len(rawResults))
//	for _, res := range rawResults {
//		kLines = append(kLines, &entity.TopicOptionKline{
//			TopicID: res.TopicID, TopicOptionID: res.TopicOptionID, Period: targetPeriod,
//			Open: res.Open, High: res.High, Low: res.Low, Close: res.Close,
//			Volume: res.Volume, Turnover: res.Turnover, TradeCount: res.TradeCount,
//			Vwap: res.Vwap, StartTime: res.StartTime,
//		})
//	}
//	return kLines, nil
//}

// AggregateKLines 按预设的层级顺序，执行K线聚合
func (s *klineJanitorService) AggregateKLines(ctx context.Context) {
	s.logger.Info("K-line hierarchical aggregation task started")

	if s.klineRepo == nil {
		s.logger.Warn("KlineJanitorService 的依赖 (InfluxDB) 未初始化，跳过本次K线聚合任务")
		return
	}

	// 从Redis获取 lastTimestamps
	lastTimestamps, err := s.redis.HGetAll(ctx, klineLastProcessedKey).Result()
	if err != nil && err != redis.Nil {
		s.logger.Error("Failed to get last processed timestamps from Redis", zap.Error(err))
		return
	}

	// 按照预定义的层级顺序依次执行聚合
	for _, step := range aggregationHierarchy {
		log := s.logger.With(zap.String("targetPeriod", step.TargetPeriod), zap.String("sourcePeriod", step.SourcePeriod))

		// 1. 确定本次聚合的起始时间 'since'
		var since time.Time
		lastTsStr, ok := lastTimestamps[step.TargetPeriod]
		if ok {
			lastTs, _ := strconv.ParseInt(lastTsStr, 10, 64)
			since = time.Unix(lastTs, 0)
		} else {
			since = time.Now().Add(-klineDefaultLookBack)
		}

		// 2. 根据源类型，调用不同的 InfluxDB 聚合方法
		var results []*entity.TopicOptionKline
		var aggErr error
		targetDuration := time.Duration(step.Seconds) * time.Second

		if step.SourcePeriod == "trades" {
			// 基础层聚合现在调用 InfluxDB 的新方法
			results, aggErr = s.klineRepo.AggregateFromTrades(ctx, since, step.TargetPeriod, targetDuration)
		} else {
			// 分层聚合调用 InfluxDB 的方法
			results, aggErr = s.klineRepo.AggregateFromLowerPeriod(ctx, since, step.SourcePeriod, step.TargetPeriod, targetDuration)
		}

		if aggErr != nil {
			log.Error("Failed to aggregate K-line data for period", zap.Error(aggErr))
			continue // 当前周期失败，继续处理下一个周期
		}

		if len(results) == 0 {
			log.Info("No new data to aggregate for period")
			continue
		}

		// 3. 批量写入数据库 (InfluxDB)
		if err := s.klineRepo.WriteBatch(ctx, results); err != nil {
			log.Error("Failed to batch write K-line data to InfluxDB, timestamp will not be updated", zap.Error(err))
			continue
		}

		// 4. 更新时间戳
		latestStartTime := results[0].StartTime
		for _, r := range results {
			if r.StartTime.After(latestStartTime) {
				latestStartTime = r.StartTime
			}
		}
		// 写入成功，更新时间戳
		newTimestamp := strconv.FormatInt(latestStartTime.Unix(), 10)
		if err := s.redis.HSet(ctx, klineLastProcessedKey, step.TargetPeriod, newTimestamp).Err(); err != nil {
			log.Error("CRITICAL: K-line data was written, but failed to update last processed timestamp in Redis", zap.Error(err))
		} else {
			log.Info("Successfully aggregated and updated timestamp", zap.String("newTimestamp", newTimestamp), zap.Int("count", len(results)))
		}
	}

	s.logger.Info("K-line hierarchical aggregation task finished")
}
