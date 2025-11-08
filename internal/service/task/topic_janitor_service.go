package task

import (
	"context"
	"errors"
	"fmt"
	"github.com/hashrace/bet-server/internal/app/constant"
	"github.com/hashrace/bet-server/internal/dao"
	"github.com/hashrace/bet-server/internal/model/entity"
	"github.com/hashrace/bet-server/internal/service/core"
	"github.com/hashrace/bet-server/internal/trader/engine"
	"github.com/hashrace/bet-server/pkg/common"
	"github.com/shopspring/decimal"
	"go.uber.org/zap"
	"gorm.io/gorm"
	"math/rand"
	"regexp"
	"strconv"
	"time"
)

// TopicJanitorService 定义了话题自动化管理服务的接口
type TopicJanitorService interface {
	// CreateTopicFromTemplate 从模板创建一个新话题
	CreateTopicFromTemplate(ctx context.Context) error
	// CloseDueTopics 关闭到期的话题
	CloseDueTopics(ctx context.Context) error
	// ResolveClosedTopics 结算已关闭的话题
	ResolveClosedTopics(ctx context.Context) error
}

type topicJanitorService struct {
	logger                *zap.Logger
	db                    *gorm.DB
	engine                *engine.Engine
	topicRepo             dao.TopicRepository
	topicOptionRepo       dao.TopicOptionRepository
	topicTemplateRepo     dao.TopicTemplateRepository
	userShareRepo         dao.UserShareRepository
	orderRepo             dao.OrderRepository
	transactionService    core.TransactionService
	orderExecutionService core.OrderExecutionService
	reconciliationService ReconciliationService
}

// NewTopicJanitorService 构造函数
func NewTopicJanitorService(
	logger *zap.Logger,
	db *gorm.DB,
	engine *engine.Engine,
	topicRepo dao.TopicRepository,
	topicOptionRepo dao.TopicOptionRepository,
	topicTemplateRepo dao.TopicTemplateRepository,
	orderRepo dao.OrderRepository,
	userShareRepo dao.UserShareRepository,
	transactionService core.TransactionService,
	orderExecutionService core.OrderExecutionService,
	reconciliationService ReconciliationService,
) TopicJanitorService {
	return &topicJanitorService{
		logger:                logger,
		db:                    db,
		engine:                engine,
		topicRepo:             topicRepo,
		topicOptionRepo:       topicOptionRepo,
		topicTemplateRepo:     topicTemplateRepo,
		orderRepo:             orderRepo,
		userShareRepo:         userShareRepo,
		transactionService:    transactionService,
		orderExecutionService: orderExecutionService,
		reconciliationService: reconciliationService,
	}
}

