package utils

import (
	"os"
	"strings"
	"time"

	"renderer-service/constants"

	"github.com/rs/zerolog"
)

var logger zerolog.Logger

// InitLogger configures structured logging. Production emits JSON for log
// collectors; development emits a readable console format.
func InitLogger() {
	// Default to info, and only override when LOG_LEVEL actually names a
	// level. ParseLevel("") returns NoLevel rather than an error, and NoLevel
	// sorts above Info — setting it as the global level silently discards every
	// ordinary log line the service writes, security records included.
	level := zerolog.InfoLevel
	if raw := strings.ToLower(strings.TrimSpace(os.Getenv(constants.EnvLogLevel))); raw != "" {
		if parsed, err := zerolog.ParseLevel(raw); err == nil && parsed != zerolog.NoLevel {
			level = parsed
		}
	}
	zerolog.SetGlobalLevel(level)
	zerolog.TimeFieldFormat = time.RFC3339

	if os.Getenv(constants.EnvEnvironment) == "production" {
		logger = zerolog.New(os.Stdout).With().Timestamp().Logger()
		return
	}
	logger = zerolog.New(zerolog.ConsoleWriter{Out: os.Stdout, TimeFormat: "3:04PM"}).
		With().Timestamp().Caller().Logger()
}

func GetLogger() *zerolog.Logger { return &logger }
