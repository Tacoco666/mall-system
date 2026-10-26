package logger

import (
	"log/slog"
	"os"
)

// L 是全局 logger。包级变量在 Go 里不受欢迎，但日志是例外——
// 它是横切关注点，如果每层都往下传一个 logger 参数，函数签名会被污染。
var L = slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{
	Level: slog.LevelDebug,
}))

// Init 按环境切换日志格式：
//   - dev  ：文本格式，人眼友好，带 DEBUG
//   - prod ：JSON 格式，机器友好（能被日志采集系统直接解析）
//
// 生产环境必须用 JSON，否则日志系统没法按字段检索。
func Init(env string) {
	opts := &slog.HandlerOptions{Level: slog.LevelDebug}
	var h slog.Handler
	if env == "prod" {
		opts.Level = slog.LevelInfo
		h = slog.NewJSONHandler(os.Stdout, opts)
	} else {
		h = slog.NewTextHandler(os.Stdout, opts)
	}
	L = slog.New(h)
	slog.SetDefault(L)
}

// 以下是几个语法糖，让调用处短一点。
func Info(msg string, args ...any)  { L.Info(msg, args...) }
func Warn(msg string, args ...any)  { L.Warn(msg, args...) }
func Error(msg string, args ...any) { L.Error(msg, args...) }
func Debug(msg string, args ...any) { L.Debug(msg, args...) }
