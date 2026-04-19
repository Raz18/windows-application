//go:build windows

// Package agent — config, lifecycle, logger, and http server for the 1stProtect Windows agent.
// config.go: LOG_LEVEL resolution from registry → env → default.
package agent

import (
	"os"
	"strings"

	"golang.org/x/sys/windows/registry"
)

// Config holds runtime-immutable configuration resolved once at startup.
type Config struct {
	LogLevel string // one of DEBUG, INFO, WARN, ERROR (all-caps)
}

// validLogLevels enumerates the accepted LOG_LEVEL values (all-caps).
var validLogLevels = map[string]bool{
	"DEBUG": true,
	"INFO":  true,
	"WARN":  true,
	"ERROR": true,
}

// normalize trims surrounding whitespace and upper-cases the value.
// Used defensively on every layer so values like " debug\n" still match.
func normalize(v string) string {
	return strings.ToUpper(strings.TrimSpace(v))
}

// isValidLogLevel reports whether v is one of DEBUG/INFO/WARN/ERROR.
func isValidLogLevel(v string) bool {
	return validLogLevels[v]
}

// LoadConfig returns Config with LogLevel resolved by:
//  1. Registry value HKLM\SOFTWARE\1stProtect:LogLevel (written by MSI)
//  2. Environment variable ONEPROTECT_LOG_LEVEL (dev override)
//  3. Default "INFO"
//
// Unrecognized/empty values at any layer fall through to the next.
// LoadConfig never returns an error and never panics; the logger does not
// yet exist at the point this runs, so failures are silent by design.
func LoadConfig() Config {
	// 1. Registry (MSI-managed, install-time).
	if k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\1stProtect`, registry.QUERY_VALUE); err == nil {
		val, _, getErr := k.GetStringValue("LogLevel")
		k.Close()
		if getErr == nil {
			if n := normalize(val); isValidLogLevel(n) {
				return Config{LogLevel: n}
			}
		}
	}

	// 2. Environment variable (dev override).
	if env := normalize(os.Getenv("ONEPROTECT_LOG_LEVEL")); isValidLogLevel(env) {
		return Config{LogLevel: env}
	}

	// 3. Default.
	return Config{LogLevel: "INFO"}
}
