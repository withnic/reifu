package limits

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/withnic/reifu/internal/model"
)

func TestDetectRecordedMessages(t *testing.T) {
	tokyo, err := time.LoadLocation("Asia/Tokyo")
	if err != nil {
		t.Fatal(err)
	}
	failedAt := time.Date(2026, 11, 29, 22, 11, 25, 0, tokyo)
	for _, tc := range []struct {
		name, agent, output string
		loc                 *time.Location
		want                time.Time
	}{
		{
			name: "codex clock only", agent: "codex", loc: tokyo,
			output: "tests ok\nERROR: You’ve hit your usage limit. Upgrade to Pro (https://chatgpt.com/explore/pro), visit https://chatgpt.com/settings/usage to purchase more credits or try again at 11:30 PM.\n",
			want:   time.Date(2026, 11, 29, 23, 30, 0, 0, tokyo),
		},
		{
			name: "codex next day", agent: "codex", loc: tokyo,
			output: "ERROR: You've hit your usage limit. … or try again at 9:05 AM.\r\n",
			want:   time.Date(2026, 11, 30, 9, 5, 0, 0, tokyo),
		},
		{
			name: "claude zone", agent: "claude", loc: time.UTC,
			output: "You've hit your 5-hour limit · resets 4:50am (Asia/Tokyo)\n",
			want:   time.Date(2026, 11, 30, 4, 50, 0, 0, tokyo),
		},
		{
			name: "agy relative", agent: "agy", loc: tokyo,
			output: "[tool] edit_file (ok)\nerror: Individual quota reached. Please upgrade your subscription to increase your limits. Resets in 110h58m53s.\nAGY_ERROR: {\"status\":\"RESOURCE_EXHAUSTED\"}\n",
			want:   failedAt.Add(110*time.Hour + 58*time.Minute + 53*time.Second),
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			restore := time.Local
			time.Local = tc.loc
			defer func() { time.Local = restore }()
			d, ok := Detect(tc.agent, []byte(tc.output), failedAt)
			if !ok || d.Until == nil || !d.Until.Equal(tc.want) || d.Message == "" || strings.Contains(d.Message, "\n") {
				t.Fatalf("Detect = %+v, %v; want until %s", d, ok, tc.want)
			}
		})
	}
}

func TestDetectUnknownResetAndOtherOutput(t *testing.T) {
	now := time.Now()
	d, ok := Detect("codex", []byte("ERROR: You've hit your usage limit. Try again at Dec 5th, 2026 3:12 PM.\n"), now)
	if !ok || d.Until != nil {
		t.Fatalf("dated reset should be unknown: %+v %v", d, ok)
	}
	d, ok = Detect("agy", []byte("RESOURCE_EXHAUSTED (code 429)\n"), now)
	if !ok || d.Until != nil {
		t.Fatalf("agy without reset: %+v %v", d, ok)
	}
	for agent, output := range map[string]string{
		"codex":  "error: tests failed\n",
		"claude": "You've hit your usage limit. try again at 11:30 PM.", // codex wording, not claude's "<kind> limit ·"
		"custom": "You've hit your usage limit. try again at 11:30 PM.",
	} {
		if agent == "claude" {
			// Claude's own pattern also matches this line; only make sure it
			// does not invent a reset time from Codex's wording.
			if d, ok := Detect(agent, []byte(output), now); ok && d.Until != nil {
				t.Fatalf("claude read codex wording: %+v", d)
			}
			continue
		}
		if _, ok := Detect(agent, []byte(output), now); ok {
			t.Fatalf("%s: unexpected detection for %q", agent, output)
		}
	}
	long := strings.Repeat("x", 600)
	if d, ok := Detect("agy", []byte("quota reached "+long), now); !ok || len([]rune(d.Message)) != MaxMessageRunes {
		t.Fatalf("message not truncated: %d", len([]rune(d.Message)))
	}
	// Only the end of the output is read.
	old := "ERROR: You've hit your usage limit. try again at 11:30 PM.\n"
	if _, ok := Detect("codex", []byte(old+strings.Repeat("y\n", MaxScanBytes)), now); ok {
		t.Fatal("limit outside the scanned tail was detected")
	}
}

func TestStoreRecordActiveExpireAndClear(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "reifu")
	store := Store{Dir: dir}
	if cleared, err := store.Clear("codex"); err != nil || cleared {
		t.Fatalf("clear without file: %v %v", cleared, err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("clear created the folder")
	}
	future := time.Now().Add(time.Hour).UTC().Truncate(time.Second)
	past := time.Now().Add(-time.Minute).UTC()
	if err := store.Record("codex", model.AgentLimit{DetectedAt: time.Now().UTC(), Until: &future, Message: "m"}); err != nil {
		t.Fatal(err)
	}
	if err := store.Record("agy", model.AgentLimit{DetectedAt: time.Now().UTC(), Until: &past, Message: "old"}); err != nil {
		t.Fatal(err)
	}
	if err := store.Record("claude", model.AgentLimit{DetectedAt: time.Now().UTC(), Message: "unknown"}); err != nil {
		t.Fatal(err)
	}
	active, err := store.Active(time.Now())
	if err != nil || len(active) != 2 || !active["codex"].Until.Equal(future) || active["claude"].Until != nil {
		t.Fatalf("active = %+v (%v)", active, err)
	}
	expires := active["claude"].DetectedAt.Add(5 * time.Hour)
	if _, ok := active["claude"]; !ok || !active["claude"].Active(expires.Add(-time.Nanosecond)) {
		t.Fatal("unknown reset expired before five hours")
	}
	if after, err := store.Active(expires); err != nil || len(after) != 0 {
		t.Fatalf("active after five hours = %+v (%v)", after, err)
	}
	data, err := os.ReadFile(store.Path())
	if err != nil || strings.Contains(string(data), `"agy"`) || !strings.Contains(string(data), `"version": 1`) {
		t.Fatalf("expired entry kept or bad file:\n%s (%v)", data, err)
	}
	// Clearing before the reset time (after paying for a reset) works at once.
	if cleared, err := store.Clear("codex"); err != nil || !cleared {
		t.Fatalf("clear: %v %v", cleared, err)
	}
	if active, _ := store.Active(time.Now()); len(active) != 1 {
		t.Fatalf("after clear: %+v", active)
	}

	// A broken file is no limit, reported as an error, and replaced on write.
	if err := os.WriteFile(store.Path(), []byte("{broken"), 0o644); err != nil {
		t.Fatal(err)
	}
	if active, err := store.Active(time.Now()); err == nil || active != nil {
		t.Fatalf("broken file: %+v %v", active, err)
	}
	if err := store.Record("codex", model.AgentLimit{DetectedAt: time.Now().UTC(), Until: &future}); err != nil {
		t.Fatal(err)
	}
	if active, err := store.Active(time.Now()); err != nil || len(active) != 1 {
		t.Fatalf("after replacing broken file: %+v %v", active, err)
	}
	if active, err := (Store{}).Active(time.Now()); err != nil || active != nil {
		t.Fatal("empty store should be disabled")
	}
}
