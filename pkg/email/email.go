package email

import (
	"context"
	"go.uber.org/zap"
)

// EmailService 定义了邮件服务需要实现的方法
type EmailService interface {
	SendPasswordResetToken(ctx context.Context, toEmail, token string) error
}

// mockEmailService 是 EmailService 的一个模拟实现
type mockEmailService struct {
	logger *zap.Logger
}

// NewMockEmailService 是 mockEmailService 的构造函数
func NewMockEmailService(logger *zap.Logger) EmailService {
	return &mockEmailService{logger: logger}
}

// SendPasswordResetToken 只会在日志中打印邮件内容
func (s *mockEmailService) SendPasswordResetToken(ctx context.Context, toEmail, token string) error {
	// 在生产环境中，这里会是调用真实邮件服务商 API 的代码
	s.logger.Info("正在向用户发送密码重置邮件 (模拟)",
		zap.String("to_email", toEmail),
		zap.String("token", token),
		zap.String("reset_link", "http://your-frontend-url/resetPassword?token="+token),
	)

	// 假设邮件总是发送成功
	return nil
}
