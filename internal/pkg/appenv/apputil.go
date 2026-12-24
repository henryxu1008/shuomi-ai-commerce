// Package appenv provides current runtime logging composition.
package appenv

import (
	loggerPkg "github.com/henryxu1008/shuomi-ai-commerce/internal/runtimeinfra/logging"

	"github.com/sirupsen/logrus"
)

// =============================================================================
// 日志
// =============================================================================

// ComponentLoggers supplies the current Platform getter to runtime composition.
// Consumers receive this dependency; they never import appenv to look it up.
func ComponentLoggers() func(string) *logrus.Entry {
	return loggerPkg.GetGlobalLogger
}

// SetupLoggerWithLevel 以指定级别初始化全局日志管理器，返回底层 *logrus.Logger。
func SetupLoggerWithLevel(level string) *logrus.Logger {
	loggerPkg.InitGlobalLogger(&loggerPkg.LogConfig{
		Level:   level,
		Format:  "text",
		Console: true,
	})
	return loggerPkg.GetGlobalLogManager().GetRawLogger()
}
