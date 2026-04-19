//go:build windows

// logger.go: file-backed, level-filtered, timestamped logger for the 1stProtect agent.
//
// Single Responsibility (per DESIGN_SPEC §7.2): this file owns agent logging to
// %ProgramData%\1stProtect\agent.log. It emits lines in the format
// "<ISO-8601 UTC timestamp> [LEVEL] <message>" (DESIGN_SPEC §4) and enforces a
// caller-provided minimum level at emission time.
//
// Invariants:
//   - The log file MUST persist across uninstall (Rule #9): the file is opened
//     with O_APPEND|O_CREATE|O_WRONLY and NEVER O_TRUNC.
//   - Write errors are swallowed: the logger must not crash the agent.
//   - All emission is serialized via an internal mutex so concurrent goroutines
//     (scheduler, heartbeat, telemetry) can log safely.
package agent

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	levelDebug = 0
	levelInfo  = 1
	levelWarn  = 2
	levelError = 3
)

// Logger is a file-backed, level-filtered, timestamped logger. It is safe for
// concurrent use by multiple goroutines.
type Logger struct {
	mu    sync.Mutex
	file  *os.File
	level int
}

// NewLogger opens %ProgramData%\1stProtect\agent.log in append mode and
// configures level filtering. If the ProgramData environment variable is
// unset it falls back to "C:\\ProgramData" (pre-flight MEDIUM-1). levelStr is
// matched case-insensitively against DEBUG/INFO/WARN/ERROR; unknown values
// default to INFO. Returns an error if the log directory or file cannot be
// created or opened.
func NewLogger(levelStr string) (*Logger, error) {
	programData := os.Getenv("ProgramData")
	if programData == "" {
		programData = "C:\\ProgramData"
	}

	logDir := filepath.Join(programData, "1stProtect")
	if err := os.MkdirAll(logDir, 0755); err != nil {
		return nil, fmt.Errorf("logger: create log dir %q: %w", logDir, err)
	}

	logPath := filepath.Join(logDir, "agent.log")
	// Rule #9: NEVER O_TRUNC — log must persist across restart/uninstall.
	file, err := os.OpenFile(logPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		return nil, fmt.Errorf("logger: open log file %q: %w", logPath, err)
	}

	var levelInt int
	switch strings.ToUpper(strings.TrimSpace(levelStr)) {
	case "DEBUG":
		levelInt = levelDebug
	case "INFO":
		levelInt = levelInfo
	case "WARN":
		levelInt = levelWarn
	case "ERROR":
		levelInt = levelError
	default:
		levelInt = levelInfo
	}

	return &Logger{file: file, level: levelInt}, nil
}

// log is the private emission primitive. It drops messages below the
// configured level, serializes access to the file handle, and formats the
// line as "<ISO-8601 UTC ts> [LEVEL] <msg>\n" with millisecond precision per
// DESIGN_SPEC §4:219. Write errors are intentionally ignored — the logger
// must never crash the agent.
func (l *Logger) log(level int, levelName string, msg string) {
	if level < l.level {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.file == nil {
		return
	}
	ts := time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
	_, _ = fmt.Fprintf(l.file, "%s [%s] %s\n", ts, levelName, msg)
}

// Debug emits a DEBUG-level message. Dropped unless level <= DEBUG.
func (l *Logger) Debug(msg string) { l.log(levelDebug, "DEBUG", msg) }

// Info emits an INFO-level message. Dropped unless level <= INFO.
func (l *Logger) Info(msg string) { l.log(levelInfo, "INFO", msg) }

// Warn emits a WARN-level message. Dropped unless level <= WARN.
func (l *Logger) Warn(msg string) { l.log(levelWarn, "WARN", msg) }

// Error emits an ERROR-level message. Always emitted.
func (l *Logger) Error(msg string) { l.log(levelError, "ERROR", msg) }

// Close closes the underlying log file. Safe to call multiple times; returns
// the close error (if any) from the first effective close.
func (l *Logger) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.file == nil {
		return nil
	}
	err := l.file.Close()
	l.file = nil
	return err
}
