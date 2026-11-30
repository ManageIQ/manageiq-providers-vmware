package logging_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"strings"
	"testing"

	"github.com/ManageIQ/manageiq-providers-vmware/workers/event_catcher/internal/logging"
)

func TestMapLevel(t *testing.T) {
	cases := []struct {
		level slog.Level
		want  string
	}{
		{slog.LevelDebug, "debug"},
		{slog.LevelDebug + 1, "debug"},
		{slog.LevelInfo - 1, "debug"},
		{slog.LevelInfo, "info"},
		{slog.LevelInfo + 1, "info"},
		{slog.LevelWarn - 1, "info"},
		{slog.LevelWarn, "warning"},
		{slog.LevelWarn + 1, "warning"},
		{slog.LevelError - 1, "warning"},
		{slog.LevelError, "err"},
		{slog.LevelError + 1, "err"},
	}
	for _, tc := range cases {
		t.Run(tc.level.String(), func(t *testing.T) {
			var buf bytes.Buffer
			os.Setenv("CONTAINER", "1")
			t.Cleanup(func() { os.Unsetenv("CONTAINER") })

			log := logging.NewWithWriter(&buf, slog.LevelDebug)
			log.Log(nil, tc.level, "probe") //nolint:staticcheck // nil ctx is fine for slog
			var wire map[string]interface{}
			if err := json.Unmarshal(buf.Bytes(), &wire); err != nil {
				t.Fatalf("json.Unmarshal: %v", err)
			}
			if got, _ := wire["level"].(string); got != tc.want {
				t.Errorf("level %v: got %q, want %q", tc.level, got, tc.want)
			}
		})
	}
}

func TestJSONHandlerFields(t *testing.T) {
	os.Setenv("CONTAINER", "1")
	t.Cleanup(func() { os.Unsetenv("CONTAINER") })

	var buf bytes.Buffer
	log := logging.NewWithWriter(&buf, slog.LevelDebug)
	log.Info("hello world", "key", "value")

	var wire map[string]interface{}
	if err := json.Unmarshal(buf.Bytes(), &wire); err != nil {
		t.Fatalf("json.Unmarshal: %v", err)
	}

	t.Run("required fields are present", func(t *testing.T) {
		for _, field := range []string{"@timestamp", "hostname", "pid", "tid", "service", "level", "message"} {
			if _, ok := wire[field]; !ok {
				t.Errorf("missing field %q", field)
			}
		}
	})

	t.Run("service is evm", func(t *testing.T) {
		if got, _ := wire["service"].(string); got != "evm" {
			t.Errorf("service = %q, want evm", got)
		}
	})

	t.Run("message matches input", func(t *testing.T) {
		if got, _ := wire["message"].(string); got != "hello world" {
			t.Errorf("message = %q, want hello world", got)
		}
	})

	t.Run("extra attrs appear in output", func(t *testing.T) {
		if got, _ := wire["key"].(string); got != "value" {
			t.Errorf("key = %q, want value", got)
		}
	})

	t.Run("pid is a positive number", func(t *testing.T) {
		pid, ok := wire["pid"].(float64)
		if !ok || pid <= 0 {
			t.Errorf("pid = %v, want positive number", wire["pid"])
		}
	})

	t.Run("tid mirrors pid", func(t *testing.T) {
		if wire["tid"] != wire["pid"] {
			t.Errorf("tid = %v, want pid %v", wire["tid"], wire["pid"])
		}
	})
}

// Errors must be rendered as text; encoding/json marshals a bare error value as {}.
func TestJSONHandlerErrorValue(t *testing.T) {
	os.Setenv("CONTAINER", "1")
	t.Cleanup(func() { os.Unsetenv("CONTAINER") })

	var buf bytes.Buffer
	logging.NewWithWriter(&buf, slog.LevelDebug).Error("failed", "err", errors.New("boom"))

	var wire map[string]any
	if err := json.Unmarshal(buf.Bytes(), &wire); err != nil {
		t.Fatalf("json.Unmarshal: %v", err)
	}
	if got, _ := wire["err"].(string); got != "boom" {
		t.Errorf("err = %v, want %q", wire["err"], "boom")
	}
}

func TestJSONHandlerWithAttrs(t *testing.T) {
	os.Setenv("CONTAINER", "1")
	t.Cleanup(func() { os.Unsetenv("CONTAINER") })

	var buf bytes.Buffer
	log := logging.NewWithWriter(&buf, slog.LevelDebug).With("ems_id", "42")
	log.Info("test")

	var wire map[string]interface{}
	if err := json.Unmarshal(buf.Bytes(), &wire); err != nil {
		t.Fatalf("json.Unmarshal: %v", err)
	}
	if got, _ := wire["ems_id"].(string); got != "42" {
		t.Errorf("ems_id = %q, want 42", got)
	}
}

func TestParseLevel(t *testing.T) {
	cases := []struct {
		name string
		want slog.Level
	}{
		{"debug", slog.LevelDebug},
		{"info", slog.LevelInfo},
		{"warn", slog.LevelWarn},
		{"WARN", slog.LevelWarn},
		{"error", slog.LevelError},
		{"fatal", slog.LevelError + 4},
		{"unknown", slog.LevelError + 4},
		{"", slog.LevelInfo},
		{"bogus", slog.LevelInfo},
	}
	for _, tc := range cases {
		if got := logging.ParseLevel(tc.name); got != tc.want {
			t.Errorf("ParseLevel(%q) = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestNewLevelFilter(t *testing.T) {
	for _, container := range []string{"1", ""} {
		t.Run("CONTAINER="+container, func(t *testing.T) {
			os.Setenv("CONTAINER", container)
			t.Cleanup(func() { os.Unsetenv("CONTAINER") })

			var buf bytes.Buffer
			log := logging.NewWithWriter(&buf, slog.LevelWarn)
			log.Info("hidden")
			log.Warn("shown")

			out := buf.String()
			if strings.Contains(out, "hidden") || !strings.Contains(out, "shown") {
				t.Errorf("unexpected output %q", out)
			}
		})
	}
}

func TestNewHandlerEnvSwitch(t *testing.T) {
	t.Run("CONTAINER set produces JSON output", func(t *testing.T) {
		os.Setenv("CONTAINER", "1")
		t.Cleanup(func() { os.Unsetenv("CONTAINER") })

		var buf bytes.Buffer
		logging.NewWithWriter(&buf, slog.LevelDebug).Info("json-mode")
		if !json.Valid(buf.Bytes()) {
			t.Errorf("expected valid JSON, got %q", buf.String())
		}
	})

	t.Run("CONTAINER unset produces text output", func(t *testing.T) {
		os.Unsetenv("CONTAINER")
		var buf bytes.Buffer
		logging.NewWithWriter(&buf, slog.LevelDebug).Info("text-mode")
		if json.Valid(bytes.TrimSpace(buf.Bytes())) {
			t.Errorf("expected text output, got JSON: %q", buf.String())
		}
	})
}

func TestMsg(t *testing.T) {
	got := logging.Msg("starting")
	if !strings.HasPrefix(got, "MIQ(") {
		t.Errorf("Msg(%q) = %q, want MIQ(...) prefix", "starting", got)
	}
	if !strings.HasSuffix(got, "starting") {
		t.Errorf("Msg(%q) = %q, want suffix 'starting'", "starting", got)
	}
}
