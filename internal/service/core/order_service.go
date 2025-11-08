package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/hashrace/bet-server/pkg/tx"
	"time"

	"github.com/hashrace/bet-server/internal/dao"
	"github.com/hashrace/bet-server/internal/model/entity"
	"github.com/hashrace/bet-server/internal/service/queue"
	"github.com/hashrace/bet-server/internal/trader/engine"
	"github.com/hashrace/bet-server/internal/trader/engine/core"
	"github.com/redis/go-redis/v9"
	"github.com/shopspring/decimal"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

// OrderService 定义了订单服务的接口
type OrderService interface {
	// CreateOrder 创建买卖订单
	CreateOrder(ctx context.Context, req *CreateOrderRequest) (*CreatedOrderResult, error)
	// CancelOrder 取消买卖订单
	CancelOrder(ctx context.Context, userID uint64, orderID uint64) error
}

// CreateOrderRequest 定义了创建订单的参数DTO
type CreateOrderRequest struct {
	RequestID string

	UserID   uint64
	TopicID  uint64
	OptionID uint64
	Side     entity.OrderSide
	Type     entity.OrderType // 订单类别

	// 以下字段为指针，允许为空
	Quantity  decimal.Decimal // 股数
	Price     decimal.Decimal // 限价单价格
	Total     decimal.Decimal // 市价单总额
	AutoSplit bool            // 是否自动拆分,只有卖单时才需要
}

// orderService 结构体
type orderService struct {
	logger                 *zap.Logger
	db                     *gorm.DB
	txManager              *tx.Manager
	redisClient            redis.Cmdable
	userRepo               dao.UserRepository
	topicRepo              dao.TopicRepository
	topicOptionRepo        dao.TopicOptionRepository
	tradeRepo              dao.TradeRepository
	userShareRepo          dao.UserShareRepository
	executionService       OrderExecutionService
	partnerConfigService   PartnerConfigService
	transactionService     TransactionService
	userShareLedgerService UserShareLedgerService
	partnerCallbackService queue.PartnerCallbackService
	userShareActionService UserShareActionService
	traderEngine           *engine.Engine
	orderRepo              dao.OrderRepository
}

// NewOrderService 的构造函数
func NewOrderService(
	logger *zap.Logger,
	db *gorm.DB,
	txManager *tx.Manager,
	redisClient redis.Cmdable,
	userRepo dao.UserRepository,
	topicRepo dao.TopicRepository,
	topicOptionRepo dao.TopicOptionRepository,
	tradeRepo dao.TradeRepository,
	userShareRepo dao.UserShareRepository,
	executionService OrderExecutionService,
	partnerConfigService PartnerConfigService,
	transactionService TransactionService,
	userShareLedgerService UserShareLedgerService,
	partnerCallbackService queue.PartnerCallbackService,
	userShareActionService UserShareActionService,
	traderEngine *engine.Engine,
	orderRepo dao.OrderRepository,
) OrderService {
	return &orderService{
		logger:                 logger,
		db:                     db,
		txManager:              txManager,
		redisClient:            redisClient,
		userRepo:               userRepo,
		topicRepo:              topicRepo,
		topicOptionRepo:        topicOptionRepo,
		tradeRepo:              tradeRepo,
		userShareRepo:          userShareRepo,
		executionService:       executionService,
		partnerConfigService:   partnerConfigService,
		transactionService:     transactionService,
		userShareLedgerService: userShareLedgerService,
		partnerCallbackService: partnerCallbackService,
		userShareActionService: userShareActionService,
		traderEngine:           traderEngine,
		orderRepo:              orderRepo,
	}
}

type CreatedOrderResult struct {
	OrderID uint64
	// 退款金额
	RefundAmount decimal.Decimal
}

