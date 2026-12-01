// Package logx is a small leveled logger modelled after ossfs' dbglevel
// output. It intentionally keeps the same level names ("error", "warn",
// "info", "dbg") so existing operations scripts keep working.
package logx

import (
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"
)

// Level is a log severity.
type Level int

const (
	LevelError Level = iota
	LevelWarn
	LevelInfo
	LevelDebug
)

var levelNames = map[string]Level{
	"error":   LevelError,
	"err":     LevelError,
	"warn":    LevelWarn,
	"warning": LevelWarn,
	"info":    LevelInfo,
	"dbg":     LevelDebug,
	"debug":   LevelDebug,
}

var (
	mu     sync.Mutex
	out    io.Writer = os.Stderr
	level            = LevelWarn
	stamp            = true
	prefix           = "ossfs-go"
)

// SetOutput redirects log output (used by tests).
func SetOutput(w io.Writer) {
	mu.Lock()
	defer mu.Unlock()
	out = w
}

// ParseLevel converts a dbglevel string into a Level.
func ParseLevel(s string) (Level, error) {
	l, ok := levelNames[strings.ToLower(strings.TrimSpace(s))]
	if !ok {
		return LevelWarn, fmt.Errorf("unknown dbglevel %q (want error/warn/info/dbg)", s)
	}
	return l, nil
}

// SetLevel sets the global log level.
func SetLevel(l Level) {
	mu.Lock()
	defer mu.Unlock()
	level = l
}

// GetLevel returns the current level.
func GetLevel() Level {
	mu.Lock()
	defer mu.Unlock()
	return level
}

// SetTimestamp enables or disables the timestamp prefix
// (ossfs option: no_time_stamp_msg).
func SetTimestamp(on bool) {
	mu.Lock()
	defer mu.Unlock()
	stamp = on
}

// SetPrefix changes the program name shown in the log prefix.
func SetPrefix(p string) {
	mu.Lock()
	defer mu.Unlock()
	prefix = p
}

func logf(l Level, format string, args ...any) {
	mu.Lock()
	defer mu.Unlock()
	if l > level {
		return
	}
	var b strings.Builder
	if stamp {
		b.WriteString(time.Now().Format("2006-01-02 15:04:05.000"))
		b.WriteByte(' ')
	}
	b.WriteString(prefix)
	switch l {
	case LevelError:
		b.WriteString("[ERR] ")
	case LevelWarn:
		b.WriteString("[WAN] ")
	case LevelInfo:
		b.WriteString("[INF] ")
	case LevelDebug:
		b.WriteString("[DBG] ")
	}
	fmt.Fprintf(&b, format, args...)
	b.WriteByte('\n')
	_, _ = io.WriteString(out, b.String())
}

// Errorf logs at error level.
func Errorf(format string, args ...any) { logf(LevelError, format, args...) }

// Warnf logs at warning level.
func Warnf(format string, args ...any) { logf(LevelWarn, format, args...) }

// Infof logs at info level.
func Infof(format string, args ...any) { logf(LevelInfo, format, args...) }

// Debugf logs at debug level.
func Debugf(format string, args ...any) { logf(LevelDebug, format, args...) }
