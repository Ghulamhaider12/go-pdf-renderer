package utils

import (
	"os"
	"testing"

	"github.com/rs/zerolog"
)

// ParseLevel("") returns NoLevel, not an error, and NoLevel sorts above Info.
// Applying it unguarded turns every log line in the service off — which is
// exactly as bad as it sounds when one of those lines records that a document
// tried to reach the metadata server.
func TestInitLoggerDefaultsToInfoWhenLevelUnset(t *testing.T) {
	for _, unset := range []string{"", "   ", "nonsense"} {
		os.Setenv("LOG_LEVEL", unset)
		InitLogger()
		if got := zerolog.GlobalLevel(); got != zerolog.InfoLevel {
			t.Fatalf("LOG_LEVEL=%q gave global level %v, want info", unset, got)
		}
	}
	os.Unsetenv("LOG_LEVEL")
}

func TestInitLoggerHonoursAnExplicitLevel(t *testing.T) {
	cases := map[string]zerolog.Level{
		"debug": zerolog.DebugLevel,
		"WARN":  zerolog.WarnLevel,
		"error": zerolog.ErrorLevel,
	}
	for raw, want := range cases {
		os.Setenv("LOG_LEVEL", raw)
		InitLogger()
		if got := zerolog.GlobalLevel(); got != want {
			t.Errorf("LOG_LEVEL=%q gave %v, want %v", raw, got, want)
		}
	}
	os.Unsetenv("LOG_LEVEL")
	InitLogger()
}
