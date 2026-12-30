package core

import (
	"log/slog"
	"reflect"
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

func TestStateValues(t *testing.T) {
	entry := func(kv ...any) map[string]any {
		m := map[string]any{}
		for i := 0; i < len(kv); i += 2 {
			m[kv[i].(string)] = kv[i+1]
		}
		return m
	}
	list := func(with map[string]any, items ...any) map[string]any {
		with["values"] = items
		return with
	}
	for _, x := range []struct {
		new  func(map[string]any) (action.Action, error)
		with map[string]any
		want string
	}{
		{newGetState, list(entry()), `field "key"`},
		{newGetState, list(entry("key", "a"), entry("name", "a", "key", "a")), "together with key"},
		{newGetState, list(entry("type", "int"), entry("name", "a", "key", "a")), "together with key"},
		{newGetState, list(entry(), entry("key", "a")), "name"},
		{newGetState, list(entry(), entry("name", "a b", "key", "a")), "values[0]: invalid value name"},
		{newGetState, list(entry(), entry("name", "a", "key", "a"), entry("name", "a", "key", "b")), `values[1]: duplicate value "a"`},
		{newGetState, list(entry(), entry("name", "a", "key", "a", "type", "record")), "record"},
		{newGetState, list(entry(), entry("name", "a", "key", "a b")), "values[0]: invalid key"},
		{newGetState, list(entry(), entry("name", "a", "key", "k"), entry("name", "b", "key", "k")), ""},
		{newSetState, list(entry()), `field "key"`},
		{newSetState, list(entry("value", 1), entry("key", "a", "value", 1)), "together with key"},
		{newSetState, list(entry(), entry("key", "a")), "value"},
		{newSetState, list(entry(), entry("key", "a", "value", 1), entry("key", "b", "value", nil)), "values[1]: value is null"},
		{newSetState, list(entry(), entry("key", "a", "value", 1), entry("key", "a", "value", 2)), `values[1]: key "a" is set twice`},
		{newSetState, list(entry(), entry("key", "ä", "value", 1)), "values[0]: invalid key"},
		{newSetState, list(entry(), entry("key", "${A}", "value", 1), entry("key", "${A}", "value", 2)), ""},
	} {
		_, err := x.new(x.with)
		if (err == nil) != (x.want == "") || err != nil && !strings.Contains(err.Error(), x.want) {
			t.Errorf("%v: %v, want %q", x.with, err, x.want)
		}
	}

	s := state.New(state.Config{Dir: t.TempDir()}, state.Run{ID: "r"})
	s.Secrets().Add("hunter22")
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
	// All or none: the second value cannot be stored, so the first is not set either.
	if _, err := exec(newSetState, list(entry(), entry("key", "n", "value", 1), entry("key", "pw", "value", "hunter22"))); err == nil || !strings.Contains(err.Error(), "values[1]: the value contains a secret") {
		t.Errorf("secret: %v", err)
	}
	read := list(entry(), entry("name", "n", "key", "n", "type", "int", "default", 7), entry("name", "text", "key", "t"))
	out, err := exec(newGetState, read)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"values": entry("n", int64(7), "text", nil), "found": entry("n", false, "text", false), "updated": entry("n", nil, "text", nil)}
	if !reflect.DeepEqual(out, want) {
		t.Errorf("defaults: %#v", out)
	}
	if out, err = exec(newSetState, list(entry(), entry("key", "n", "value", 8), entry("key", "t", "value", "x"))); err != nil || !reflect.DeepEqual(out, entry("keys", []any{"n", "t"})) {
		t.Errorf("set: %v %v", out, err)
	}
	out, err = exec(newGetState, read)
	if err != nil || !reflect.DeepEqual(out["values"], entry("n", int64(8), "text", "x")) || !reflect.DeepEqual(out["found"], entry("n", true, "text", true)) || out["updated"].(map[string]any)["n"] == nil {
		t.Errorf("read: %#v %v", out, err)
	}
	if _, err = exec(newGetState, list(entry(), entry("name", "bad", "key", "none", "type", "int", "default", "x"))); err == nil || !strings.Contains(err.Error(), `default of "bad"`) {
		t.Errorf("default: %v", err)
	}
}
