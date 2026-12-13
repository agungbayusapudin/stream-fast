
package platform


import (
	"context"
	"log/slog"
	"os"
)



func NewFunc(service string, level slog.Level, addSource bool) *slog.Logger {
	handler := slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level : level,
		AddSource : addSource,
	})

	return slog.New(handler).With(slog.String("service", service))
}


func DebugExpensive(ctx context.Context, log *slog.Logger, msg string, buildAttrs func() []slog.Attr) {
	if !log.Enabled(ctx, slog.LevelDebug) {
		return
	}
	log.LogAttrs(ctx, slog.LevelDebug, msg, buildAttrs()...)
}
