// Package logging builds a slog logger: ManageIQ-style JSON when CONTAINER is set, else text.
package logging

import (
	"io"
	"log/slog"
	"os"
	"strings"
	"time"
)

const (
	miqPrefix = "MIQ(ManageIQ::Providers::Vmware::InfraManager::EventCatcher) "
	service   = "evm"
)

func New(level slog.Level) *slog.Logger {
	return NewWithWriter(os.Stdout, level)
}

func NewWithWriter(w io.Writer, level slog.Level) *slog.Logger {
	if os.Getenv("CONTAINER") == "" {
		return slog.New(slog.NewTextHandler(w, &slog.HandlerOptions{Level: level}))
	}

	hostname, _ := os.Hostname()
	pid := os.Getpid()
	h := slog.NewJSONHandler(w, &slog.HandlerOptions{Level: level, ReplaceAttr: replaceAttr})
	// Go has no thread id; tid mirrors pid for consumers expecting the key.
	return slog.New(h.WithAttrs([]slog.Attr{
		slog.String("hostname", hostname),
		slog.Int("pid", pid),
		slog.Int("tid", pid),
		slog.String("service", service),
	}))
}

// ParseLevel maps a Ruby Logger level name; anything unrecognised is info, as in core.
func ParseLevel(name string) slog.Level {
	switch strings.ToLower(name) {
	case "debug":
		return slog.LevelDebug
	case "warn":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	case "fatal", "unknown":
		return slog.LevelError + 4
	default:
		return slog.LevelInfo
	}
}

func Msg(msg string) string {
	return miqPrefix + msg
}

func replaceAttr(groups []string, a slog.Attr) slog.Attr {
	if len(groups) > 0 {
		return a
	}
	switch a.Key {
	case slog.TimeKey:
		return slog.String("@timestamp", a.Value.Time().UTC().Format(time.RFC3339Nano))
	case slog.MessageKey:
		a.Key = "message"
	case slog.LevelKey:
		a.Value = slog.StringValue(mapLevel(a.Value.Any().(slog.Level)))
	}
	return a
}

func mapLevel(l slog.Level) string {
	switch {
	case l >= slog.LevelError:
		return "err"
	case l >= slog.LevelWarn:
		return "warning"
	case l >= slog.LevelInfo:
		return "info"
	default:
		return "debug"
	}
}
