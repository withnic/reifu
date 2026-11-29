package main

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/withnic/reifu/internal/limits"
	"github.com/withnic/reifu/internal/model"
)

func TestLimitsCLI(t *testing.T) {
	s := newMinimalPresetProject(t)
	s.cacheDir = filepath.Join(t.TempDir(), "reifu")

	out, _ := s.run(0, "limits")
	contains(t, out, "no agent is at its usage limit")
	out, _ = s.run(0, "limits", "--json")
	if strings.TrimSpace(out) != `{"agents":{}}` {
		t.Fatalf("empty json = %s", out)
	}

	until := time.Now().Add(2*time.Hour + 30*time.Second).UTC().Truncate(time.Second)
	store := limits.Store{Dir: s.cacheDir}
	if err := store.Record("codex", model.AgentLimit{DetectedAt: time.Now().UTC(), Until: &until, Message: "try again at 11:30 PM."}); err != nil {
		t.Fatal(err)
	}
	if err := store.Record("claude", model.AgentLimit{DetectedAt: time.Now().UTC(), Message: "limit"}); err != nil {
		t.Fatal(err)
	}
	out, _ = s.run(0, "limits")
	contains(t, out, "claude: usage limit (reset time unknown)")
	contains(t, out, "codex: usage limit until ")
	contains(t, out, ", 2h0m left")

	out, _ = s.run(0, "status", "--json")
	var report model.StatusReport
	parseCLIJSON(t, out, &report)
	if !report.AgentLimits["codex"].Until.Equal(until) || report.AgentLimits["claude"].Until != nil || report.HasIssues {
		t.Fatalf("status agent_limits = %s", out)
	}
	out, _ = s.run(0, "status")
	contains(t, out, "codex: usage limit until ")

	// The run does not start with an agent at its limit.
	s.write("prompts/phases/01_alpha.md", "01_alpha\n")
	out, stderr := s.run(model.ExitGeneral, "run", "--implementer", "codex", "--no-review", "--stream-json")
	var event model.RunEvent
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &event); err != nil {
		t.Fatalf("event %q: %v (stderr %s)", out, err, stderr)
	}
	if event.Type != model.EventRunFailed || event.FailureKind != model.FailureUsageLimit || event.LimitAgent != "codex" || !event.LimitUntil.Equal(until) {
		t.Fatalf("event = %+v", event)
	}

	// Clearing it (after paying for a reset) makes the agent usable at once.
	out, _ = s.run(0, "limits", "clear", "codex", "--json")
	if strings.TrimSpace(out) != `{"agent":"codex","cleared":true}` {
		t.Fatalf("clear json = %s", out)
	}
	out, _ = s.run(0, "limits", "clear", "codex")
	contains(t, out, "codex is not at its usage limit")
	_, stderr = s.run(model.ExitGeneral, "limits", "clear", "cursor")
	contains(t, stderr, `unknown agent "cursor"`)

	contains(t, s.read(".reifu.jsonc"), `"reifu limits clear*"`)
}
