package dao

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/hashrace/bet-server/internal/model/entity"
	influxdb2 "github.com/influxdata/influxdb-client-go/v2"
	"github.com/influxdata/influxdb-client-go/v2/api"
	"github.com/influxdata/influxdb-client-go/v2/api/write"
	"github.com/shopspring/decimal"
)

// TopicOptionKlineInfluxRepository 定义了 K 线在 InfluxDB 中的仓库接口
type TopicOptionKlineInfluxRepository interface {
	WriteBatch(ctx context.Context, klines []*entity.TopicOptionKline) error
	Query(ctx context.Context, topicOptionIDs []uint64, period string, startTime, endTime *time.Time, limit int) ([]*entity.TopicOptionKline, error)
	// AggregateFromLowerPeriod 从低周期聚合K线数据
	AggregateFromLowerPeriod(ctx context.Context, since time.Time, sourcePeriod, targetPeriod string, targetDuration time.Duration) ([]*entity.TopicOptionKline, error)
	// AggregateFromTrades 从 "trades" measurement 聚合 K 线数据
	AggregateFromTrades(ctx context.Context, since time.Time, targetPeriod string, targetDuration time.Duration) ([]*entity.TopicOptionKline, error)
}

// topicOptionKlineInfluxRepository 是接口的实现
type topicOptionKlineInfluxRepository struct {
	client   influxdb2.Client
	writeAPI api.WriteAPIBlocking
	org      string
	bucket   string
}

type InfluxDBOrg string
type InfluxDBBucket string

// NewTopicOptionKlineInfluxRepository 的构造函数
func NewTopicOptionKlineInfluxRepository(client influxdb2.Client, org InfluxDBOrg, bucket InfluxDBBucket) TopicOptionKlineInfluxRepository {
	if client == nil {
		return nil
	}

	// 只有在 client 有效时，才创建实例
	return &topicOptionKlineInfluxRepository{
		client:   client,
		writeAPI: client.WriteAPIBlocking(string(org), string(bucket)),
		org:      string(org),
		bucket:   string(bucket),
	}
}

// WriteBatch 批量将 K 线数据点写入 InfluxDB
func (r *topicOptionKlineInfluxRepository) WriteBatch(ctx context.Context, klines []*entity.TopicOptionKline) error {
	if len(klines) == 0 {
		return nil
	}

	points := make([]*write.Point, len(klines))
	for i, kline := range klines {
		points[i] = influxdb2.NewPoint(
			"kline", // Measurement
			map[string]string{ // Tags (索引)
				"topic_id":        strconv.FormatUint(kline.TopicID, 10),
				"topic_option_id": strconv.FormatUint(kline.TopicOptionID, 10),
				"period":          kline.Period,
			},
			map[string]interface{}{ // Fields (数据)
				"open":        kline.Open.InexactFloat64(),
				"high":        kline.High.InexactFloat64(),
				"low":         kline.Low.InexactFloat64(),
				"close":       kline.Close.InexactFloat64(),
				"volume":      kline.Volume.InexactFloat64(),
				"turnover":    kline.Turnover.InexactFloat64(),
				"trade_count": int64(kline.TradeCount),
				"vwap":        kline.Vwap.InexactFloat64(),
			},
			kline.StartTime, // Timestamp
		)
	}

	return r.writeAPI.WritePoint(ctx, points...)
}

