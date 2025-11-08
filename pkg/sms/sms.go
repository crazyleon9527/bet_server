// 文件路径: pkg/sms/sms.go
package sms

import (
	"context"
	"go.uber.org/zap"
)

// SmsService 定义了短信服务需要实现的方法
type SmsService interface {
	SendBindCode(ctx context.Context, toPhone, code string) error
}

// mockSmsService 是 SmsService 的一个模拟实现
type mockSmsService struct {
	logger *zap.Logger
}

// NewMockSmsService 是 mockSmsService 的构造函数
func NewMockSmsService(logger *zap.Logger) SmsService {
	return &mockSmsService{logger: logger}
}

// SendBindCode 只会在日志中打印短信内容
func (s *mockSmsService) SendBindCode(ctx context.Context, toPhone, code string) error {
	s.logger.Info("正在向用户发送手机绑定验证码 (模拟)",
		zap.String("to_phone", toPhone),
		zap.String("code", code),
	)
	return nil
}
