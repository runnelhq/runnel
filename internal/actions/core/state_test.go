package core

import (
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/runnelhq/runnel/internal/action"
	"github.com/runnelhq/runnel/internal/state"
)

func TestStateConfig(t *testing.T) {
	for _, x := range []struct {
		new  func(map[string]any) (action.Action, error)
		with map[string]any
		want string
	}{
		{newGetState, map[string]any{}, "key"},
		{newGetState, map[string]any{"key": "a b"}, "invalid key"},
		{newGetState, map[string]any{"key": "a", "type": "record"}, "record"},
		{newGetState, map[string]any{"key": "${KEY}"}, ""},
		{newSetState, map[string]any{"key": "a"}, "value"},
		{newSetState, map[string]any{"key": "a", "value": nil}, "value is null"},
		{newSetState, map[string]any{"key": "ä", "value": 1}, "invalid key"},
		{newSetState, map[string]any{"key": "a", "value": 1}, ""},
	} {
		_, err := x.new(x.with)
		if (err == nil) != (x.want == "") || err != nil && !strings.Contains(err.Error(), x.want) {
			t.Errorf("%v: %v, want %q", x.with, err, x.want)
		}
	}
}

func TestStateActions(t *testing.T) {
	cfg := state.Config{Dir: t.TempDir()}
	s := state.New(cfg, state.Run{ID: "r"})
	exec := func(create func(map[string]any) (action.Action, error), with map[string]any) (map[string]any, error) {
		t.Helper()
		a, err := create(with)
		if err != nil {
			t.Fatal(err)
		}
		res, err := a.Execute(t.Context(), &action.ExecContext{State: s, Log: func(slog.Level, string) {}})
		out, _ := res.Output.(map[string]any)
		return out, err
	}
	out, err := exec(newGetState, map[string]any{"key": "at", "type": "datetime", "default": "2020-01-01T00:00:00Z"})
	if err != nil || out["found"] != false || out["updated"] != nil || !out["value"].(time.Time).Equal(time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("default: %v %v", out, err)
	}
	if out, err = exec(newGetState, map[string]any{"key": "at"}); err != nil || out["value"] != nil {
		t.Errorf("no default: %v %v", out, err)
	}
	at := time.Date(2026, 5, 1, 12, 0, 0, 987654321, time.UTC)
	if _, err = exec(newSetState, map[string]any{"key": "at", "value": at}); err != nil {
		t.Fatal(err)
	}
	if out, err = exec(newGetState, map[string]any{"key": "at", "type": "datetime"}); err != nil || out["found"] != true || !out["value"].(time.Time).Equal(at) || out["updated"] == nil {
		t.Errorf("set: %v %v", out, err)
	}
	if _, err = exec(newGetState, map[string]any{"key": "at", "type": "int"}); err == nil || !strings.Contains(err.Error(), `"at"`) {
		t.Errorf("another type: %v", err)
	}
}
