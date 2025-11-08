package task

import (
	"context"
	"errors"
	"fmt"
	"github.com/hashrace/bet-server/internal/dao"
	"github.com/hashrace/bet-server/internal/model/entity"
	"github.com/hashrace/bet-server/internal/service/core"
	"github.com/shopspring/decimal"
	"go.uber.org/zap"
	"gorm.io/gorm"
	"time"
)

// ReconciliationService 定义了对账服务的接口
type ReconciliationService interface {
	// CheckLastDay 执行过去24小时的例行对账
	CheckLastDay(ctx context.Context)
	// CheckTopicRealtime 在话题结算后立即执行实时对账
	CheckTopicRealtime(ctx context.Context, topicID uint64)
}

type reconciliationService struct {
	logger               *zap.Logger
	db                   *gorm.DB
	topicRepo            dao.TopicRepository
	tradeRepo            dao.TradeRepository
	transactionRepo      dao.TransactionRepository
	userShareLedgerRepo  dao.UserShareLedgerRepository
	partnerRepo          dao.PartnerRepository
	partnerConfigService core.PartnerConfigService
}

// NewReconciliationService 构造函数
func NewReconciliationService(
	logger *zap.Logger,
	db *gorm.DB,
	topicRepo dao.TopicRepository,
	tradeRepo dao.TradeRepository,
	transactionRepo dao.TransactionRepository,
	userShareLedgerRepo dao.UserShareLedgerRepository,
	partnerRepo dao.PartnerRepository,
	partnerConfigService core.PartnerConfigService,
) ReconciliationService {
	return &reconciliationService{
		logger:               logger,
		db:                   db,
		topicRepo:            topicRepo,
		tradeRepo:            tradeRepo,
		transactionRepo:      transactionRepo,
		userShareLedgerRepo:  userShareLedgerRepo,
		partnerRepo:          partnerRepo,
		partnerConfigService: partnerConfigService,
	}
}

// CheckLastDay 执行过去24小时的数据对账
func (s *reconciliationService) CheckLastDay(ctx context.Context) {
	s.logger.Info("开始执行每日数据对账任务...")
	endTime := time.Now()
	startTime := endTime.Add(-24 * time.Hour)

	// 执行份额守恒检查
	s.checkShareConservation(ctx, startTime, endTime)

	// 执行手续费守恒检查
	s.checkFeeIntegrity(ctx, startTime, endTime)
	s.logger.Info("每日数据对账任务执行完毕。")
}

// CheckTopicRealtime 在话题结算后，立即对该话题进行实时对账
func (s *reconciliationService) CheckTopicRealtime(ctx context.Context, topicID uint64) {
	topic, err := s.topicRepo.FindByIDWithDetails(ctx, topicID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			s.logger.Warn("实时对账跳过：话题未找到", zap.Uint64("topicId", topicID))
			return
		}
		s.logger.Error("实时对账失败：查询话题信息出错", zap.Uint64("topicId", topicID), zap.Error(err))
		return
	}

	s.logger.Info("开始对已结算话题进行实时对账", zap.Uint64("topicId", topic.ID), zap.String("type", string(topic.Type)))

	// 根据话题类型执行不同对账逻辑
	switch topic.Type {
	case entity.TopicTypeSingle:
		// 如果是 SINGLE 类型，直接对它自身进行份额检查
		if topic.Status == entity.TopicStatusResolved {
			s.checkSingleTopicShareConservation(ctx, topic)
		}
	case entity.TopicTypeMultiple:
		// 如果是 MULTIPLE 类型，遍历其所有子话题进行份额检查
		for _, childTopic := range topic.Children {
			if childTopic.Status == entity.TopicStatusResolved {
				s.checkSingleTopicShareConservation(ctx, childTopic)
			}
		}
	default:
		s.logger.Warn("实时对账跳过：话题类型非 SINGLE 或 MULTIPLE", zap.Uint64("topicId", topic.ID), zap.String("type", string(topic.Type)))
	}
}

