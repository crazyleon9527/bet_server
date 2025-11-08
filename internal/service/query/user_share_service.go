package query

import (
	"context"
	"errors"
	"fmt"

	"github.com/hashrace/bet-server/internal/dao"
	"github.com/hashrace/bet-server/internal/model/entity"
	"github.com/hashrace/bet-server/internal/trader/engine"
	"github.com/shopspring/decimal"
	"golang.org/x/sync/errgroup"
	"gorm.io/gorm"
)

// HoldingDetailDTO 定义了持仓列表返回的详细数据结构
// 它比原始的 UserShare 实体多了话题标题和选项文本，方便前端直接展示
type HoldingDetailDTO struct {
	entity.UserShare
	TopicTitle        string `json:"topicTitle"`
	OptionText        string `json:"optionText"`
	HoldingPercentage string `json:"holdingPercentage"`
}

// UserShareService 定义了用户持仓服务的接口
type UserShareService interface {
	// GetHolding 获取用户对特定选项的持仓
	GetHolding(ctx context.Context, userID, optionID uint64) (*entity.UserShare, error)
	// ListHoldings 获取用户的全部持仓列表，并支持按 optionId 筛选
	ListHoldings(ctx context.Context, filter *dao.UserShareFilter) ([]*HoldingDetailDTO, int64, error)
	// GetUserTotalAssets 获取用户总持仓资产
	GetUserTotalAssets(ctx context.Context, userID uint64) (decimal.Decimal, error)
	// ListOptionHolders 获取话题选项的持有者列表
	ListOptionHolders(ctx context.Context, optionID uint64, page, pageSize uint64) ([]*HolderDetailDTO, int64, error)
}

type userShareService struct {
	userShareRepo   dao.UserShareRepository
	topicRepo       dao.TopicRepository
	topicOptionRepo dao.TopicOptionRepository
	tradeRepo       dao.TradeRepository
	traderEngine    *engine.Engine
}

// NewUserShareService 的构造函数
func NewUserShareService(
	userShareRepo dao.UserShareRepository,
	topicRepo dao.TopicRepository,
	topicOptionRepo dao.TopicOptionRepository,
	tradeRepo dao.TradeRepository,
	traderEngine *engine.Engine,
) UserShareService {
	return &userShareService{
		userShareRepo:   userShareRepo,
		topicRepo:       topicRepo,
		topicOptionRepo: topicOptionRepo,
		tradeRepo:       tradeRepo,
		traderEngine:    traderEngine,
	}
}

// GetHolding 获取用户对特定选项的持仓
func (s *userShareService) GetHolding(ctx context.Context, userID, optionID uint64) (*entity.UserShare, error) {
	share, err := s.userShareRepo.FindByUserAndOption(ctx, userID, optionID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return &entity.UserShare{
			UserID:   userID,
			OptionID: optionID,
		}, nil
	}
	return share, err
}

// ListHoldings 获取用户的全部持仓列表
func (s *userShareService) ListHoldings(ctx context.Context, filter *dao.UserShareFilter) ([]*HoldingDetailDTO, int64, error) {
	// 第1步：获取用户持仓列表和总数
	shares, total, err := s.userShareRepo.FindByFilter(ctx, filter)
	if err != nil {
		return nil, 0, err
	}
	if len(shares) == 0 {
		return []*HoldingDetailDTO{}, total, nil
	}

	// 第2步：收集当前页所有持仓的 OptionID，用于批量查询
	optionIDs := make([]uint64, 0, len(shares))
	// 同时收集 TopicID
	topicIDSet := make(map[uint64]struct{})
	for _, share := range shares {
		optionIDs = append(optionIDs, share.OptionID)
		topicIDSet[share.TopicID] = struct{}{}
	}

	// 第3步：调用 DAO 新增的方法，批量获取每个选项的总持仓
	totalSharesMap, err := s.userShareRepo.GetTotalSharesByOptionIDs(ctx, optionIDs)
	if err != nil {
		return nil, 0, fmt.Errorf("批量获取选项总持仓失败: %w", err)
	}

	// 第4步：批量获取话题和选项的文本信息 (逻辑微调)
	topicIDs := make([]uint64, 0, len(topicIDSet))
	for id := range topicIDSet {
		topicIDs = append(topicIDs, id)
	}

	topics, err := s.topicRepo.FindInBatch(ctx, topicIDs)
	if err != nil {
		return nil, 0, fmt.Errorf("批量获取话题信息失败: %w", err)
	}
	options, err := s.topicOptionRepo.FindInBatch(ctx, optionIDs)
	if err != nil {
		return nil, 0, fmt.Errorf("批量获取选项信息失败: %w", err)
	}

	// 第5步：将查询结果转为 Map，方便快速查找
	topicMap := make(map[uint64]string, len(topics))
	for _, t := range topics {
		topicMap[t.ID] = t.Title
	}
	optionMap := make(map[uint64]string, len(options))
	for _, o := range options {
		optionMap[o.ID] = o.Text
	}

	// 第6步：组装最终的 DTO 列表
	results := make([]*HoldingDetailDTO, 0, len(shares))
	for _, share := range shares {
		dto := &HoldingDetailDTO{
			UserShare:  *share,
			TopicTitle: topicMap[share.TopicID],
			OptionText: optionMap[share.OptionID],
		}

		// 计算并格式化百分比
		totalOptionShares := totalSharesMap[share.OptionID]
		userTotalHolding := share.Quantity + share.FrozenQuantity

		if totalOptionShares > 0 && userTotalHolding > 0 {
			percentage := (float64(userTotalHolding) / float64(totalOptionShares)) * 100
			// 遵照您的要求，格式化为保留两位小数的百分比字符串
			dto.HoldingPercentage = fmt.Sprintf("%.2f%%", percentage)
		} else {
			dto.HoldingPercentage = "0.00%"
		}

		results = append(results, dto)
	}

	return results, total, nil
}

