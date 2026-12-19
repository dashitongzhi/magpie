package sessions

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/settings"
)

// Kettu (#10765) keeps each added agent's isolated configuration under
// ~/.kettu/agents/<harness>~<slug>: Codex in codex~<slug>, Claude Code in
// claude-code~<slug> (or claude~<slug>). Their sessions and calls are read
// as Codex's and Claude Code's, read only, without counting any symlinked
// or hard-linked store twice.
func TestKettuHomesSessions(t *testing.T) {
	claudeHome, codexHome := manageSetup(t)
	root := kettuAgentsDir()
	if root == "" {
		t.Fatal("no ~/.kettu/agents folder")
	}
	const (
		kettuLive     = "019b1a2c-0000-7000-8000-0000000ce0d1"
		kettuArchived = "019b1a2c-0000-7000-8000-0000000ce0d2"
		kettuClaude   = "cccccccc-1111-4222-8333-0000000ce0d3"
		kettuClaude2  = "dddddddd-1111-4222-8333-0000000ce0d4"
		workCwd       = "/Users/u/work/kettu-app"
	)
	codexFixture := filepath.Join("testdata", "codex", "sessions", codexDay, codexOwn)
	kettuCodex := []string{`"originator":"codex_cli_rs"`, `"originator":"Kettu"`, "/work/it's", workCwd}
	liveRollout := putOrcaFile(t, codexFixture, mgCX, kettuLive,
		filepath.Join(root, "codex~work", "sessions", codexDay, strings.Replace(codexOwn, mgCX, kettuLive, 1)), kettuCodex...)
	archivedRollout := putOrcaFile(t, codexFixture, mgCX, kettuArchived,
		filepath.Join(root, "codex~team", "archived_sessions", strings.Replace(codexOwn, mgCX, kettuArchived, 1)), kettuCodex...)

	// the user's own rollout hard-linked into a Kettu Codex home is still
	// one session, the user's own writable one
	ownRollout := filepath.Join(codexHome, "sessions", codexDay, codexOwn)
	hardLinked := filepath.Join(root, "codex~work", "sessions", codexDay, codexOwn)
	if err := os.Link(ownRollout, hardLinked); err != nil {
		t.Fatal(err)
	}

	// folders linked to stores already read: skipped, never read twice
	sharedCodex := filepath.Join(root, "codex~shared")
	os.MkdirAll(sharedCodex, 0o755)
	codexSubLink := os.Symlink(filepath.Join(codexHome, "sessions"), filepath.Join(sharedCodex, "sessions")) == nil
	wholeCodexLink := os.Symlink(codexHome, filepath.Join(root, "codex~whole")) == nil
	dupCodexLink := os.Symlink(filepath.Join(root, "codex~work"), filepath.Join(root, "codex~dup")) == nil

	ccFixture := filepath.Join("testdata", "claude", "projects", "-work-app", mgCC+".jsonl")
	claudeTranscript := putOrcaFile(t, ccFixture, mgCC, kettuClaude,
		filepath.Join(root, "claude-code~work", "projects", "-Users-u-work-kettu", kettuClaude+".jsonl"),
		`"cwd":"/work/app"`, `"cwd":"/Users/u/work/kettu"`, `"msg_`, `"msg_kettu1_`, `"req_`, `"req_kettu1_`)
	claudeAliasTranscript := putOrcaFile(t, ccFixture, mgCC, kettuClaude2,
		filepath.Join(root, "claude~backup", "projects", "-Users-u-work-backup", kettuClaude2+".jsonl"),
		`"cwd":"/work/app"`, `"cwd":"/Users/u/work/backup"`, `"msg_`, `"msg_kettu2_`, `"req_`, `"req_kettu2_`)
	sharedClaude := filepath.Join(root, "claude-code~shared")
	os.MkdirAll(sharedClaude, 0o755)
	claudeSubLink := os.Symlink(filepath.Join(claudeHome, "projects"), filepath.Join(sharedClaude, "projects")) == nil

	// non-profile entries in ~/.kettu/agents are ignored
	putOrcaFile(t, codexFixture, mgCX, "019b1a2c-0000-7000-8000-0000000ce0ff",
		filepath.Join(root, "codex~", "sessions", codexDay, strings.Replace(codexOwn, mgCX, "019b1a2c-0000-7000-8000-0000000ce0ff", 1)), kettuCodex...)
	putOrcaFile(t, codexFixture, mgCX, "019b1a2c-0000-7000-8000-0000000ce0fe",
		filepath.Join(root, "codex-plain", "sessions", codexDay, strings.Replace(codexOwn, mgCX, "019b1a2c-0000-7000-8000-0000000ce0fe", 1)), kettuCodex...)
	os.WriteFile(filepath.Join(root, "codex~file"), []byte("not a folder"), 0o600)
	Reset()

	ss := List(0)
	for _, c := range []struct{ agent, id, cwd string }{
		{"codex", kettuLive, workCwd},
		{"codex", kettuArchived, workCwd},
		{"claude", kettuClaude, "/Users/u/work/kettu"},
		{"claude", kettuClaude2, "/Users/u/work/backup"},
	} {
		s := find(t, ss, c.agent, c.id)
		if s.App != "" || !s.ReadOnly || s.Resume != "" {
			t.Errorf("Kettu's %s session %s not read-only native CLI session: %+v", c.agent, c.id, s)
		}
		if s.Cwd != c.cwd || len(s.Models) == 0 || s.Last.IsZero() {
			t.Errorf("Kettu's %s session %s: cwd %q models %v last %v, want %q", c.agent, c.id, s.Cwd, s.Models, s.Last, c.cwd)
		}
	}
	for _, ignored := range []string{"019b1a2c-0000-7000-8000-0000000ce0ff", "019b1a2c-0000-7000-8000-0000000ce0fe"} {
		if slices.ContainsFunc(ss, func(s Session) bool { return s.ID == ignored }) {
			t.Errorf("non-profile folder session %s was listed", ignored)
		}
	}
	own := 0
	for _, s := range ss {
		if s.Agent == "codex" && s.ID == mgCX {
			own++
			if s.ReadOnly || s.Path != ownRollout {
				t.Errorf("the user's own session taken for Kettu's copy: %+v", s)
			}
		}
	}
	if own != 1 {
		t.Errorf("the user's own Codex session listed %d times, want 1", own)
	}

	counts := map[string]int{}
	for _, a := range Agents() {
		counts[a.Agent] = a.Count
	}
	// manageSetup has 1 Codex session and 2 Claude Code sessions of the user's
	if counts["codex"] != 3 || counts["claude"] != 4 {
		t.Errorf("Agents() = %v, want Codex 3 and Claude Code 4", counts)
	}
	if m, ok := findManaged(ListAgent("codex"), kettuLive); !ok || m.Deletable {
		t.Errorf("Kettu's Codex session in ListAgent(codex): %+v, %v (want listed, not deletable)", m, ok)
	}

	byFile := map[string][]Call{}
	for _, c := range Calls(time.Time{}) {
		byFile[c.File] = append(byFile[c.File], c)
	}
	for _, p := range []string{liveRollout, archivedRollout, claudeTranscript, claudeAliasTranscript} {
		if len(byFile[p]) == 0 {
			t.Errorf("no calls from %s", p)
		}
		for _, c := range byFile[p] {
			if c.Agent != "codex" && c.Agent != "claude" {
				t.Errorf("Kettu's call counted as %s's: %+v", c.Agent, c)
			}
		}
	}
	if len(byFile[hardLinked]) != 0 {
		t.Errorf("the user's rollout counted again through hard link: %d calls", len(byFile[hardLinked]))
	}
	if dupCodexLink {
		dupPath := filepath.Join(root, "codex~dup", "sessions", codexDay, filepath.Base(liveRollout))
		if len(byFile[dupPath]) != 0 {
			t.Errorf("duplicate symlinked Kettu Codex profile counted again: %d calls", len(byFile[dupPath]))
		}
	}

	if s, ok := FindOne("claude", kettuClaude); !ok || !s.ReadOnly || s.Cwd != "/Users/u/work/kettu" {
		t.Errorf("FindOne(claude, Kettu's) = %+v, %v", s, ok)
	}
	if got, err := TranscriptOf(find(t, ss, "codex", kettuLive)); err != nil || len(got.Parts) == 0 {
		t.Errorf("Kettu's Codex session transcript: %d parts, %v", len(got.Parts), err)
	}

	dirs := Dirs()
	for _, d := range []string{
		filepath.Join(root, "codex~work"),
		filepath.Join(root, "codex~team"),
		filepath.Join(root, "claude-code~work"),
		filepath.Join(root, "claude~backup"),
	} {
		if !slices.Contains(dirs, d) {
			t.Errorf("Dirs() missing %s: %v", d, dirs)
		}
	}
	if codexSubLink && slices.Contains(dirs, sharedCodex) {
		t.Errorf("Dirs() names symlinked Codex folder %s", sharedCodex)
	}
	if wholeCodexLink && slices.Contains(dirs, filepath.Join(root, "codex~whole")) {
		t.Errorf("Dirs() names whole-home Codex symlink")
	}
	if claudeSubLink && slices.Contains(dirs, sharedClaude) {
		t.Errorf("Dirs() names symlinked Claude folder %s", sharedClaude)
	}
}

