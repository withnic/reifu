package model

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestRunnerHooksConfigJSON(t *testing.T) {
	t.Parallel()

	// Omitted hooks means default after_run (reifu lessons extract).
	var empty ReifuConfig
	if err := json.Unmarshal([]byte(`{"version":1,"project":{"preset":"minimal"}}`), &empty); err != nil {
		t.Fatal(err)
	}
	if !empty.Runner.Hooks.UsesDefaultAfterRun() {
		t.Fatal("expected omitted runner.hooks to use default after_run")
	}
	if empty.Runner.Hooks.EffectiveOnFailure() != HookFailStop {
		t.Fatalf("got %q, want stop", empty.Runner.Hooks.EffectiveOnFailure())
	}
	if empty.Runner.Hooks.EffectiveTimeout() != DefaultRunHookTimeout {
		t.Fatalf("got %s, want %s", empty.Runner.Hooks.EffectiveTimeout(), DefaultRunHookTimeout)
	}

	// Explicit empty after_run disables the default lessons extract.
	var disabled ReifuConfig
	if err := json.Unmarshal([]byte(`{"version":1,"project":{"preset":"minimal"},"runner":{"hooks":{"after_run":[]}}}`), &disabled); err != nil {
		t.Fatal(err)
	}
	if disabled.Runner.Hooks.UsesDefaultAfterRun() {
		t.Fatal("expected after_run: [] to disable default lessons extract")
	}
	data, err := json.Marshal(disabled)
	if err != nil || !strings.Contains(string(data), `"after_run":[]`) {
		t.Fatalf("marshaled disabled hooks = %s, err = %v", data, err)
	}

	// Single and multi command forms both unmarshal cleanly.
	var configured ReifuConfig
	raw := `{"version":1,"project":{"preset":"minimal"},"runner":{"review":true,"hooks":{"before_run":["echo","start"],"before_phase":[["bp1"],["bp2","x"]],"after_phase":["ap"],"after_run":[["ar1"],["ar2"]],"on_failure":"warn","timeout":"30s"}}}`
	if err := json.Unmarshal([]byte(raw), &configured); err != nil {
		t.Fatal(err)
	}
	if !configured.Runner.Review {
		t.Fatal("expected runner.review true")
	}
	h := configured.Runner.Hooks
	if h.UsesDefaultAfterRun() {
		t.Fatal("expected explicit after_run to override default")
	}
	if !reflect.DeepEqual(h.BeforeRun, CommandList{{"echo", "start"}}) ||
		!reflect.DeepEqual(h.BeforePhase, CommandList{{"bp1"}, {"bp2", "x"}}) ||
		!reflect.DeepEqual(h.AfterPhase, CommandList{{"ap"}}) ||
		!reflect.DeepEqual(*h.AfterRun, CommandList{{"ar1"}, {"ar2"}}) ||
		h.EffectiveOnFailure() != HookFailWarn ||
		h.EffectiveTimeout() != 30*time.Second {
		t.Fatalf("unexpected hooks: %+v", h)
	}
	out, err := json.Marshal(configured)
	if err != nil || !strings.Contains(string(out), `"hooks":`) || !strings.Contains(string(out), `"review":true`) {
		t.Fatalf("unexpected JSON: %s (err=%v)", out, err)
	}
}

func TestRunnerHooksConfigValidation(t *testing.T) {
	t.Parallel()
	cfg := ReifuConfig{Version: 1, Project: ProjectMeta{Preset: "minimal"}}
	empty := CommandList{{" "}}
	for _, hooks := range []*RunnerHooksConfig{
		{BeforeRun: CommandList{{""}}},
		{AfterRun: &empty},
		{BeforePhase: CommandList{{"ok", "bad\n"}}},
		{AfterPhase: CommandList{{"\t"}}},
		{OnFailure: "ignore"},
		{Timeout: "nope"},
		{Timeout: "-1s"},
	} {
		cfg.Runner.Hooks = hooks
		if err := cfg.Validate(); err == nil {
			t.Fatalf("expected validation error for %+v", hooks)
		}
	}
	cfg.Runner.Hooks = &RunnerHooksConfig{
		BeforeRun: CommandList{{"echo", "ok"}},
		Timeout:   "0s",
		OnFailure: HookFailWarn,
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.Runner.Hooks.EffectiveTimeout() != 0 {
		t.Fatalf("expected 0 timeout, got %s", cfg.Runner.Hooks.EffectiveTimeout())
	}
}
