package s2s

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/hashrace/bet-server/internal/dao"
	"github.com/hashrace/bet-server/internal/model/entity"
	"github.com/hashrace/bet-server/internal/service/core"
	"github.com/hashrace/bet-server/pkg/crypto"
	"github.com/redis/go-redis/v9"
	"github.com/shopspring/decimal"
	"go.uber.org/zap"
)

// S2SRequest 是 Service 层的通用 S2S 请求 DTO
type S2SRequest struct {
	ApiKey string `json:"apiKey" binding:"required"`
	Data   string `json:"data" binding:"required"`
}

// S2SResponse 是 Service 层的通用 S2S 响应 DTO
type S2SResponse struct {
	EncryptedData string
}

type PartnerCreateOrderDataRequest struct {
	Timestamp int64  `json:"timestamp"`
	Nonce     string `json:"nonce"`

	RequestID string `json:"requestId"`

	Uid       uint64 `json:"uid"`
	TopicID   uint64 `json:"topicId"`
	OptionID  uint64 `json:"optionId"`
	OrderType string `json:"orderType"`
	Category  string `json:"category"` // "LIMIT" 或 "MARKET"

	Quantity  *string `json:"quantity,omitempty"`  // 股数
	Price     *string `json:"price,omitempty"`     // 限价单价格 (指针，允许为空)
	Total     *string `json:"total,omitempty"`     // 市价买入总额 (指针，允许为空)
	AutoSplit *bool   `json:"autoSplit,omitempty"` // 是否自动拆分,卖单时必须提供
}

type PartnerCreateOrderDataResponse struct {
	OrderID      uint64 `json:"orderId"`
	RefundAmount decimal.Decimal
}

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

// PartnerOrderService 定义了 S2S 订单服务的接口
type PartnerOrderService interface {
	CreateOrder(ctx context.Context, req *S2SRequest) (*S2SResponse, error)
	CancelOrder(ctx context.Context, req *S2SRequest) (*S2SResponse, error)
}

type partnerOrderService struct {
	S2SBaseService
	orderService core.OrderService
}

func NewPartnerOrderService(
	logger *zap.Logger,
	redis redis.Cmdable,
	apiKeyRepo dao.PartnerAPIKeyRepository,
	userService core.UserService,
	orderService core.OrderService,
) PartnerOrderService {
	return &partnerOrderService{
		S2SBaseService: NewS2SBaseService(logger, redis, apiKeyRepo, userService),
		orderService:   orderService,
	}
}