func (s *orderService) CreateOrder(ctx context.Context, req *CreateOrderRequest) (*CreatedOrderResult, error) {
	user, err := s.userRepo.FindByID(ctx, req.UserID)
	if err != nil {
		return nil, fmt.Errorf("创建订单时查找用户信息失败: %w", err)
	}

	////////////////阶段一，校验/////////////////
	// 前置校验,并获取真实下单价格和股数
	idempotencyKey, err := s.checkIdempotency(ctx, req)
	if err != nil {
		return nil, err
	}
	// 幂等性键的生命周期
	var success bool
	defer func() {
		if !success {
			// 如果订单创建的任何后续步骤失败，删除 processing 键，允许用户重试
			s.redisClient.Del(ctx, idempotencyKey)
		}
	}()

	// 前置校验,验证用户和话题
	err = s.validateUserAndTopic(ctx, req, user)
	if err != nil {
		return nil, err
	}

	// 获取用户持有数量
	userShares, err := s.userShareRepo.GetSharesByUserAndOption(ctx, user.ID, req.OptionID)
	if err != nil {
		return nil, fmt.Errorf("获取用户 %d 持有股数失败: %w", user.ID, err)
	}

	// 计算request和order的对应参数
	result, err := s.calcOrderParams(ctx, decimal.NewFromUint64(userShares.Quantity), req)
	if err != nil {
		return nil, fmt.Errorf("创建订单时检查用户余额失败: %w", err)
	}

	////////////////阶段二，冻结资金和创建订单，同一个事务/////////////////
	// 轻量冻结接入商金额,实际对订单的结算交给异步的线程
	if err := s.transactionService.FreezePartnerCacheAccount(ctx, user.PartnerID, result.RequiredCost); err != nil {
		return nil, fmt.Errorf("接入商冻结失败: %w", err)
	}

	// 事务1开始
	var createdOrder *entity.Order
	tx1 := s.db.WithContext(ctx).Begin()
	err = s.txManager.Execute(ctx, func(tx *gorm.DB) error {
		// 1.冻结用户股数
		if err := s.userShareRepo.Freeze(ctx, tx1, userShares, uint64(result.RequiredShares.IntPart())); err != nil {
			return fmt.Errorf("持仓冻结失败: %w", err)
		}

		// 在数据库事务中创建状态为 PENDING 的订单（校验通过后，防止掉单，预处理）
		orderEntity := &entity.Order{
			RequestID: req.RequestID,

			PartnerID: user.PartnerID,
			UID:       user.UID,
			Username:  user.Username,
			UserID:    req.UserID,
			TopicID:   req.TopicID,
			OptionID:  req.OptionID,
			OrderSide: req.Side, // 保存订单方向，买单/卖单
			OrderType: req.Type, // 保存订单类别，市价单/限价单

			TotalQuantity:    uint64(result.OrderQuantity.IntPart()),
			FilledQuantity:   0,
			UnfilledQuantity: uint64(result.OrderQuantity.IntPart()),
			Price:            result.OrderPrice, // 使用最终确定的价格
			Total:            result.OrderTotal,
			AutoSplit:        req.AutoSplit,

			Status:           entity.OrderStatusOpen,
			SettlementStatus: entity.OrderSettlementStatusTrading,
		}

		// 2.创建订单
		order, err := s.orderRepo.CreateInTransaction(ctx, tx1, orderEntity)
		if err != nil {
			s.logger.Error("在数据库中创建 PENDING 订单失败", zap.Error(err))
			return fmt.Errorf("创建订单失败: %w", err)
		}
		createdOrder = order // 将事务内创建的 order 赋值给外部变量
		return nil
	})

	if err != nil {
		return nil, err
	}

	////////////////阶段三，推送到engine/////////////////  ??????

	// 订单踢入自动取消队列，StartProcessing，批量处理 order 未结算的账变和自动取消订单
	// 市价单，超过5分钟自动取消。
	// 限价单，收到 OrderFullyFilledEvent后 5分钟自动取消。因为处理events已经离开locker范围，所以可能OrderFullyFilledEvent先与其他Trade处理。

	events, err := s.executionService.SubmitOrderToEngine(ctx, createdOrder)
	if err != nil {
		s.logger.Error("提交撮合引擎失败：" + err.Error())
		return nil, err
	}

	// 根据events计算返回结果 ?????
	res := &CreatedOrderResult{OrderID: createdOrder.ID}
	// 只有卖单才有total 不充分使用的退款退款
	if req.Side == entity.OrderSideSell {
		if req.Type == entity.OrderTypeMarket {
			var totalTradeAmount = decimal.Zero // 提交时刻的成交额
			for _, event := range events {
				switch e := event.(type) {
				case core.TradeEvent:
					if e.TakerID == req.UserID {
						totalTradeAmount = totalTradeAmount.Add(e.Price.Mul(e.Amount))
					}
				}
			}
			res.RefundAmount = req.Total.Sub(totalTradeAmount)
		} else if createdOrder.OrderType == entity.OrderTypeLimit {
			//限价单 退款未冻结部分
			res.RefundAmount = result.OrderTotal.Sub(result.RequiredCost)
		}
	}

	////////////////阶段四，异步处理事件/////////////////
	go func() {
		s.executionService.ProcessEngineEvents(ctx, events)
	}()

	return res, nil
}

