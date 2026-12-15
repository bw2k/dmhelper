package dmh

import (
	"log/slog"
	"sync/atomic"
)

// logger holds the optional logger; nil disables logging (the default).
var logger atomic.Pointer[slog.Logger]

// SetLogger sets the logger used by dmh; pass nil to disable logging
// (the default).
func SetLogger(l *slog.Logger) {
	logger.Store(l)
}

// getLogger returns the current logger, or nil when unset.
func getLogger() *slog.Logger {
	return logger.Load()
}
