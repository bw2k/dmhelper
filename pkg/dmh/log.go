package dmh

import (
	"log/slog"
	"sync/atomic"
)

// logger holds the optional logger; nil disables logging (the default).
var logger atomic.Pointer[slog.Logger]

// SetLogger sets the package-wide logger used by dmh. Logging is disabled by
// default; passing nil disables it again. SetLogger is safe for concurrent use
// and affects subsequent [ConnOpen] calls.
//
// When enabled, ConnOpen logs connection attempts and successful connections
// at Debug level and failures at Error level, with credentials redacted from
// the DSN. SetLogger does not configure GORM's logger; pass gorm.Config.Logger
// through ConnOpen's gormOpts to control GORM logging.
func SetLogger(l *slog.Logger) {
	logger.Store(l)
}

// getLogger returns the current logger, or nil when unset.
func getLogger() *slog.Logger {
	return logger.Load()
}