// CreateTopicFromTemplate 遍历所有父模板创建新话题，并增加每日一次的幂等性检查
func (s *topicJanitorService) CreateTopicFromTemplate(ctx context.Context) error {
	// 1. 幂等性检查：检查今天是否已经创建过任何父话题，如果创建过，则整个任务跳过
	now := time.Now()
	startOfDay := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())

	var count int64
	err := s.db.WithContext(ctx).Model(&entity.Topic{}).
		Where("pid = ? AND created_at >= ?", 0, startOfDay).
		Count(&count).Error

	if err != nil {
		return fmt.Errorf("检查当天是否已创建话题时出错: %w", err)
	}
	if count > 0 {
		s.logger.Info("今天的自动话题已经生成过，任务跳过。")
		return nil
	}

	// 2. 获取所有可用的父模板
	allParentTemplates, err := s.topicTemplateRepo.FindAllActiveParents(ctx)
	if err != nil {
		return fmt.Errorf("查询所有父话题模板失败: %w", err)
	}
	if len(allParentTemplates) == 0 {
		s.logger.Warn("自动创建话题任务中止：父模板库为空或均未启用")
		return nil
	}

	s.logger.Info("开始遍历父模板创建话题", zap.Int("template_count", len(allParentTemplates)))

	// 3. 遍历每一个父模板，并为每个模板单独执行创建逻辑
	for _, template := range allParentTemplates {

		// 构建并设置 CategoryTree
		var categoryTree string
		if template.CategoryID > 0 {
			categoryTree = fmt.Sprintf("/%d/%d", *template.CategoryPID, template.CategoryID)
		} else {
			categoryTree = fmt.Sprintf("/%d", template.CategoryPID)
		}

		// 为每个模板的创建过程使用独立的数据库事务
		err := s.db.Transaction(func(tx *gorm.DB) error {
			end := now.Add(time.Duration(template.DefaultDurationHours) * time.Hour)
			startTimestamp := common.Timestamp(now)
			endTimestamp := common.Timestamp(end)

			// --- A. 如果是 SINGLE 类型：创建单个可交易话题 ---
			if template.TopicType == entity.TopicTypeSingle {
				description := s.processTemplatePlaceholders(template.DescriptionTemplate)

				singleTopic := &entity.Topic{
					Pid:          0,
					CategoryPID:  template.CategoryPID,
					CategoryID:   template.CategoryID,
					CategoryTree: &categoryTree,
					Title:        s.processTemplatePlaceholders(template.TitleTemplate),
					Description:  &description,
					Status:       entity.TopicStatusOpen,
					Type:         entity.TopicTypeSingle,
					Start:        &startTimestamp,
					End:          &endTimestamp,
				}
				createdTopic, err := s.topicRepo.CreateInTransaction(ctx, tx, singleTopic)
				if err != nil {
					return fmt.Errorf("创建 SINGLE 类型话题失败: %w", err)
				}
				_, err = s.createOptionsForTopic(ctx, tx, createdTopic.ID)
				if err != nil {
					return fmt.Errorf("为 SINGLE 话题 #%d 创建选项失败: %w", createdTopic.ID, err)
				}
				s.logger.Info("SINGLE 类型话题创建成功", zap.Uint64("templateId", template.ID), zap.Uint64("topicId", createdTopic.ID))
				return nil
			}

			// --- B. 如果是 MULTIPLE 类型：创建父话题和多个子话题 ---
			if template.TopicType == entity.TopicTypeMultiple {
				parentTopic := &entity.Topic{
					CategoryID:   template.CategoryID,
					CategoryPID:  template.CategoryPID,
					CategoryTree: &categoryTree,
					Title:        s.processTemplatePlaceholders(template.TitleTemplate),
					Status:       entity.TopicStatusOpen,
					Type:         entity.TopicTypeMultiple,
					Start:        &startTimestamp,
					End:          &endTimestamp,
				}
				createdParentTopic, err := s.topicRepo.CreateInTransaction(ctx, tx, parentTopic)
				if err != nil {
					return fmt.Errorf("创建 MULTIPLE 类型父话题失败: %w", err)
				}
				subTemplates, err := s.topicTemplateRepo.FindChildrenByParentID(ctx, template.ID)
				if err != nil {
					return fmt.Errorf("查询子话题模板失败: %w", err)
				}
				if len(subTemplates) == 0 {
					return errors.New("MULTIPLE 类型的父模板缺少子模板")
				}
				for _, subTpl := range subTemplates {
					description := s.processTemplatePlaceholders(subTpl.DescriptionTemplate)
					childTopic := &entity.Topic{
						Pid:          createdParentTopic.ID,
						CategoryPID:  template.CategoryPID,
						CategoryID:   template.CategoryID,
						CategoryTree: &categoryTree,
						Title:        s.processTemplatePlaceholders(subTpl.TitleTemplate),
						Description:  &description,
						Status:       entity.TopicStatusOpen,
						Type:         entity.TopicTypeNone,
						Start:        &startTimestamp,
						End:          &endTimestamp,
					}
					createdChildTopic, err := s.topicRepo.CreateInTransaction(ctx, tx, childTopic)
					if err != nil {
						return fmt.Errorf("创建子话题 '%s' 失败: %w", childTopic.Title, err)
					}
					_, err = s.createOptionsForTopic(ctx, tx, createdChildTopic.ID)
					if err != nil {
						return fmt.Errorf("为子话题 #%d 创建选项失败: %w", createdChildTopic.ID, err)
					}
				}
				s.logger.Info("MULTIPLE 类型话题组创建成功", zap.Uint64("templateId", template.ID), zap.Uint64("parentTopicId", createdParentTopic.ID))
				return nil
			}
			return fmt.Errorf("未知的父模板类型: %s", template.TopicType)
		})

		// 如果当前模板的事务失败，记录错误并继续处理下一个模板
		if err != nil {
			s.logger.Error("根据模板创建话题失败，已回滚当前模板的操作",
				zap.Uint64("templateId", template.ID),
				zap.String("templateTitle", template.TitleTemplate),
				zap.Error(err),
			)
		}
	}

	return nil
}

