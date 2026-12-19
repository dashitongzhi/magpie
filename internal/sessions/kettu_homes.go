package sessions

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/dirent"
)

// Kettu (kettu.sh, read at v0.1.84) runs each default harness in the CLI's
// own folder, already read, and makes a folder under ~/.kettu/agents/<id>
// (AgentFolders in src/main, KETTU_HOME_FOLDER ".kettu" and AGENTS_FOLDER
// "agents") for each added agent (<harness>~<slug>, ADDED_AGENT in
// src/shared/agents.ts):
//
//   - Antigravity CLI: ~/.kettu/agents/antigravity~<slug>/.gemini/antigravity-cli,
//     run with --gemini-dir <folder>/.gemini and AGY_CLI_FORCE_FILE_TOKEN_STORAGE=1,
//     with agy's usual brain, conversations and conversation_summaries.db
//     (and an empty <folder>/.kettu-usage-probe beside .gemini for quota probes).
//   - Codex: ~/.kettu/agents/codex~<slug>, run as CODEX_HOME, with sessions
//     and archived_sessions.
//   - Claude Code: ~/.kettu/agents/claude-code~<slug> (or claude~<slug>),
//     run as CLAUDE_CONFIG_DIR, with transcripts in projects.
//
// As with Orca's homes (orca_homes.go), they stay Antigravity CLI's, Codex's
// and Claude Code's sessions, as the gateway counts Kettu's Codex turns as
// Codex's (codexHostOf, TestKettuIsOnlyARequestClient), and are read only:
// resuming or deleting one belongs to the folder Kettu gave it, and any
// folder linked to one already read is skipped.

// kettuAgentsDir is ~/.kettu/agents, where Kettu keeps its added agents'
// isolated folders: "" when the home folder isn't known.
func kettuAgentsDir() string {
	home, err := appdir.Home()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".kettu", "agents")
}

// kettuAddedDirs are the added-agent folders in ~/.kettu/agents whose names
// begin with one of prefixes ("codex~", "antigravity~", …) followed by a
// profile slug.
func kettuAddedDirs(prefixes ...string) []string {
	return kettuAddedDirsIn(kettuAgentsDir(), prefixes...)
}