// checkIdempotency 幂等性检查
func (s *orderService) checkIdempotency(ctx context.Context, req *CreateOrderRequest) (string, error) {
	idempotencyKey := fmt.Sprintf("idempotency:order:%d:%s", req.UserID, req.RequestID)
	lockAcquired, err := s.redisClient.SetNX(ctx, idempotencyKey, "processing", 5*time.Minute).Result()
	if err != nil {
		s.logger.Error("幂等性锁定 Redis 出错", zap.Error(err))
		return "", errors.New("服务暂时不可用，请稍后重试")
	}

	if !lockAcquired {
		result, err := s.redisClient.Get(ctx, idempotencyKey).Result()
		if err == nil && result != "processing" {
			var cachedOrder entity.Order
			if jsonErr := json.Unmarshal([]byte(result), &cachedOrder); jsonErr == nil {
				return "", nil
			}
		}
		return "", errors.New("请求正在处理中，请勿重复提交")
	}

	s.logger.Info("开始接收创建订单请求", zap.Any("request", req))
	return idempotencyKey, nil
}

// validateUserAndTopic 校验用户和话题
func (s *orderService) validateUserAndTopic(ctx context.Context, req *CreateOrderRequest, user *entity.User) error {
	if user.Status != entity.UserStatusActive {
		return fmt.Errorf("用户 %d 状态异常", user.ID)
	}

	topic, err := s.topicRepo.FindByID(ctx, req.TopicID)
	if err != nil {
		return fmt.Errorf("查找话题失败: %w", err)
	}
	if topic.Status != entity.TopicStatusOpen {
		return fmt.Errorf("话题 %d 未开放交易", topic.ID)
	}
	now := time.Now()
	if topic.Start != nil && now.Before(time.Time(*topic.Start)) {
		return fmt.Errorf("话题 %d 未开放交易", topic.ID)
	}
	if topic.End != nil && now.After(time.Time(*topic.End)) {
		return fmt.Errorf("话题 %d 已关闭交易", topic.ID)
	}
	return nil
}

// OrderParams 封装了缓存预校验的返回结果
type OrderParams struct {
	RequiredCost   decimal.Decimal // 所需成本
	RequiredShares decimal.Decimal // 所需股份
	OrderQuantity  decimal.Decimal // 订单数量
	OrderPrice     decimal.Decimal // 订单价格
	OrderTotal     decimal.Decimal // 订单总额
}