// createOptionsForTopic 用于为话题创建“是/否”选项
func (s *topicJanitorService) createOptionsForTopic(ctx context.Context, tx *gorm.DB, topicID uint64) ([]string, error) {
	yesOption := &entity.TopicOption{
		TopicID: topicID,
		Type:    entity.OptionTypeYes,
		Text:    "是",
		Status:  entity.OptionSettlementStatusWaiting,
	}
	noOption := &entity.TopicOption{
		TopicID: topicID,
		Type:    entity.OptionTypeNo,
		Text:    "否",
		Status:  entity.OptionSettlementStatusWaiting,
	}

	//生成 market_symbol
	yesOption.MarketSymbol = fmt.Sprintf("%d_%d", topicID, yesOption.Type)
	noOption.MarketSymbol = fmt.Sprintf("%d_%d", topicID, noOption.Type)

	if _, err := s.topicOptionRepo.CreateInTransaction(ctx, tx, yesOption); err != nil {
		return nil, err
	}
	if _, err := s.topicOptionRepo.CreateInTransaction(ctx, tx, noOption); err != nil {
		return nil, err
	}

	// 如果成功，返回包含两个新 market_symbol 的切片和 nil 错误
	newSymbols := []string{yesOption.MarketSymbol, noOption.MarketSymbol}
	return newSymbols, nil
}

// processTemplatePlaceholders 处理模板中的占位符，例如 [RAND_INT_100_200] 和 [DATE_2006-01-02]
func (s *topicJanitorService) processTemplatePlaceholders(template string) string {
	processedString := template

	// --- 处理 [RAND_INT_min_max] 占位符 ---
	reRandInt := regexp.MustCompile(`\[RAND_INT_(\d+)_(\d+)]`)
	source := rand.NewSource(time.Now().UnixNano())
	rng := rand.New(source)
	processedString = reRandInt.ReplaceAllStringFunc(processedString, func(match string) string {
		parts := reRandInt.FindStringSubmatch(match)
		if len(parts) == 3 {
			min, _ := strconv.Atoi(parts[1])
			max, _ := strconv.Atoi(parts[2])
			if min <= max {
				randNum := rng.Intn(max-min+1) + min
				return strconv.Itoa(randNum)
			}
		}
		return match
	})

	// --- 处理 [DATE_FormatString] 占位符 ---
	reDate := regexp.MustCompile(`\[DATE_([^\]]+)]`)
	now := time.Now()
	processedString = reDate.ReplaceAllStringFunc(processedString, func(match string) string {
		parts := reDate.FindStringSubmatch(match)
		if len(parts) == 2 {
			formatLayout := parts[1]
			return now.Format(formatLayout)
		}
		// 如果格式不正确，返回原始占位符
		return match
	})

	return processedString
}

// CloseDueTopics 扫描并关闭到期的话题
func (s *topicJanitorService) CloseDueTopics(ctx context.Context) error {
	var topicsToClose []*entity.Topic

	// GORM 在处理 Where 条件时，会正确处理 time.Time 类型与数据库时间类型的比较
	err := s.db.WithContext(ctx).
		Model(&entity.Topic{}).
		Where("status = ? AND end < ?", entity.TopicStatusOpen, time.Now()).
		Find(&topicsToClose).Error
	if err != nil {
		return fmt.Errorf("查询到期话题失败: %w", err)
	}

	if len(topicsToClose) == 0 {
		return nil
	}

	topicIDs := make([]uint64, len(topicsToClose))
	for i, topic := range topicsToClose {
		topicIDs[i] = topic.ID
	}

	result := s.db.WithContext(ctx).Model(&entity.Topic{}).
		Where("id IN ?", topicIDs).
		Update("status", entity.TopicStatusClosed)

	if result.Error != nil {
		return fmt.Errorf("批量关闭到期话题失败: %w", result.Error)
	}

	s.logger.Info("成功关闭到期话题", zap.Int64("count", result.RowsAffected), zap.Any("topicIDs", topicIDs))
	return nil
}

