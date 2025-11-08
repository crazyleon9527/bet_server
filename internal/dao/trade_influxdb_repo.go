package dao

import (
	"context"
	"strconv"
	"time"

	"github.com/hashrace/bet-server/internal/model/entity"
	influxdb2 "github.com/influxdata/influxdb-client-go/v2"
	"github.com/influxdata/influxdb-client-go/v2/api"
	"github.com/shopspring/decimal"
)

// TradeInfluxRepository 定义了原始成交记录写入 InfluxDB 的仓库接口
type TradeInfluxRepository interface {
	WriteTrade(ctx context.Context, trade *entity.Trade) error
}

type tradeInfluxRepository struct {
	client   influxdb2.Client
	writeAPI api.WriteAPIBlocking
	org      string
	bucket   string
}

// NewTradeInfluxRepository 的构造函数
func NewTradeInfluxRepository(client influxdb2.Client, org InfluxDBOrg, bucket InfluxDBBucket) TradeInfluxRepository {
	if client == nil {
		return nil
	}
	return &tradeInfluxRepository{
		client: client,
		// [修改] 将自定义类型转换回 string
		writeAPI: client.WriteAPIBlocking(string(org), string(bucket)),
		org:      string(org),
		bucket:   string(bucket),
	}
}

// WriteTrade 将单条成交记录写入 InfluxDB
func (r *tradeInfluxRepository) WriteTrade(ctx context.Context, trade *entity.Trade) error {
	if r == nil || r.writeAPI == nil {
		// 如果 InfluxDB 未配置，则静默跳过
		return nil
	}

	// 在此计算 Turnover，因为 entity.Trade.Turnover 是只读字段
	// Price 是 decimal.Decimal
	// Quantity 是 uint64
	turnover := trade.Price.Mul(decimal.NewFromUint64(trade.Quantity))

	point := influxdb2.NewPoint(
		"trades", // Measurement 名称为 "trades"
		map[string]string{ // Tags (索引)
			"topic_id":        strconv.FormatUint(trade.TopicID, 10),
			"topic_option_id": strconv.FormatUint(trade.OptionID, 10),
		},
		map[string]interface{}{
			"price":    trade.Price.InexactFloat64(),
			"quantity": float64(trade.Quantity),
			"turnover": turnover.InexactFloat64(),
		},
		time.Time(trade.TradeTime),
	)

	// 使用 WritePoint 写入单条数据
	return r.writeAPI.WritePoint(ctx, point)
}
