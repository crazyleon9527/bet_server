package query

import (
	"context"
	"errors"

	"github.com/hashrace/bet-server/internal/dao"
	"github.com/hashrace/bet-server/internal/model/entity"
	"gorm.io/gorm"
)

// FavoriteTopicDTO 定义了返回给前端的收藏话题的数据结构
type FavoriteTopicDTO struct {
	ID    uint64 `json:"id"`
	Title string `json:"title"`
}

// FavoriteService defines the interface for the favorite service.
type FavoriteService interface {
	FavoriteTopic(ctx context.Context, userID, topicID uint64) error
	UnfavoriteTopic(ctx context.Context, userID, topicID uint64) error
}

type favoriteService struct {
	favRepo dao.UserTopicFavoriteRepository
}

// NewFavoriteService creates a new FavoriteService.
func NewFavoriteService(favRepo dao.UserTopicFavoriteRepository) FavoriteService {
	return &favoriteService{favRepo: favRepo}
}

// FavoriteTopic handles the business logic for favouring a topic.
func (fs *favoriteService) FavoriteTopic(ctx context.Context, userID, topicID uint64) error {
	// 1. Find if a record already exists.
	existingFav, err := fs.favRepo.FindByUserAndTopic(ctx, userID, topicID)
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		// A real database error occurred.
		return err
	}

	if existingFav != nil {
		// 2. If the record exists and is inactive, update it to active.
		if existingFav.Status == entity.FavoriteStatusInactive {
			existingFav.Status = entity.FavoriteStatusActive
			return fs.favRepo.Update(ctx, existingFav)
		}
		// If it's already active, do nothing and return success.
		return nil
	}

	// 3. If the record does not exist, create a new one.
	newFav := &entity.UserTopicFavorite{
		UserID:  userID,
		TopicID: topicID,
		Status:  entity.FavoriteStatusActive,
	}
	_, err = fs.favRepo.Create(ctx, newFav)
	return err
}

// UnfavoriteTopic handles the business logic for unfavoriting a topic.
func (fs *favoriteService) UnfavoriteTopic(ctx context.Context, userID, topicID uint64) error {
	// 1. Find the record.
	existingFav, err := fs.favRepo.FindByUserAndTopic(ctx, userID, topicID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			// If the record doesn't exist, there's nothing to do.
			return nil
		}
		return err
	}

	// 2. If the record exists and is active, update it to inactive.
	if existingFav.Status == entity.FavoriteStatusActive {
		existingFav.Status = entity.FavoriteStatusInactive
		return fs.favRepo.Update(ctx, existingFav)
	}

	// If it's already inactive, do nothing.
	return nil
}