// ResolveClosedTopics 结算所有已关闭的可交易话题（包括子话题和SINGLE话题）
func (s *topicJanitorService) ResolveClosedTopics(ctx context.Context) error {
	var topicsToResolve []*entity.Topic

	// 查询所有可交易的、已关闭的话题
	// 条件 1: 是子话题 (pid != 0 AND type = 'NONE')
	// 条件 2: 是 SINGLE 类型的父话题 (pid = 0 AND type = 'SINGLE')
	err := s.db.WithContext(ctx).
		Preload("Options").
		Where("status = ?", entity.TopicStatusClosed).
		Where("(pid != ? AND type = ?) OR (pid = ? AND type = ?)",
			0, entity.TopicTypeNone, 0, entity.TopicTypeSingle).
		Limit(10).
		Find(&topicsToResolve).Error

	if err != nil {
		return fmt.Errorf("查询待结算话题失败: %w", err)
	}

	if len(topicsToResolve) == 0 {
		return nil
	}

	for _, topic := range topicsToResolve {
		// 将话题状态更新为 RESOLVING，防止重复处理
		if err := s.db.WithContext(ctx).Model(topic).Update("status", entity.TopicStatusResolving).Error; err != nil {
			s.logger.Error("更新话题为RESOLVING失败", zap.Uint64("topicId", topic.ID), zap.Error(err))
			continue
		}

		// 执行单个话题的结算（这部分逻辑无需改动，可以复用）
		go func(t *entity.Topic) {
			err := s.settleSingleTopic(context.Background(), t)
			if err != nil {
				s.logger.Error("结算话题失败，将由下次任务重试", zap.Uint64("topicId", t.ID), zap.Error(err))
			}
		}(topic)
	}
	return nil
}

// settleSingleTopic 完整地结算单个话题，包含撤单、派彩、更新状态等所有逻辑
func (s *topicJanitorService) settleSingleTopic(ctx context.Context, topic *entity.Topic) error {
	// 前置检查
	if len(topic.Options) < 2 {
		s.logger.Error("话题选项不足，无法结算", zap.Uint64("topicId", topic.ID))
		// 直接将话题状态更新为Closed，避免任务重试
		return s.topicRepo.UpdateStatusInTx(ctx, s.db, topic.ID, entity.TopicStatusClosed)
	}

	// 1. 随机判定赢家并获取输家
	source := rand.NewSource(time.Now().UnixNano())
	rng := rand.New(source)
	winnerOption := topic.Options[rng.Intn(len(topic.Options))]
	loserOption, err := s.topicOptionRepo.FindOppositeOption(ctx, topic.ID, winnerOption.ID)
	if err != nil {
		return fmt.Errorf("查找对立选项失败: %w", err)
	}

	// 2. 在一个数据库事务中完成所有操作
	return s.db.Transaction(func(tx *gorm.DB) error {

		// 2.1 清盘：系统性撤销所有与该话题相关的未完成订单
		openOrders, err := s.orderRepo.FindAllOpenOrdersByTopicID(ctx, tx, topic.ID)
		if err != nil {
			return fmt.Errorf("结算时查找未完成订单失败: %w", err)
		}

		if len(openOrders) > 0 {
			s.logger.Info("话题结算清盘：发现未完成订单，开始系统撤单", zap.Uint64("topicId", topic.ID), zap.Int("count", len(openOrders)))
			for _, order := range openOrders {
				// 调用内部撤单方法，isSystemCancel 设置为 true
				err := s.orderExecutionService.CancelOrderInternal(ctx, tx, 0, order.ID, true)
				if err != nil {
					// 如果撤单失败，回滚整个结算事务，保证数据一致性
					return fmt.Errorf("系统撤销订单 #%d 失败: %w", order.ID, err)
				}
			}
		}

		// 2.2 查找所有未结算的赢家和输家持仓
		// 此时所有资产均已解冻，可以准确获取最终持仓
		winningShares, err := s.userShareRepo.FindAllUnsettledByOptionID(ctx, winnerOption.ID)
		if err != nil {
			return fmt.Errorf("查找赢家持仓失败: %w", err)
		}
		losingShares, err := s.userShareRepo.FindAllUnsettledByOptionID(ctx, loserOption.ID)
		if err != nil {
			return fmt.Errorf("查找输家持仓失败: %w", err)
		}

		// 2.3 处理赢家：上分并更新持仓状态
		for _, share := range winningShares {
			totalHoldings := share.Quantity + share.FrozenQuantity
			if totalHoldings > 0 {
				payoutAmount := decimal.NewFromUint64(totalHoldings)
				txReq := &core.AddTransactionRequest{
					PartnerID:           share.PartnerID,
					TriggerUserID:       share.UserID,
					TriggerUserUID:      &share.UID,
					TriggerUserUsername: &share.Username,
					TypeCode:            entity.TransactionTypeCodeSettleCredit,
					Amount:              payoutAmount,
					Currency:            constant.CURRENCY,
					RefID:               share.ID, // 关联到具体的 user_shares 记录
					RefType:             "user_shares_settle",
					Notes:               &[]string{fmt.Sprintf("话题 #%d 持仓 #%d 结算盈利", topic.ID, share.ID)}[0],
				}
				if _, err := s.transactionService.AddTransactionInTx(ctx, tx, txReq); err != nil {
					return fmt.Errorf("为用户 %d 派彩失败: %w", share.UserID, err)
				}

				// 更新持仓记录的结算状态、利润，并将可用/冻结清零
				if err := s.userShareRepo.UpdateSettlementResultInTx(ctx, tx, share.ID, entity.SettlementShareStatusWin, payoutAmount); err != nil {
					return fmt.Errorf("更新赢家 #%d 持仓状态失败: %w", share.ID, err)
				}
			}
		}

		// 2.4 处理输家：仅更新持仓状态
		for _, share := range losingShares {
			// 更新持仓记录的结算状态为输，利润为0，并将可用/冻结清零
			if err := s.userShareRepo.UpdateSettlementResultInTx(ctx, tx, share.ID, entity.SettlementShareStatusLose, decimal.Zero); err != nil {
				return fmt.Errorf("更新输家 #%d 持仓状态失败: %w", share.ID, err)
			}
		}

		// 2.5 更新话题最终状态
		if err := s.topicRepo.UpdateSettlementResultInTx(ctx, tx, topic.ID, winnerOption.ID, entity.TopicStatusResolved); err != nil {
			return fmt.Errorf("更新话题为RESOLVED失败: %w", err)
		}

		// 2.6 检查并更新父话题的状态
		if err := s.updateParentTopicStatus(ctx, tx, topic); err != nil {
			return fmt.Errorf("更新父话题状态失败: %w", err)
		}

		s.logger.Info("话题结算成功", zap.Uint64("topicId", topic.ID), zap.Uint64("winOptionId", winnerOption.ID), zap.Int("winnersCount", len(winningShares)))

		// 2.7 更新成功后启动对账功能
		go s.reconciliationService.CheckTopicRealtime(context.Background(), topic.ID)
		return nil
	})
}