// 只有卖单有服务费，服务费由成交后扣除
// 市价单-买：冻结金额 = 冻结用户输入的总额（剩余部分由调用引擎返回的金额再解冻） 这里要弄成整数股数，实际成交总额减去实际输入的金额，到时退款
// 市价单-卖：冻结金额和股份 = 冻结持有的股份 + 拆分所需的金额
// 限价单-买：冻结金额 = 下单股数 * 下单金额
// 限价单-卖：冻结金额和股份 = 冻结持有的股份 + 拆分所需的金额   暂时不理
// calcOrderParams 封装事务前的缓存预校验逻辑
// 返回 requiredCost, requiredShares, orderQuantity, orderPrice, orderTotal, error
func (s *orderService) calcOrderParams(
	ctx context.Context,
	holdQuantity decimal.Decimal,
	req *CreateOrderRequest,
) (*OrderParams, error) {
	result := &OrderParams{}

	if req.Side == entity.OrderSideBuy && req.Type == entity.OrderTypeMarket { // 市价单-买
		result.OrderQuantity = decimal.Zero  // engine 不关心
		result.OrderPrice = decimal.Zero     // engine 不关心
		result.OrderTotal = req.Total        // 以用户需要购买的总额为准
		result.RequiredShares = decimal.Zero // 买单不冻结股数
		result.RequiredCost = req.Total
	} else if req.Side == entity.OrderSideBuy && req.Type == entity.OrderTypeLimit { // 限价单-买
		result.OrderQuantity = req.Quantity  // 数量以用户输入的股数为准
		result.OrderPrice = req.Price        // 限价单卖出价格以订单价格（用户选择）的价格为准
		result.OrderTotal = decimal.Zero     // engine 不关心
		result.RequiredShares = decimal.Zero // 买单不冻结股数
		result.RequiredCost = result.OrderQuantity.Mul(result.OrderPrice)
	} else if req.Side == entity.OrderSideSell && req.Type == entity.OrderTypeMarket {
		// 市价单-卖
		result.OrderQuantity = req.Quantity // 数量以用户输入的股数为准
		result.OrderPrice = decimal.Zero    // engine 不关心
		result.OrderTotal = decimal.Zero    // todo engine 当前不支持同时匹配 total 和 amount，无法支持自动拆封，所以只能卖出持有的数量
		if req.Quantity.GreaterThan(holdQuantity) {
			return nil, fmt.Errorf("持有的股数不足")
		}
		result.RequiredShares = req.Quantity
		result.RequiredCost = decimal.Zero
	} else if req.Side == entity.OrderSideSell && req.Type == entity.OrderTypeLimit {
		// 限价单-卖，校验用户提供的自动拆封的金额是否足够
		result.OrderQuantity = req.Quantity // 数量以用户输入的股数为准
		result.OrderPrice = req.Price       // 限价单卖出价格以订单价格（用户选择）的价格为准
		result.OrderTotal = decimal.Zero    // engine 不关心
		if req.Quantity.GreaterThan(holdQuantity) {
			if !req.AutoSplit {
				return nil, fmt.Errorf("持有的股数不足")
			}
			// 自动拆分
			// 冻结全部股数
			result.RequiredShares = holdQuantity
			// 额外计算需要的资金
			quantityDiff := req.Quantity.Sub(holdQuantity) // 缺少股数
			decimalOne := decimal.NewFromInt(1)            // 价格1
			inversePrice := decimalOne.Sub(req.Price)      // 反向价格
			result.RequiredCost = inversePrice.Mul(quantityDiff)
			if result.RequiredCost.LessThan(req.Total) { // 剩余部分退款
				return nil, fmt.Errorf("自动拆封的金额不足")
			}
		} else {
			// 股数充足
			result.RequiredCost = decimal.Zero
			result.RequiredShares = req.Quantity
		}
	} else {
		return nil, fmt.Errorf("不支持的订单类型")
	}
	return result, nil
}

// CancelOrder 实现了取消订单的API入口
func (s *orderService) CancelOrder(ctx context.Context, userID uint64, orderID uint64) error {
	var orderToCancel *entity.Order
	var user *entity.User

	// 开启一个事务
	err := s.txManager.Execute(ctx, func(tx *gorm.DB) error {
		// 在事务内查找订单，以便在事务外使用
		var err error
		orderToCancel, err = s.orderRepo.FindOpenOrderByIDForUpdate(ctx, tx, orderID)
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return errors.New("订单不存在或已完成")
			}
			return err
		}

		// 获取用户信息
		user, err = s.userRepo.FindByIDInTx(ctx, tx, userID)
		if err != nil {
			return errors.New("用户不存在")
		}

		// 权限检查
		if orderToCancel.UserID != userID {
			return errors.New("无权限操作此订单")
		}

		// 将核心取消逻辑委托给 executionService
		// 仍然在内部查找，虽然有冗余查询，但能工作
		return s.executionService.CancelOrderInternal(ctx, tx, userID, orderID, false)
	})

	if err != nil {
		return err // 事务失败，不发送回调
	}

	// 事务成功后，发送取消回调
	if orderToCancel != nil && user != nil {
		s.partnerCallbackService.SendEvent(ctx, user.PartnerID, user.ID, queue.EventTypeOrderCanceled, queue.EventPayload{
			OrderID: orderToCancel.ID,
			UID:     user.UID,
			Reason:  "Canceled by user",
		})
	}

	return nil
}