func (s *partnerOrderService) CreateOrder(ctx context.Context, req *S2SRequest) (*S2SResponse, error) {
	var dataReq PartnerCreateOrderDataRequest
	user, apiKey, err := s.ProcessS2SRequest(ctx, req, &dataReq)
	if err != nil {
		return nil, err
	}
	// 处理市价单和限价单的不同参数
	var quantityDecimal decimal.Decimal
	var priceDecimalPtr decimal.Decimal
	var totalDecimal decimal.Decimal
	var autoSplit bool

	// 根据订单类别进行参数校验
	category := entity.OrderType(dataReq.Category)
	if category == entity.OrderTypeLimit { // 限价单 必须提供 price 和 quantity 字段
		if dataReq.Price == nil {
			return nil, errors.New("限价单 (LIMIT) 必须提供 price 字段")
		}
		price, err := decimal.NewFromString(*dataReq.Price)
		if err != nil {
			return nil, errors.New("价格 格式无效")
		}
		if price.IsNegative() || price.GreaterThanOrEqual(decimal.NewFromInt(1)) {
			return nil, errors.New("价格 必须在（0，1）之间")
		}
		priceDecimalPtr = price
		if dataReq.Quantity == nil {
			return nil, errors.New("限价单 (LIMIT) 必须提供 quantity 字段")
		}
		quantity, err := decimal.NewFromString(*dataReq.Quantity)
		if err != nil {
			return nil, errors.New("数量 格式无效")
		}
		if quantity.IsNegative() {
			return nil, errors.New("数量 必须大于0")
		}
		quantityDecimal = quantity
	} else if category == entity.OrderTypeMarket {
		if entity.OrderSide(dataReq.OrderType) == entity.OrderSideBuy { // 市价买单 必须提供 total 字段
			if dataReq.Total == nil {
				return nil, errors.New("市价买单 (MARKET BUY) 必须提供 total 字段")
			}
			total, err := decimal.NewFromString(*dataReq.Total)
			if err != nil {
				return nil, errors.New("市价单总金额格式无效")
			}
			if total.IsNegative() {
				return nil, errors.New("总额 必须大于0")
			}
			totalDecimal = total
		} else if entity.OrderSide(dataReq.OrderType) == entity.OrderSideSell { // 市价卖单 必须提供 quantity 字段
			if dataReq.Quantity == nil {
				return nil, errors.New("市价卖单 (MARKET SELL) 必须提供 quantity 字段")
			}
			quantity, err := decimal.NewFromString(*dataReq.Quantity)
			if err != nil {
				return nil, errors.New("数量 格式无效")
			}
			if quantity.IsNegative() {
				return nil, errors.New("数量 必须大于0")
			}
			quantityDecimal = quantity
		}
	} else {
		return nil, errors.New("无效的订单类别 (category)")
	}

	if entity.OrderSide(dataReq.OrderType) == entity.OrderSideSell {
		if dataReq.AutoSplit != nil {
			autoSplit = *dataReq.AutoSplit
			if autoSplit {
				if dataReq.Total == nil {
					return nil, errors.New("自动拆封 (AutoSplit) 必须提供 total 字段")
				}
				total, err := decimal.NewFromString(*dataReq.Total)
				if err != nil {
					return nil, errors.New("市价单总金额格式无效")
				}
				if total.IsNegative() {
					return nil, errors.New("总额 必须大于0")
				}
				totalDecimal = total
			}
		}
	}

	createdOrderRes, err := s.orderService.CreateOrder(ctx, &core.CreateOrderRequest{
		RequestID: dataReq.RequestID,

		UserID:   user.ID,
		TopicID:  dataReq.TopicID,
		OptionID: dataReq.OptionID,
		Side:     entity.OrderSide(dataReq.OrderType),
		Type:     category,

		Quantity:  quantityDecimal,
		Price:     priceDecimalPtr,
		Total:     totalDecimal,
		AutoSplit: autoSplit,
	})
	if err != nil {
		return nil, err
	}

	// 准备并加密响应
	respData := PartnerCreateOrderDataResponse{
		OrderID:      createdOrderRes.OrderID,
		RefundAmount: createdOrderRes.RefundAmount,
	}
	respPlaintext, _ := json.Marshal(respData)
	encryptedResp, err := crypto.EncryptWithAESGCM(respPlaintext, apiKey.APISecret)
	if err != nil {
		return nil, errors.New("准备安全响应失败")
	}

	return &S2SResponse{EncryptedData: encryptedResp}, nil
}

func (s *partnerOrderService) CancelOrder(ctx context.Context, req *S2SRequest) (*S2SResponse, error) {
	var dataReq PartnerCancelOrderDataRequest
	user, apiKey, err := s.ProcessS2SRequest(ctx, req, &dataReq)
	if err != nil {
		return nil, err
	}

	err = s.orderService.CancelOrder(ctx, user.ID, dataReq.OrderID)
	if err != nil {
		return nil, err
	}

	// 准备并加密响应
	respData := PartnerCancelOrderDataResponse{
		Success: true,
		Message: "订单取消成功",
	}
	respPlaintext, _ := json.Marshal(respData)
	encryptedResp, err := crypto.EncryptWithAESGCM(respPlaintext, apiKey.APISecret)
	if err != nil {
		return nil, errors.New("准备安全响应失败")
	}

	return &S2SResponse{EncryptedData: encryptedResp}, nil
}