// GetUserTotalAssets 计算并返回用户的总持仓资产
func (s *userShareService) GetUserTotalAssets(ctx context.Context, userID uint64) (decimal.Decimal, error) {
	// 1. 获取用户所有有效持仓
	shares, err := s.userShareRepo.FindAllActiveByUserID(ctx, userID)
	if err != nil {
		return decimal.Zero, fmt.Errorf("获取用户持仓失败: %w", err)
	}
	if len(shares) == 0 {
		return decimal.Zero, nil
	}

	// 2. 收集所有持仓的 optionID
	optionIDs := make([]uint64, 0, len(shares))
	for _, share := range shares {
		optionIDs = append(optionIDs, share.OptionID)
	}

	// 3. 计算总资产
	totalAssets := decimal.NewFromInt(0)
	for _, share := range shares {
		option, err := s.topicOptionRepo.FindByID(ctx, share.OptionID)
		if err != nil {
			return decimal.Zero, err
		}
		latestPrice := s.traderEngine.GetLastTradePrice(ctx, option.MarketSymbol)

		totalHolding := decimal.NewFromInt(int64(share.Quantity + share.FrozenQuantity))
		assetValue := totalHolding.Mul(latestPrice)
		totalAssets = totalAssets.Add(assetValue)
	}

	return totalAssets, nil
}

// HolderDetailDTO 包含完整的持有者信息，包括持股比例
type HolderDetailDTO struct {
	UserID            uint64 `json:"userId"`            // 用户ID
	Username          string `json:"username"`          // 用户名
	TotalHolding      uint64 `json:"totalHolding"`      // 持股数
	CurrentValue      string `json:"currentValue"`      // 当前价值
	HoldingPercentage string `json:"holdingPercentage"` // 持有百分比 "8.52%"
}

// ListOptionHolders 实现了获取持有者列表、比例和当前价值的业务逻辑
func (s *userShareService) ListOptionHolders(ctx context.Context, optionID uint64, page, pageSize uint64) ([]*HolderDetailDTO, int64, error) {
	// 1. 并行获取所需的三组数据
	var holders []*dao.HolderInfoDTO
	var totalHolders int64
	var totalOptionShares uint64
	var latestPrice decimal.Decimal

	var eg errgroup.Group

	// Goroutine 1: 获取分页的持有者列表
	eg.Go(func() error {
		var err error
		holders, totalHolders, err = s.userShareRepo.FindHoldersByOptionID(ctx, optionID, page, pageSize)
		return err
	})

	// Goroutine 2: 获取该选项的总股数
	eg.Go(func() error {
		totalSharesMap, err := s.userShareRepo.GetTotalSharesByOptionIDs(ctx, []uint64{optionID})
		if err != nil {
			return err
		}
		totalOptionShares = totalSharesMap[optionID]
		return nil
	})

	// --- 新增的 Goroutine 3: 获取最新成交价 ---
	eg.Go(func() error {
		option, err := s.topicOptionRepo.FindByID(ctx, optionID)
		if err != nil {
			return err
		}
		latestPrice = s.traderEngine.GetLastTradePrice(ctx, option.MarketSymbol)
		return nil
	})

	// 等待所有数据库查询完成
	if err := eg.Wait(); err != nil {
		return nil, 0, fmt.Errorf("查询持有者数据失败: %w", err)
	}

	if len(holders) == 0 {
		return []*HolderDetailDTO{}, 0, nil
	}

	// 2. 组装最终的 DTO 列表，并进行计算
	results := make([]*HolderDetailDTO, 0, len(holders))
	for _, holder := range holders {
		// 计算持股比例
		var percentageStr string
		if totalOptionShares > 0 && holder.TotalHolding > 0 {
			percentage := (float64(holder.TotalHolding) / float64(totalOptionShares)) * 100
			percentageStr = fmt.Sprintf("%.2f%%", percentage)
		} else {
			percentageStr = "0.00%"
		}

		// 计算当前价值
		holdingDecimal := decimal.NewFromUint64(holder.TotalHolding)
		currentValue := holdingDecimal.Mul(latestPrice)

		dto := &HolderDetailDTO{
			UserID:            holder.UserID,
			Username:          holder.Username,
			TotalHolding:      holder.TotalHolding,
			HoldingPercentage: percentageStr,
			CurrentValue:      currentValue.StringFixed(2), // 格式化为两位小数的字符串
		}
		results = append(results, dto)
	}

	return results, totalHolders, nil
}
