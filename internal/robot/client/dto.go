package client

import (
	"encoding/json"
	"fmt"
	"github.com/hashrace/bet-server/pkg/common"
	"github.com/hashrace/bet-server/pkg/request"
	"github.com/shopspring/decimal"
	"strconv"
	"time"
)

// === S2S 通用结构 ===
type S2SRequest struct {
	ApiKey string `json:"apiKey"`
	Data   string `json:"data"`
}

// === S2S 认证 (/api/partner/auth) ===
type PartnerAuthDataRequest struct {
	Uid       uint64 `json:"uid"`
	Username  string `json:"username"`
	Timestamp int64  `json:"timestamp"`
	Nonce     string `json:"nonce"`
}
type PartnerAuthDataResponse struct {
	Token     string `json:"token"`
	ExpiresAt int64  `json:"expiresAt"`
	UserID    uint64 `json:"userId"`
}

// === S2S 订单 (/api/partner/order/create) ===
type PartnerCreateOrderDataRequest struct {
	Uid       uint64  `json:"uid"`
	TopicID   uint64  `json:"topicId"`
	OptionID  uint64  `json:"optionId"`
	OrderType string  `json:"orderType"`
	Category  string  `json:"category"`
	Quantity  string  `json:"quantity"`
	Price     *string `json:"price,omitempty"`
	RequestID string  `json:"requestId"`
	Timestamp int64   `json:"timestamp"`
	Nonce     string  `json:"nonce"`
}
type PartnerCreateOrderDataResponse struct {
	OrderID   uint64 `json:"orderId"`
	Status    string `json:"status"`
	CreatedAt int64  `json:"createdAt"`
}

// === S2S 取消订单 (/api/partner/orders/cancel)
type PartnerCancelOrderDataRequest struct {
	Uid       uint64 `json:"uid"`
	OrderID   uint64 `json:"orderId"`
	Timestamp int64  `json:"timestamp"`
	Nonce     string `json:"nonce"`
}
type PartnerCancelOrderDataResponse struct {
	Success bool   `json:"success"`
	Message string `json:"message"`
}

// === C2S 获取历史成交 (/api/topic/trades)
type C2STopicTradesRequest struct {
	OptionID uint64 `json:"optionId"`
	Limit    int    `json:"limit"`
}

type Trade struct {
	Price     decimal.Decimal `json:"price"`
	TradeTime UnixTimestamp   `json:"tradeTime"`
}

// === C2S 查询 (/api/topic/list) ===
type C2STopicListRequest struct {
	request.PageReq
	SortBy string `json:"sortBy,omitempty"`
}
type Topic struct {
	ID       uint64            `json:"id"`
	Pid      uint64            `json:"pid"`
	Title    string            `json:"title"`
	Status   string            `json:"status"`
	Type     string            `json:"type"`
	Start    *common.Timestamp `json:"start,omitempty"`
	End      *common.Timestamp `json:"end,omitempty"`
	Options  []*Option         `json:"options"`
	Children []*Topic          `json:"children,omitempty"`
}

type Option struct {
	ID          uint64           `json:"id"`
	Type        uint64           `json:"type"`
	Text        string           `json:"text"`
	LatestPrice *decimal.Decimal `json:"latestPrice"`
}

type PageResult struct {
	List  json.RawMessage `json:"list"`
	Total int64           `json:"total"`
}

// UnixTimestamp 是一个 time.Time 的包装类型，用于正确处理API返回的整数时间戳
type UnixTimestamp time.Time

// UnmarshalJSON 实现了 json.Unmarshaler 接口
func (t *UnixTimestamp) UnmarshalJSON(b []byte) error {
	// API 返回的是一个数字，而不是带引号的字符串，所以我们直接解析
	s := string(b)
	i, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return fmt.Errorf("无法将 '%s' 解析为 Unix 时间戳: %w", s, err)
	}

	// 使用 time.Unix 将秒级时间戳转换为 time.Time
	*t = UnixTimestamp(time.Unix(i, 0))
	return nil
}
