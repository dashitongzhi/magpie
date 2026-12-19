package usageapi

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/testenv"
	"github.com/yetone/magpie/internal/usage"
)

// usage:day (#10765) aggregates local sessions from Kettu's isolated
// ~/.kettu/agents/<harness>~<profile> directories (such as antigravity~*
// and codex~*) even when default ~/.gemini/antigravity-cli and ~/.codex are
// empty and nothing went through the gateway.
func TestKettuDayOf(t *testing.T) {
	home := t.TempDir()
	testenv.SetHome(t, home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	sessions.Reset()
	t.Cleanup(sessions.Reset)

	heldClients := Clients
	Clients = func() []Client {
		return []Client{
			{ID: "agy", Name: "Antigravity CLI", Icon: "antigravity"},
			{ID: "codex", Name: "Codex", Icon: "openai"},
		}
	}
	t.Cleanup(func() { Clients = heldClients })

	// 2026-11-19 is the date in testdata/agy-t3's real step (01:06:24Z);
	// hold Clock at noon UTC on that day so day boundaries never drift.
	noon := time.Date(2026, 11, 19, 12, 0, 0, 0, time.UTC)
	heldClock := usage.Clock
	usage.Clock = func() time.Time { return noon }
	t.Cleanup(func() { usage.Clock = heldClock })

	kettuAgents := filepath.Join(home, ".kettu", "agents")
	if err := os.CopyFS(
		filepath.Join(kettuAgents, "antigravity~work", ".gemini", "antigravity-cli"),
		os.DirFS(filepath.Join("..", "sessions", "testdata", "agy-t3")),
	); err != nil {
		t.Fatal(err)
	}

	const cxID = "019b1a2c-0000-7000-8000-0000000ce0da"
	raw, err := os.ReadFile(filepath.Join("..", "sessions", "testdata", "codex", "sessions", "2026", "09", "20",
		"rollout-2026-09-20T15-48-28-01a0bdc9-b5fd-7e63-9658-68bc8dce5ecd.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	rolloutBody := strings.NewReplacer(
		"01a0bdc9-b5fd-7e63-9658-68bc8dce5ecd", cxID,
		"2026-09-20T15:", "2026-11-19T10:",
		`"originator":"codex_cli_rs"`, `"originator":"Kettu"`,
	).Replace(string(raw))
	rolloutPath := filepath.Join(kettuAgents, "codex~work", "sessions", "2026", "11", "19",
		"rollout-2026-11-19T10-48-28-"+cxID+".jsonl")
	if err := os.MkdirAll(filepath.Dir(rolloutPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(rolloutPath, []byte(rolloutBody), 0o600); err != nil {
		t.Fatal(err)
	}
	sessions.Reset()

	day, err := DayOf("2026-11-19", time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	// codex~work: 2 calls (8000 input, 14000 cache_read, 500 output, 150 reasoning)
	// antigravity~work: 1 call (1034 input, 200 cache_read, 56 output)
	if day.Calls != 3 || day.Input != 9034 || day.CacheRead != 14200 || day.Output != 556 || day.Reasoning != 150 {
		t.Fatalf("usage:day totals = %+v, want 3 calls (9034 in, 14200 cache_read, 556 out, 150 reasoning)", day.DayTotals)
	}
	for _, want := range []struct {
		id    string
		calls int
	}{
		{"codex", 2},
		{"agy", 1},
	} {
		i := slices.IndexFunc(day.Agents, func(a DayAgent) bool { return a.ID == want.id })
		if i < 0 || day.Agents[i].Calls != want.calls {
			t.Errorf("usage:day agent %s: got %+v, want %d calls", want.id, day.Agents, want.calls)
		}
	}
}