// checkShareConservation 检查指定时间段内所有已结算话题的份额守恒
func (s *reconciliationService) checkShareConservation(ctx context.Context, startTime, endTime time.Time) {
	topics, err := s.topicRepo.FindResolvedTopicsInPeriod(ctx, startTime, endTime)
	if err != nil {
		s.logger.Error("对账失败：查询已结算话题出错", zap.Error(err))
		return
	}

	for _, topic := range topics {
		s.checkSingleTopicShareConservation(ctx, topic)
	}
}

// checkSingleTopicShareConservation 是份额守恒检查的核心逻辑
func (s *reconciliationService) checkSingleTopicShareConservation(ctx context.Context, topic *entity.Topic) {
	if len(topic.Options) != 2 {
		return // 只检查二元选项话题
	}
	optionA_ID, optionB_ID := topic.Options[0].ID, topic.Options[1].ID

	totalSharesA, errA := s.userShareLedgerRepo.GetTotalShareChangeByOptionID(ctx, optionA_ID)
	totalSharesB, errB := s.userShareLedgerRepo.GetTotalShareChangeByOptionID(ctx, optionB_ID)

	if errA != nil || errB != nil {
		s.logger.Error("对账失败：查询选项总股数出错", zap.Uint64("topicId", topic.ID), zap.Error(errA), zap.Error(errB))
		return
	}

	if !totalSharesA.Equal(totalSharesB) {
		s.logger.Error("CRITICAL: 份额守恒检查失败！",
			zap.Uint64("topicId", topic.ID),
			zap.String("title", topic.Title),
			zap.Uint64("optionA_ID", optionA_ID),
			zap.String("optionA_TotalShares", totalSharesA.String()),
			zap.Uint64("optionB_ID", optionB_ID),
			zap.String("optionB_TotalShares", totalSharesB.String()),
		)
	}
}

// checkFeeIntegrity 检查指定时间段内所有租户的手续费是否守恒
func (s *reconciliationService) checkFeeIntegrity(ctx context.Context, startTime, endTime time.Time) {
	activePartners, err := s.partnerRepo.FindAllActive(ctx)
	if err != nil {
		s.logger.Error("对账失败：获取活跃租户列表出错", zap.Error(err))
		return
	}

	for _, partner := range activePartners {
		feeRate, err := s.partnerConfigService.GetTradeFeeRate(ctx, partner.ID)
		if err != nil {
			s.logger.Error("对账跳过：获取租户手续费率失败", zap.Uint64("partnerId", partner.ID), zap.Error(err))
			continue
		}

		trades, err := s.tradeRepo.FindAllByPartnerIDInPeriod(ctx, partner.ID, startTime, endTime)
		if err != nil {
			s.logger.Error("对账失败：查询租户成交记录出错", zap.Uint64("partnerId", partner.ID), zap.Error(err))
			continue
		}

		var theoreticalFees decimal.Decimal
		for _, trade := range trades {
			tradeValue := decimal.NewFromUint64(trade.Quantity).Mul(trade.Price)
			fee := tradeValue.Mul(feeRate)
			theoreticalFees = theoreticalFees.Add(fee)
		}

		actualFees, err := s.transactionRepo.GetTotalAmountByTypeAndPartnerInPeriod(ctx, entity.TransactionTypeCodeTradeFee, partner.ID, startTime, endTime)
		if err != nil {
			s.logger.Error("对账失败：查询租户手续费流水总额出错", zap.Uint64("partnerId", partner.ID), zap.Error(err))
			continue
		}

		if !theoreticalFees.Sub(actualFees).Abs().LessThan(decimal.NewFromFloat(1e-6)) {
			s.logger.Error("CRITICAL: 手续费守恒检查失败！",
				zap.String("period", fmt.Sprintf("%s to %s", startTime.String(), endTime.String())),
				zap.Uint64("partnerId", partner.ID),
				zap.String("theoreticalFees", theoreticalFees.StringFixed(6)),
				zap.String("actualFees", actualFees.StringFixed(6)),
			)
		}
	}
}