// Kettu runs each isolated Antigravity account in
// ~/.kettu/agents/antigravity~<slug>/.gemini/antigravity-cli (with an
// isolated .kettu-usage-probe beside .gemini and optional .gemini/config
// symlink to ~/.gemini/config). Its conversations and calls are listed as
// agy's, read only, without attributing them to agy's own keyring switch
// log or double-counting symlinked folders.
func TestKettuAgySessions(t *testing.T) {
	inZone(t, 0)
	claude, _ := setup(t)
	home := filepath.Join(filepath.Dir(claude), "home")
	root := kettuAgentsDir()
	if root != filepath.Join(home, ".kettu", "agents") {
		t.Fatalf("kettuAgentsDir() = %q, want under %q", root, home)
	}

	// Kettu's isolated Antigravity profile with shared ~/.gemini/config
	// symlink and .kettu-usage-probe directory beside .gemini
	os.MkdirAll(filepath.Join(home, ".gemini", "config"), 0o755)
	adminHome := filepath.Join(root, "antigravity~work")
	adminAgy := filepath.Join(adminHome, ".gemini", "antigravity-cli")
	copyTree(t, "testdata/agy-t3", adminAgy)
	os.MkdirAll(filepath.Join(adminHome, ".kettu-usage-probe"), 0o755)
	_ = os.Symlink(filepath.Join(home, ".gemini", "config"), filepath.Join(adminHome, ".gemini", "config"))

	// a second isolated profile with agy's multi-conversation fixture
	ai2Agy := filepath.Join(root, "antigravity~team", ".gemini", "antigravity-cli")
	copyTree(t, "testdata/agy-sessions", ai2Agy)

	// an added profile with no conversations yet, and links to existing stores
	os.MkdirAll(filepath.Join(root, "antigravity~empty", ".gemini", "antigravity-cli"), 0o755)
	os.MkdirAll(AgyDir(), 0o755)
	os.MkdirAll(filepath.Join(AgyDir(), "brain"), 0o755)
	os.MkdirAll(filepath.Join(root, "antigravity~linked", ".gemini"), 0o755)
	_ = os.Symlink(AgyDir(), filepath.Join(root, "antigravity~linked", ".gemini", "antigravity-cli"))
	_ = os.Symlink(adminHome, filepath.Join(root, "antigravity~dup"))
	Reset()

	const t3Conv = "f8dd5efd-4ce8-499e-8359-ac13b3b2dd03"
	var agyCalls []Call
	for _, call := range Calls(time.Time{}) {
		if call.Agent == "agy" && call.Session == t3Conv {
			agyCalls = append(agyCalls, call)
		}
	}
	if len(agyCalls) != 1 {
		t.Fatalf("want 1 call for Kettu's antigravity~work conversation, got %d: %+v", len(agyCalls), agyCalls)
	}
	at, _ := time.Parse(time.RFC3339, "2026-11-19T01:06:24Z")
	want := Tokens{Input: 1034, CacheRead: 200, Output: 56}
	if g := agyCalls[0]; !g.Time.Equal(at) || g.Tokens != want {
		t.Errorf("call %v %+v, want %v %+v", g.Time, g.Tokens, at, want)
	}
	if OnAgyOwnSignIn("agy", t3Conv) {
		t.Error("Kettu's isolated Antigravity profile was treated as agy's own keyring sign-in")
	}

	ss := List(0)
	read := findAgyConversation(t, ss, agyRead)
	if !read.ReadOnly || read.Resume != "" || read.App != "" {
		t.Errorf("Kettu's agy session is not read-only Antigravity CLI: %+v", read)
	}
	if !strings.HasPrefix(read.Path, ai2Agy+string(filepath.Separator)) {
		t.Errorf("read from %s, want under %s", read.Path, ai2Agy)
	}
	if tr, err := TranscriptOf(read); err != nil || len(tr.Parts) == 0 {
		t.Fatalf("TranscriptOf(%s): %v %+v", read.ID, err, tr.Parts)
	}
	i := slices.IndexFunc(Calls(time.Time{}), func(c Call) bool { return c.Agent == "agy" && c.Session == agyRead })
	if i < 0 {
		t.Fatalf("no agy call for %s", agyRead)
	}
	if got, err := ContentOf(Calls(time.Time{})[i]); err != nil || len(got.Input)+len(got.Output) == 0 {
		t.Fatalf("Kettu's agy call content: %+v, %v", got, err)
	}

	dirs := Dirs()
	for _, wantDir := range []string{adminAgy, ai2Agy} {
		if !slices.Contains(dirs, wantDir) {
			t.Errorf("Dirs() missing %s: %v", wantDir, dirs)
		}
	}
	for _, unwanted := range []string{
		filepath.Join(root, "antigravity~empty", ".gemini", "antigravity-cli"),
		filepath.Join(root, "antigravity~linked", ".gemini", "antigravity-cli"),
		filepath.Join(root, "antigravity~dup", ".gemini", "antigravity-cli"),
	} {
		if slices.Contains(dirs, unwanted) {
			t.Errorf("Dirs() unexpectedly contains %s: %v", unwanted, dirs)
		}
	}

	if err := settings.SetSessionReads(func(*settings.SessionReads) *settings.SessionReads {
		return &settings.SessionReads{Asked: true, Agents: map[string]bool{"claude": true, "codex": true}}
	}); err != nil {
		t.Fatal(err)
	}
	Reset()
	if slices.ContainsFunc(List(0), func(s Session) bool { return s.Agent == "agy" }) {
		t.Error("listed Kettu's agy sessions with agy turned off")
	}
	if slices.ContainsFunc(Calls(time.Time{}), func(c Call) bool { return c.Agent == "agy" }) {
		t.Error("read Kettu's agy calls with agy turned off")
	}
}

