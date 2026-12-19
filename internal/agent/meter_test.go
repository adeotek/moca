package agent

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/adeotek/moca/internal/session"
	"github.com/adeotek/moca/internal/tools"
	"github.com/adeotek/moca/test/wire"
)

func TestMeterLineFormat(t *testing.T) {
	base := meterState{Batches: 4, MaxSteps: 40, CtxTokens: 21_400, CtxWindow: 128_000,
		Input: 61_200, CacheRead: 54_100, Output: 400, Cost: 0.0021, Elapsed: 108 * time.Second}
	for _, tc := range []struct {
		name string
		st   meterState
		want string
	}{
		{"default", base,
			"[meter: batch 4/40 · ctx 21.4K/128K 17% · in 61.2K (cache 54.1K) out 0.4K · $0.0021 · 1.8 min]"},
		{"unknown cost omitted", func() meterState { s := base; s.Cost = 0; return s }(),
			"[meter: batch 4/40 · ctx 21.4K/128K 17% · in 61.2K (cache 54.1K) out 0.4K · 1.8 min]"},
		{"zero usage omitted", meterState{Batches: 2, MaxSteps: 40, CtxTokens: 1000, CtxWindow: 128_000, Cost: 0.001, Elapsed: 30 * time.Second},
			"[meter: batch 2/40 · ctx 1.0K/128K 1% · $0.0010 · 0.5 min]"},
		{"100K rounding", meterState{Batches: 1, MaxSteps: 40, CtxTokens: 128_000, CtxWindow: 200_000, Elapsed: 12 * time.Second},
			"[meter: batch 1/40 · ctx 128K/200K 64% · 0.2 min]"},
		{"over an hour", func() meterState { s := base; s.Elapsed = 65 * time.Minute; return s }(),
			"[meter: batch 4/40 · ctx 21.4K/128K 17% · in 61.2K (cache 54.1K) out 0.4K · $0.0021 · 1h 05m]"},
		{"budget segments", func() meterState { s := base; s.MaxInput = 50_000; s.MaxWall = 3600; return s }(),
			"[meter: batch 4/40 · ctx 21.4K/128K 17% · in 61.2K (cache 54.1K) out 0.4K · $0.0021 · 1.8 min · budget in 61.2K/50.0K · budget 0h 01m / 1h 00m]"},
		{"hour wall budget pair", func() meterState { s := base; s.Elapsed = 65 * time.Minute; s.MaxWall = 7200; return s }(),
			"[meter: batch 4/40 · ctx 21.4K/128K 17% · in 61.2K (cache 54.1K) out 0.4K · $0.0021 · 1h 05m · budget 1h 05m / 2h 00m]"},
		{"sub-hour wall budget", func() meterState { s := base; s.MaxWall = 600; return s }(),
			"[meter: batch 4/40 · ctx 21.4K/128K 17% · in 61.2K (cache 54.1K) out 0.4K · $0.0021 · 1.8 min · budget 1.8/10.0 min]"},
	} {
		if got := meterLine(tc.st); got != tc.want {
			t.Errorf("%s:\n got %s\nwant %s", tc.name, got, tc.want)
		}
	}
}

func TestMeterOffSwitch(t *testing.T) {
	s := newScript(t,
		toolTurn([2]string{"ls", `{}`}),
		textTurn("done"),
	)
	a, _, _ := startTestWith(t, s, "", "")
	off := false
	a.opts.Config.Context.Meter = &off
	if _, err := a.Run(context.Background(), "go"); err != nil {
		t.Fatal(err)
	}
	for _, e := range a.entries {
		if e.Type == session.TypeToolResult && e.ToolResult != nil && strings.Contains(e.ToolResult.Content, "[meter:") {
			t.Fatalf("meter off attached a line: %q", e.ToolResult.Content)
		}
	}
}

func TestMeterCodemodePreservesJSON(t *testing.T) {
	line := "[meter: batch 1/40 · ctx 1.0K/1.0K 100%]"
	res := tools.AppendNotice(tools.Result{Content: `{"version":1,"value":7}`}, "codemode", "meter", line)
	var obj map[string]any
	if err := json.Unmarshal([]byte(res.Content), &obj); err != nil {
		t.Fatalf("codemode result is no longer valid JSON: %v (%s)", err, res.Content)
	}
	if obj["meter"] != line || obj["value"] != float64(7) {
		t.Fatalf("codemode meter object = %v", obj)
	}
	plain := tools.AppendNotice(tools.Result{Content: "ok"}, "ls", "meter", line)
	if plain.Content != "ok\n"+line {
		t.Fatalf("plain append = %q", plain.Content)
	}
}

func TestMeterResultIsAppendOnly(t *testing.T) {
	s := newScript(t,
		toolTurn([2]string{"ls", `{}`}),
		toolTurn([2]string{"ls", `{}`}),
		textTurn("done"),
	)
	a, _, _ := startTestWith(t, s, "", "")
	if _, err := a.Run(context.Background(), "go"); err != nil {
		t.Fatal(err)
	}
	bodies := snapshotBodies(s)
	if len(bodies) < 3 {
		t.Fatalf("requests = %d, want at least 3", len(bodies))
	}
	// Every request is an append-only extension of the previous one — the
	// meter rides the persisted result, so it is never rewritten later.
	var prev []any
	for i, b := range bodies {
		raw, _ := b["messages"].([]any)
		cur := wire.Strip(raw).([]any)
		if i > 0 {
			if m, blk := wire.FirstDivergence(prev, cur); m != -1 {
				t.Fatalf("request %d rewrote message %d block %d", i+1, m, blk)
			}
		}
		prev = cur
	}
	second, _ := json.Marshal(bodies[1]["messages"])
	if !strings.Contains(string(second), "batch 1/40") {
		t.Fatalf("request 2 lost the first meter line: %s", second)
	}
	third, _ := json.Marshal(bodies[2]["messages"])
	for _, want := range []string{"batch 1/40", "batch 2/40"} {
		if !strings.Contains(string(third), want) {
			t.Fatalf("request 3 missing %q: %s", want, third)
		}
	}
}
