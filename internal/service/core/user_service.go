package core

import (
	"context"
	"errors"
	"fmt"

	"github.com/hashrace/bet-server/pkg/sms"

	"github.com/hashrace/bet-server/internal/dao"
	"github.com/hashrace/bet-server/internal/model/entity"
	"github.com/hashrace/bet-server/pkg/email"
	"github.com/hashrace/bet-server/pkg/jwt"
	"github.com/hashrace/bet-server/pkg/logger"
	"github.com/redis/go-redis/v9"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

type RegisterReq struct {
	UID       uint64
	Username  string
	Nickname  string
	PartnerID uint64
	Email     string
	Password  string
}

type LoginReq struct {
	Email    string
	Password string
}

// UserService 接口
type UserService interface {
	Info(ctx context.Context, userID uint64) (*entity.User, error)
	FindOrCreateByClaims(ctx context.Context, claims *jwt.CustomClaims) (*entity.User, error)
	LoginOrRegisterByPartner(ctx context.Context, dto *PartnerUserDTO) (*entity.User, error)
}

// PartnerUserDTO 一个 DTO 用于 S2S 认证时传递用户信息
type PartnerUserDTO struct {
	PartnerID uint64
	UID       uint64
	Username  string
	Nickname  string
	Avatar    string
}

// userService 结构体
type userService struct {
	db           *gorm.DB
	redis        redis.Cmdable
	emailService email.EmailService
	smsService   sms.SmsService
	userRepo     dao.UserRepository
	jwt          *jwt.JWT
}

// NewUserService 的构造函数
func NewUserService(db *gorm.DB, redis redis.Cmdable, emailService email.EmailService, smsService sms.SmsService, userRepo dao.UserRepository, jwt *jwt.JWT) UserService {
	return &userService{
		db:           db,
		redis:        redis,
		emailService: emailService,
		smsService:   smsService,
		userRepo:     userRepo,
		jwt:          jwt,
	}
}

func (s *userService) Info(ctx context.Context, userID uint64) (*entity.User, error) {
	user, err := s.userRepo.FindByID(ctx, userID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, errors.New("用户不存在")
		}
		return nil, err
	}
	return user, nil
}

// FindOrCreateByClaims 检查用户是否存在，如果不存在则使用 Claims 中的信息创建
func (s *userService) FindOrCreateByClaims(ctx context.Context, claims *jwt.CustomClaims) (*entity.User, error) {
	// 1. 尝试通过 UserID 查找用户
	user, err := s.userRepo.FindByID(ctx, claims.UserID)
	if err != nil {
		// 2. 如果错误不是 "记录未找到"，则是一个意外的数据库错误，直接返回
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, err
		}

		// 3. 如果错误是 "记录未找到"，说明是新用户，我们根据 Claims 创建
		newUser := &entity.User{
			Username:  claims.Username,
			Nickname:  claims.Nickname,
			PartnerID: claims.PartnerID,
			UserType:  entity.UserTypeNormal,
			Status:    entity.UserStatusActive,
		}
		// 强制设定主键 ID，使其与 platform 服务一致
		newUser.ID = claims.UserID

		// 4. 调用 DAO 创建用户
		if _, createErr := s.userRepo.Create(ctx, newUser); createErr != nil {
			return nil, createErr
		}

		// 5. 返回新创建的用户
		return newUser, nil
	}

	// 6. 如果用户已存在，直接返回找到的用户
	return user, nil
}

// LoginOrRegisterByPartner 登录或注册接入商用户
func (s *userService) LoginOrRegisterByPartner(ctx context.Context, dto *PartnerUserDTO) (*entity.User, error) {
	// 尝试根据 partner_id 和 uid 查找用户
	user, err := s.userRepo.GetByPartnerAndUID(ctx, dto.PartnerID, dto.UID)
	if err != nil {
		// 如果用户不存在，则自动创建
		if errors.Is(err, gorm.ErrRecordNotFound) {
			logger.Info(ctx, "S2S: 用户不存在，将自动注册", zap.Uint64("partnerId", dto.PartnerID), zap.Uint64("uid", dto.UID))

			// 准备注册新用户的信息
			newUser := &entity.User{
				PartnerID: dto.PartnerID,
				UID:       dto.UID,
				Username:  dto.Username,
				Nickname:  dto.Nickname,
				Status:    entity.UserStatusActive, // S2S 注册的用户默认为激活状态
			}

			// 调用已有的 CreateUser 方法来处理创建逻辑
			createdUser, createErr := s.userRepo.Create(ctx, newUser)
			if createErr != nil {
				return nil, fmt.Errorf("自动注册新用户失败: %w", createErr)
			}
			return createdUser, nil
		}
		// 如果是其他数据库错误
		return nil, fmt.Errorf("查找接入商用户失败: %w", err)
	}

	// 如果用户已存在，直接返回用户信息
	logger.Info(ctx, "S2S: 用户已存在，直接登录", zap.Uint64("userId", user.ID))
	return user, nil
}
