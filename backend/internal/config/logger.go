package config

import (
	"io"
	"log/slog"
)

func (r Runtime) NewLogger(output io.Writer) *slog.Logger {
	options := &slog.HandlerOptions{Level: r.LogLevel}
	if r.Environment == Production {
		return slog.New(slog.NewJSONHandler(output, options))
	}
	return slog.New(slog.NewTextHandler(output, options))
}