// Query 从 InfluxDB 查询 K 线数据
func (r *topicOptionKlineInfluxRepository) Query(ctx context.Context, topicOptionIDs []uint64, period string, startTime, endTime *time.Time, limit int) ([]*entity.TopicOptionKline, error) {
	if len(topicOptionIDs) == 0 {
		return []*entity.TopicOptionKline{}, nil
	}

	var fluxQueryBuilder strings.Builder
	bucket := r.bucket

	// 1. 定义时间范围参数
	// 默认值为 Flux 的特殊字面量，不需要引号或函数包裹
	rangeStartArg := "0"
	if startTime != nil {
		// 如果是标准时间，则格式化并用 time() 函数包裹
		rangeStartArg = fmt.Sprintf(`time(v: "%s")`, startTime.UTC().Format(time.RFC3339))
	}

	rangeStopArg := "now()"
	if endTime != nil {
		rangeStopArg = fmt.Sprintf(`time(v: "%s")`, endTime.UTC().Format(time.RFC3339))
	}

	// 2. 构建 Flux 查询语句  使用处理后的参数，不再添加额外的引号
	fluxQueryBuilder.WriteString(fmt.Sprintf(`from(bucket: "%s") |> range(start: %s, stop: %s)`, bucket, rangeStartArg, rangeStopArg))

	fluxQueryBuilder.WriteString(fmt.Sprintf(` |> filter(fn: (r) => r._measurement == "kline")`))
	fluxQueryBuilder.WriteString(fmt.Sprintf(` |> filter(fn: (r) => r.period == "%s")`, period))

	optionIDFilters := make([]string, len(topicOptionIDs))
	for i, id := range topicOptionIDs {
		optionIDFilters[i] = fmt.Sprintf(`r.topic_option_id == "%d"`, id)
	}
	fluxQueryBuilder.WriteString(fmt.Sprintf(` |> filter(fn: (r) => %s)`, strings.Join(optionIDFilters, " or ")))

	fluxQueryBuilder.WriteString(` |> sort(columns: ["_time"], desc: false)`)
	if limit > 0 {
		fluxQueryBuilder.WriteString(fmt.Sprintf(` |> limit(n:%d)`, limit))
	}

	fluxQueryBuilder.WriteString(` |> pivot(rowKey:["_time"], columnKey: ["_field"], valueColumn: "_value")`)

	// 3. 执行查询
	queryAPI := r.client.QueryAPI(r.org)
	result, err := queryAPI.Query(ctx, fluxQueryBuilder.String())
	if err != nil {
		return nil, fmt.Errorf("influxdb query failed: %w", err)
	}

	// 4. 解析查询结果
	var klines []*entity.TopicOptionKline
	for result.Next() {
		record := result.Record()
		kline := entity.TopicOptionKline{
			StartTime: record.Time(),
			Period:    record.ValueByKey("period").(string),
		}

		// 安全地解析每个字段
		if val, ok := record.ValueByKey("topic_id").(string); ok {
			kline.TopicID, _ = strconv.ParseUint(val, 10, 64)
		}
		if val, ok := record.ValueByKey("topic_option_id").(string); ok {
			kline.TopicOptionID, _ = strconv.ParseUint(val, 10, 64)
		}
		if val, ok := record.ValueByKey("open").(float64); ok {
			kline.Open = decimal.NewFromFloat(val)
		}
		if val, ok := record.ValueByKey("high").(float64); ok {
			kline.High = decimal.NewFromFloat(val)
		}
		if val, ok := record.ValueByKey("low").(float64); ok {
			kline.Low = decimal.NewFromFloat(val)
		}
		if val, ok := record.ValueByKey("close").(float64); ok {
			kline.Close = decimal.NewFromFloat(val)
		}
		if val, ok := record.ValueByKey("volume").(float64); ok {
			kline.Volume = decimal.NewFromFloat(val)
		}
		if val, ok := record.ValueByKey("turnover").(float64); ok {
			kline.Turnover = decimal.NewFromFloat(val)
		}
		if val, ok := record.ValueByKey("trade_count").(int64); ok {
			kline.TradeCount = uint(val)
		}
		if val, ok := record.ValueByKey("vwap").(float64); ok {
			kline.Vwap = decimal.NewFromFloat(val)
		}

		klines = append(klines, &kline)
	}

	if result.Err() != nil {
		return nil, result.Err()
	}

	return klines, nil
}