func kettuAddedDirsIn(root string, prefixes ...string) []string {
	if root == "" {
		return nil
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	var out, links []string
	for _, e := range entries {
		name := e.Name()
		for _, p := range prefixes {
			if rest, ok := strings.CutPrefix(name, p); ok && rest != "" {
				if e.IsDir() {
					out = append(out, filepath.Join(root, name))
				} else if dirent.IsFolder(root, e) {
					links = append(links, filepath.Join(root, name))
				}
				break
			}
		}
	}
	return append(out, links...)
}

// kettuAgyDirsFrom are the agy data folders of Kettu's added Antigravity
// agents, those with conversations that are not already in sources (nor a
// link to one).
func kettuAgyDirsFrom(sources []agySource) []string {
	homes := kettuAddedDirs("antigravity~")
	if len(homes) == 0 {
		return nil
	}
	theirs := make([]string, len(sources))
	for i, s := range sources {
		theirs[i] = s.dir
	}
	var out []string
	for _, h := range homes {
		d := filepath.Join(h, ".gemini", "antigravity-cli")
		if !dirOK(filepath.Join(d, "brain")) && !dirOK(filepath.Join(d, "conversations")) {
			continue
		}
		if slices.ContainsFunc(theirs, func(t string) bool {
			return sameFolder(d, t) ||
				sameFolder(filepath.Join(d, "brain"), filepath.Join(t, "brain")) ||
				sameFolder(filepath.Join(d, "conversations"), filepath.Join(t, "conversations"))
		}) {
			continue
		}
		out = append(out, d)
		theirs = append(theirs, d)
	}
	return out
}

// kettuCodexDirs are the Codex homes of Kettu's added Codex agents, those
// with sessions.
func kettuCodexDirs() []string {
	var out []string
	for _, h := range kettuAddedDirs("codex~") {
		if dirOK(filepath.Join(h, "sessions")) || dirOK(filepath.Join(h, "archived_sessions")) {
			out = append(out, h)
		}
	}
	return out
}

// kettuClaudeDirs are the Claude Code folders of Kettu's added Claude Code
// agents, those with transcripts.
func kettuClaudeDirs() []string {
	var out []string
	for _, h := range kettuAddedDirs("claude-code~", "claude~") {
		if dirOK(filepath.Join(h, "projects")) {
			out = append(out, h)
		}
	}
	return out
}

// kettuCodexFiles are the rollouts in Kettu's added Codex homes that are
// not already in theirs or lists, read only.
func kettuCodexFiles(theirs []string, lists [][]file) [][]file {
	if !Reads("codex") {
		return nil
	}
	dirs := kettuCodexDirs()
	if len(dirs) == 0 {
		return nil
	}
	theirs = append(slices.Clip(theirs), orcaCodexDirs()...)
	var out [][]file
	for _, dir := range dirs {
		if slices.ContainsFunc(theirs, func(t string) bool { return sameFolder(dir, t) }) {
			continue
		}
		if !orcaOwnFolder(dir, "sessions", theirs) && !orcaOwnFolder(dir, "archived_sessions", theirs) {
			continue
		}
		theirs = append(theirs, dir)
		fs := orcaCopies(codexFilesIn(dir), lists)
		key := "kettu-codex\x00" + dir
		s := sameFiles{last: keptFiles(key)}
		for _, f := range fs {
			f.readOnly = true
			s.add(f)
		}
		out = append(out, sameAsKept(key, &s))
	}
	return out
}

// kettuClaudeOwnDirs are Kettu's added Claude Code folders that are no link
// to one of theirs (nor to Orca's).
func kettuClaudeOwnDirs(theirs []string) []string {
	dirs := kettuClaudeDirs()
	if len(dirs) == 0 {
		return nil
	}
	theirs = append(slices.Clip(theirs), orcaClaudeDirs()...)
	var out []string
	for _, dir := range dirs {
		if slices.ContainsFunc(theirs, func(t string) bool { return sameFolder(dir, t) }) {
			continue
		}
		if orcaOwnFolder(dir, "projects", theirs) {
			out = append(out, dir)
			theirs = append(theirs, dir)
		}
	}
	return out
}

// kettuClaudeFiles are the Claude Code transcripts in Kettu's added Claude
// Code folders, read only, and the folder of each list.
func kettuClaudeFiles(theirs []string) (dirs []string, lists [][]file) {
	if !Reads("claude") {
		return nil, nil
	}
	for _, dir := range kettuClaudeOwnDirs(theirs) {
		key := "kettu-claude\x00" + dir
		s := sameFiles{last: keptFiles(key)}
		for _, f := range ccFiles("claude", dir) {
			f.readOnly = true
			s.add(f)
		}
		dirs = append(dirs, dir)
		lists = append(lists, sameAsKept(key, &s))
	}
	return dirs, lists
}

// kettuFolders are Kettu's added session folders magpie reads, for Found
// and Dirs: each home's own (not a link to the user's or Orca's).
func kettuFolders() (codex, claude []string) {
	cxDirs := kettuCodexDirs()
	ccDirs := kettuClaudeDirs()
	if len(cxDirs) == 0 && len(ccDirs) == 0 {
		return nil, nil
	}
	if len(cxDirs) > 0 {
		cx := append(slices.Clip(CodexDirs()), orcaCodexDirs()...)
		for _, d := range cxDirs {
			if slices.ContainsFunc(cx, func(t string) bool { return sameFolder(d, t) }) {
				continue
			}
			added := false
			for _, sub := range []string{"sessions", "archived_sessions"} {
				if orcaOwnFolder(d, sub, cx) {
					codex = append(codex, filepath.Join(d, sub))
					added = true
				}
			}
			if added {
				cx = append(cx, d)
			}
		}
	}
	if len(ccDirs) > 0 {
		for _, d := range kettuClaudeOwnDirs(ClaudeDirs()) {
			claude = append(claude, filepath.Join(d, "projects"))
		}
	}
	return codex, claude
}