// Found detects agy, codex and claude when only Kettu's ~/.kettu/agents/*
// stores exist, and turning each agent off stops reading its Kettu folders.
func TestKettuHomesFollowConsent(t *testing.T) {
	claudeHome, codexHome := manageSetup(t)
	os.RemoveAll(claudeHome)
	os.RemoveAll(codexHome)
	root := kettuAgentsDir()

	const (
		cxID = "019b1a2c-0000-7000-8000-0000000ce0e1"
		ccID = "eeeeeeee-1111-4222-8333-0000000ce0e2"
	)
	putOrcaFile(t, filepath.Join("testdata", "codex", "sessions", codexDay, codexOwn), mgCX, cxID,
		filepath.Join(root, "codex~solo", "sessions", codexDay, strings.Replace(codexOwn, mgCX, cxID, 1)))
	putOrcaFile(t, filepath.Join("testdata", "claude", "projects", "-work-app", mgCC+".jsonl"), mgCC, ccID,
		filepath.Join(root, "claude-code~solo", "projects", "-p", ccID+".jsonl"))
	copyTree(t, "testdata/agy-t3", filepath.Join(root, "antigravity~solo", ".gemini", "antigravity-cli"))
	Reset()

	found := Found()
	for _, want := range []string{"agy", "codex", "claude"} {
		if !slices.Contains(found, want) {
			t.Errorf("Found() = %v, want %s from Kettu's isolated homes alone", found, want)
		}
	}

	if err := SetReads(new(bool), map[string]bool{"agy": false, "claude": false, "codex": false}); err != nil {
		t.Fatal(err)
	}
	Reset()
	if l := List(0); len(l) != 0 {
		t.Errorf("List read %d sessions with agy, codex and claude off: %+v", len(l), l)
	}
	if c := Calls(time.Time{}); len(c) != 0 {
		t.Errorf("Calls read %d calls with agy, codex and claude off: %+v", len(c), c)
	}
	if f := traceLineFiles(); len(f) != 0 {
		t.Errorf("traceLineFiles listed %d files", len(f))
	}
	if _, ok := FindOne("claude", ccID); ok {
		t.Error("FindOne read Kettu's Claude Code folder while off")
	}
}