// updateParentTopicStatus 在子话题结算后，检查并更新其父话题的状态
func (s *topicJanitorService) updateParentTopicStatus(ctx context.Context, tx *gorm.DB, childTopic *entity.Topic) error {
	// 如果没有父话题，则直接返回
	if childTopic.Pid == 0 {
		return nil
	}

	// 查找父话题
	parentTopic, err := s.topicRepo.FindByIDInTx(ctx, tx, childTopic.Pid)
	if err != nil {
		// 如果父话题未找到，记录警告但不要返回错误，以免影响主流程
		s.logger.Warn("结算子话题后未找到其父话题", zap.Uint64("childTopicId", childTopic.ID), zap.Uint64("parentId", childTopic.Pid))
		return nil
	}

	// 如果父话题已经是最终状态，则无需更新
	if parentTopic.Status == entity.TopicStatusResolved || parentTopic.Status == entity.TopicStatusCanceled {
		return nil
	}

	// 对于 SINGLE 类型的父话题，其状态和结果与子话题完全同步
	if parentTopic.Type == entity.TopicTypeSingle {
		s.logger.Info("开始同步SINGLE类型父话题的状态", zap.Uint64("parentId", parentTopic.ID))
		return s.topicRepo.UpdateSettlementResultInTx(ctx, tx, parentTopic.ID, *childTopic.WinOptionID, entity.TopicStatusResolved)
	}

	// 对于 MULTIPLE 类型的父话题，需要检查其下所有子话题是否都已结算
	if parentTopic.Type == entity.TopicTypeMultiple {
		var totalChildren int64
		var resolvedChildren int64

		// 统计总的子话题数量
		if err := tx.Model(&entity.Topic{}).Where("pid = ?", parentTopic.ID).Count(&totalChildren).Error; err != nil {
			return fmt.Errorf("统计父话题 #%d 的子话题总数失败: %w", parentTopic.ID, err)
		}

		// 统计已结算的子话题数量
		if err := tx.Model(&entity.Topic{}).Where("pid = ? AND status = ?", parentTopic.ID, entity.TopicStatusResolved).Count(&resolvedChildren).Error; err != nil {
			return fmt.Errorf("统计父话题 #%d 的已结算子话题数失败: %w", parentTopic.ID, err)
		}

		// 如果所有子话题都已结算，则更新父话题状态为 RESOLVED
		if totalChildren > 0 && totalChildren == resolvedChildren {
			s.logger.Info("MULTIPLE类型父话题的所有子话题均已结算，开始同步状态", zap.Uint64("parentId", parentTopic.ID))
			// MULTIPLE 类型的父话题没有胜出选项，只更新状态
			return s.topicRepo.UpdateStatusInTx(ctx, tx, parentTopic.ID, entity.TopicStatusResolved)
		}
	}

	return nil
}
