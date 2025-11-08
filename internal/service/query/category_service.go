package query

import (
	"context"
	"sort"

	"github.com/hashrace/bet-server/internal/dao"
	"github.com/hashrace/bet-server/internal/model/entity"
)

// CategoryService 定义了分类服务的接口
type CategoryService interface {
	// ListActive 获取所有状态为启用的分类
	ListActive(ctx context.Context) ([]*entity.TopicCategory, error)
}

// categoryService 是 CategoryService 的实现
type categoryService struct {
	categoryRepo dao.TopicCategoryRepository
}

// NewCategoryService 的构造函数
func NewCategoryService(categoryRepo dao.TopicCategoryRepository) CategoryService {
	return &categoryService{categoryRepo: categoryRepo}
}

// ListActive 实现了获取启用分类的业务逻辑
func (s *categoryService) ListActive(ctx context.Context) ([]*entity.TopicCategory, error) {
	// 1. 从 DAO 获取所有启用的分类（扁平列表）
	allCategories, err := s.categoryRepo.FindAllActive(ctx)
	if err != nil {
		return nil, err
	}

	// 2. 创建一个 map 用于快速查找，并初始化一个用于存放根节点的切片
	categoryMap := make(map[uint64]*entity.TopicCategory)
	var rootCategories []*entity.TopicCategory

	// 3. 第一次遍历，将所有分类放入 map
	for _, category := range allCategories {
		categoryMap[category.ID] = category
	}

	// 4. 第二次遍历，构建树状结构
	for _, category := range allCategories {
		if category.ParentID == 0 {
			// 如果是根节点，直接放入 rootCategories
			rootCategories = append(rootCategories, category)
		} else {
			// 如果是子节点，找到它的父节点并把自己加进去
			if parent, ok := categoryMap[category.ParentID]; ok {
				parent.Children = append(parent.Children, category)
			}
		}
	}

	// 5.添加排序逻辑：对根节点排序
	sort.Slice(rootCategories, func(i, j int) bool {
		return rootCategories[i].Sort > rootCategories[j].Sort
	})

	// 对每个节点的子节点排序
	for _, category := range categoryMap {
		if len(category.Children) > 0 {
			sort.Slice(category.Children, func(i, j int) bool {
				return category.Children[i].Sort > category.Children[j].Sort
			})
		}
	}

	return rootCategories, nil
}
