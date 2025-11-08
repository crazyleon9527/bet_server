// Package logger provides a configured zap logger for the application.
package logger

import (
	"context"
	"fmt"
	"os"
	"time"

	rotatelogs "github.com/lestrrat-go/file-rotatelogs"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

type loggerKey struct{}

// CtxKey is a custom type for context keys to avoid collisions.
type CtxKey string

const (
	// TraceIDKey is the key used to store the trace ID in the context.
	TraceIDKey CtxKey = "trace_id"
)

// Options holds configuration for the logger.
type Options struct {
	LogDir       string // 日志文件存放目录
	InfoLogName  string // Info 日志文件名
	ErrorLogName string // Error 日志文件名
	LogLevel     string // 日志级别: debug, info, warn, error
	MaxAge       uint64 // 旧日志文件的最长保留天数
	RotationTime uint64 // 日志切割时间间隔（小时）
	IsDev        bool   // 是否为开发模式
}

// New 回传日志示例
func New(opts *Options) (*zap.Logger, error) {
	encoderConfig := zapcore.EncoderConfig{
		TimeKey:        "time",
		LevelKey:       "level",
		NameKey:        "logger",
		CallerKey:      "caller",
		MessageKey:     "msg",
		StacktraceKey:  "stacktrace",
		LineEnding:     zapcore.DefaultLineEnding,
		EncodeLevel:    zapcore.LowercaseLevelEncoder,
		EncodeTime:     zapcore.ISO8601TimeEncoder,
		EncodeDuration: zapcore.SecondsDurationEncoder,
		EncodeCaller:   zapcore.ShortCallerEncoder,
	}

	var level zapcore.Level
	if err := level.UnmarshalText([]byte(opts.LogLevel)); err != nil {
		level = zapcore.InfoLevel
	}

	infoWriter, err := rotatelogs.New(
		fmt.Sprintf("%s/%s-%%Y-%%m-%%d.log", opts.LogDir, opts.InfoLogName),
		rotatelogs.WithLinkName(fmt.Sprintf("%s/%s.log", opts.LogDir, opts.InfoLogName)),
		rotatelogs.WithMaxAge(time.Duration(opts.MaxAge)*24*time.Hour),
		rotatelogs.WithRotationTime(time.Duration(opts.RotationTime)*time.Hour),
	)
	if err != nil {
		return nil, fmt.Errorf("建立 info rotatelogs 失败: %w", err)
	}

	errorWriter, err := rotatelogs.New(
		fmt.Sprintf("%s/%s-%%Y-%%m-%%d.log", opts.LogDir, opts.ErrorLogName),
		rotatelogs.WithLinkName(fmt.Sprintf("%s/%s.log", opts.LogDir, opts.ErrorLogName)),
		rotatelogs.WithMaxAge(time.Duration(opts.MaxAge)*24*time.Hour),
		rotatelogs.WithRotationTime(time.Duration(opts.RotationTime)*time.Hour),
	)
	if err != nil {
		return nil, fmt.Errorf("建立 error rotatelogs 失败: %w", err)
	}

	infoCore := zapcore.NewCore(
		zapcore.NewJSONEncoder(encoderConfig),
		zapcore.AddSync(infoWriter),
		zap.LevelEnablerFunc(func(lvl zapcore.Level) bool { return lvl >= level }),
	)

	errorCore := zapcore.NewCore(
		zapcore.NewJSONEncoder(encoderConfig),
		zapcore.AddSync(errorWriter),
		zap.LevelEnablerFunc(func(lvl zapcore.Level) bool { return lvl >= zapcore.ErrorLevel }),
	)

	var core zapcore.Core
	if opts.IsDev {
		consoleEncoder := zapcore.NewConsoleEncoder(zap.NewDevelopmentEncoderConfig())
		consoleCore := zapcore.NewCore(consoleEncoder, zapcore.AddSync(os.Stdout), level)
		core = zapcore.NewTee(infoCore, errorCore, consoleCore)
	} else {
		core = zapcore.NewTee(infoCore, errorCore)
	}

	return zap.New(core, zap.AddCaller(), zap.AddCallerSkip(1)), nil
}

// ToContext 將 logger 存入 context
func ToContext(ctx context.Context, logger *zap.Logger) context.Context {
	return context.WithValue(ctx, loggerKey{}, logger)
}

// FromContext 從 context 中取出 logger
func FromContext(ctx context.Context) *zap.Logger {
	if l, ok := ctx.Value(loggerKey{}).(*zap.Logger); ok {
		return l
	}
	// 如果 context 中沒有，回傳一個無操作的 Logger，避免 nil panic
	return zap.NewNop()
}

// fromContext extracts common fields from the context, like trace_id.
func fromContext(ctx context.Context) []zap.Field {
	fields := make([]zap.Field, 0)
	if traceID, ok := ctx.Value(TraceIDKey).(string); ok && traceID != "" {
		fields = append(fields, zap.String(string(TraceIDKey), traceID))
	}
	return fields
}

// Info logs an info-level message.
func Info(ctx context.Context, msg string, fields ...zap.Field) {
	allFields := append(fromContext(ctx), fields...)
	FromContext(ctx).Info(msg, allFields...)
}

// Warn logs a warning-level message.
func Warn(ctx context.Context, msg string, fields ...zap.Field) {
	allFields := append(fromContext(ctx), fields...)
	FromContext(ctx).Warn(msg, allFields...)
}

// Error logs an error-level message.
func Error(ctx context.Context, msg string, fields ...zap.Field) {
	allFields := append(fromContext(ctx), fields...)
	FromContext(ctx).Error(msg, allFields...)
}

// Fatal logs a fatal-level message and then calls os.Exit(1).
func Fatal(ctx context.Context, msg string, fields ...zap.Field) {
	allFields := append(fromContext(ctx), fields...)
	FromContext(ctx).Fatal(msg, allFields...)
}