// AggregateFromTrades 使用 Flux 从 "trades" measurement 聚合数据
func (r *topicOptionKlineInfluxRepository) AggregateFromTrades(ctx context.Context, since time.Time, targetPeriod string, targetDuration time.Duration) ([]*entity.TopicOptionKline, error) {
	var fluxQueryBuilder strings.Builder

	fluxQuery := `
base = from(bucket: "%s")
    |> range(start: %s)
    |> filter(fn: (r) => r._measurement == "trades")

// 分别对每个指标应用正确的聚合函数
opens = base
    |> filter(fn: (r) => r._field == "price")
    |> aggregateWindow(every: %s, fn: first, createEmpty: false)

highs = base
    |> filter(fn: (r) => r._field == "price")
    |> aggregateWindow(every: %s, fn: max, createEmpty: false)

lows = base
    |> filter(fn: (r) => r._field == "price")
    |> aggregateWindow(every: %s, fn: min, createEmpty: false)

closes = base
    |> filter(fn: (r) => r._field == "price")
    |> aggregateWindow(every: %s, fn: last, createEmpty: false)

volumes = base
    |> filter(fn: (r) => r._field == "quantity") // [修改]
    |> aggregateWindow(every: %s, fn: sum, createEmpty: false)

turnovers = base
    |> filter(fn: (r) => r._field == "turnover") // 
    |> aggregateWindow(every: %s, fn: sum, createEmpty: false)

trade_counts = base
    |> filter(fn: (r) => r._field == "price") // 使用 "price" (或 "quantity") 来计数
    |> aggregateWindow(every: %s, fn: count, createEmpty: false) //  使用 count

// 将所有聚合结果合并
union(tables: [opens, highs, lows, closes, volumes, turnovers, trade_counts])
    |> pivot(rowKey:["_time", "topic_id", "topic_option_id"], columnKey: ["_field"], valueColumn: "_value")
    |> map(fn: (r) => ({
        r with
        vwap: if exists r.volume and r.volume > 0.0 then r.turnover / r.volume else 0.0,
        period: "%s" // 将 period 字段更新为目标周期
    }))
`

	fluxQueryBuilder.WriteString(fmt.Sprintf(fluxQuery,
		r.bucket,
		since.UTC().Format(time.RFC3339),
		targetDuration.String(),
		targetDuration.String(),
		targetDuration.String(),
		targetDuration.String(),
		targetDuration.String(),
		targetDuration.String(),
		targetDuration.String(),
		targetPeriod,
	))

	queryAPI := r.client.QueryAPI(r.org)
	result, err := queryAPI.Query(ctx, fluxQueryBuilder.String())
	if err != nil {
		return nil, fmt.Errorf("influxdb aggregation query (from trades) failed: %w", err)
	}

	// 解析结果的逻辑
	var kLines []*entity.TopicOptionKline
	for result.Next() {
		record := result.Record()
		kline := entity.TopicOptionKline{StartTime: record.Time()}

		if val, ok := record.ValueByKey("topic_id").(string); ok {
			kline.TopicID, _ = strconv.ParseUint(val, 10, 64)
		}
		if val, ok := record.ValueByKey("topic_option_id").(string); ok {
			kline.TopicOptionID, _ = strconv.ParseUint(val, 10, 64)
		}
		if val, ok := record.ValueByKey("period").(string); ok {
			kline.Period = val
		}
		// InfluxDB 'count' 函数返回 int64
		if val, ok := record.ValueByKey("trade_count").(int64); ok {
			kline.TradeCount = uint(val)
		}
		// 其他字段是 float64
		if val, ok := record.ValueByKey("open").(float64); ok {
			kline.Open = decimal.NewFromFloat(val)
		}
		if val, ok := record.ValueByKey("high").(float64); ok {
			kline.High = decimal.NewFromFloat(val)
		}
		if val, ok := record.ValueByKey("low").(float64); ok {
			kline.Low = decimal.NewFromFloat(val)
		}
		if val, ok := record.ValueByKey("close").(float64); ok {
			kline.Close = decimal.NewFromFloat(val)
		}
		if val, ok := record.ValueByKey("volume").(float64); ok {
			kline.Volume = decimal.NewFromFloat(val)
		}
		if val, ok := record.ValueByKey("turnover").(float64); ok {
			kline.Turnover = decimal.NewFromFloat(val)
		}
		if val, ok := record.ValueByKey("vwap").(float64); ok {
			kline.Vwap = decimal.NewFromFloat(val)
		}
		kLines = append(kLines, &kline)
	}

	if result.Err() != nil {
		return nil, result.Err()
	}

	return kLines, nil
}

// AggregateFromLowerPeriod 使用 Flux 在 InfluxDB 中从一个低周期聚合数据到高周期
func (r *topicOptionKlineInfluxRepository) AggregateFromLowerPeriod(ctx context.Context, since time.Time, sourcePeriod, targetPeriod string, targetDuration time.Duration) ([]*entity.TopicOptionKline, error) {
	var fluxQueryBuilder strings.Builder

	fluxQuery := `
base = from(bucket: "%s")
    |> range(start: %s)
    |> filter(fn: (r) => r._measurement == "kline" and r.period == "%s")

// 分别对每个指标应用正确的聚合函数
opens = base
    |> filter(fn: (r) => r._field == "open")
    |> aggregateWindow(every: %s, fn: first, createEmpty: false)

highs = base
    |> filter(fn: (r) => r._field == "high")
    |> aggregateWindow(every: %s, fn: max, createEmpty: false)

lows = base
    |> filter(fn: (r) => r._field == "low")
    |> aggregateWindow(every: %s, fn: min, createEmpty: false)

closes = base
    |> filter(fn: (r) => r._field == "close")
    |> aggregateWindow(every: %s, fn: last, createEmpty: false)

volumes = base
    |> filter(fn: (r) => r._field == "volume")
    |> aggregateWindow(every: %s, fn: sum, createEmpty: false)

turnovers = base
    |> filter(fn: (r) => r._field == "turnover")
    |> aggregateWindow(every: %s, fn: sum, createEmpty: false)

trade_counts = base
    |> filter(fn: (r) => r._field == "trade_count")
    |> aggregateWindow(every: %s, fn: sum, createEmpty: false)

// 将所有聚合结果合并
union(tables: [opens, highs, lows, closes, volumes, turnovers, trade_counts])
    |> pivot(rowKey:["_time", "topic_id", "topic_option_id"], columnKey: ["_field"], valueColumn: "_value")
    |> map(fn: (r) => ({
        r with
        // 使用 'exists' 关键字代替 'nil'
        vwap: if exists r.volume and r.volume > 0.0 then r.turnover / r.volume else 0.0,
        period: "%s" // 将 period 字段更新为目标周期
    }))
`

	fluxQueryBuilder.WriteString(fmt.Sprintf(fluxQuery,
		r.bucket,
		since.UTC().Format(time.RFC3339),
		sourcePeriod,
		targetDuration.String(),
		targetDuration.String(),
		targetDuration.String(),
		targetDuration.String(),
		targetDuration.String(),
		targetDuration.String(),
		targetDuration.String(),
		targetPeriod,
	))

	queryAPI := r.client.QueryAPI(r.org)
	result, err := queryAPI.Query(ctx, fluxQueryBuilder.String())
	if err != nil {
		return nil, fmt.Errorf("influxdb aggregation query failed: %w", err)
	}

	var kLines []*entity.TopicOptionKline
	for result.Next() {
		record := result.Record()
		kline := entity.TopicOptionKline{StartTime: record.Time()}
		// 安全地解析每个字段
		if val, ok := record.ValueByKey("topic_id").(string); ok {
			kline.TopicID, _ = strconv.ParseUint(val, 10, 64)
		}
		if val, ok := record.ValueByKey("topic_option_id").(string); ok {
			kline.TopicOptionID, _ = strconv.ParseUint(val, 10, 64)
		}
		if val, ok := record.ValueByKey("period").(string); ok {
			kline.Period = val
		}
		if val, ok := record.ValueByKey("open").(float64); ok {
			kline.Open = decimal.NewFromFloat(val)
		}
		if val, ok := record.ValueByKey("high").(float64); ok {
			kline.High = decimal.NewFromFloat(val)
		}
		if val, ok := record.ValueByKey("low").(float64); ok {
			kline.Low = decimal.NewFromFloat(val)
		}
		if val, ok := record.ValueByKey("close").(float64); ok {
			kline.Close = decimal.NewFromFloat(val)
		}
		if val, ok := record.ValueByKey("volume").(float64); ok {
			kline.Volume = decimal.NewFromFloat(val)
		}
		if val, ok := record.ValueByKey("turnover").(float64); ok {
			kline.Turnover = decimal.NewFromFloat(val)
		}
		if val, ok := record.ValueByKey("trade_count").(float64); ok {
			kline.TradeCount = uint(val)
		}
		if val, ok := record.ValueByKey("vwap").(float64); ok {
			kline.Vwap = decimal.NewFromFloat(val)
		}
		kLines = append(kLines, &kline)
	}

	if result.Err() != nil {
		return nil, result.Err()
	}

	return kLines, nil
}
