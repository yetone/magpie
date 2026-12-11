package sessions

import (
	"os"
	"path/filepath"
	"runtime"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/dirent"
	"github.com/yetone/magpie/internal/lazyre"
)

// Orca (github.com/stablyai/orca, read at e7394f64) runs the user's own
// Codex and Claude Code for its chats and its bots (Slack, Linear and
// GitHub bots run on them, in ~/.orca/bots/<folder>). On the system's own
// account they write in ~/.codex and ~/.claude, which magpie reads
// already. On an account the user signs in in Orca, they write in a home
// of Orca's, under its userData folder, which nothing read: lyj1115 on X
// asked for Orca's bot chats that never went through the gateway.
//
//   - Codex: <userData>/codex-runtime-home/home, the home Orca mirrors
//     the selected account into (its resolveOrcaManagedCodexHomePath),
//     and <userData>/codex-accounts/<account>/home, each account's own
//     (codex-managed-home-lifecycle); a bot's Codex runs in its account's
//     home too (bot-tools-host's CODEX_HOME).
//   - Claude Code: <userData>/claude-profiles/<account>/home, each
//     account's CLAUDE_CONFIG_DIR (claude-profile-paths), its
//     transcripts in projects.
//
// With history shared across accounts (Orca's default) an account home's
// sessions, archived_sessions and projects are links to the user's own
// folders, already read, and are not read twice; the mirror home holds a
// hard link of each of the user's own rollouts, which is the user's own
// (orcaCopies). What is left is Orca's alone. They stay Codex's and
// Claude Code's sessions, as the gateway counts Orca's Codex turns as
// Codex's (codexForHost), named by Orca (orca_titles.go), and read only:
// Orca keeps its own record of each chat beside them, and resuming one
// needs Orca's home.

// orcaUserData is Orca's Electron userData folder, where OrcaTitleDBPath's
// store is: "" when the home folder isn't known.
func orcaUserData() string {
	home, err := appdir.Home()
	if err != nil {
		return ""
	}
	return filepath.Join(orcaAppData(runtime.GOOS, home), "orca")
}

// orcaCodexDirs are the Codex homes Orca runs Codex in, those there.
func orcaCodexDirs() []string {
	data := orcaUserData()
	if data == "" {
		return nil
	}
	homes := []string{filepath.Join(data, "codex-runtime-home", "home")}
	accounts, _ := filepath.Glob(filepath.Join(data, "codex-accounts", "*", "home"))
	homes = append(homes, accounts...)
	var out []string
	for _, h := range homes {
		if dirOK(filepath.Join(h, "sessions")) || dirOK(filepath.Join(h, "archived_sessions")) {
			out = append(out, h)
		}
	}
	return out
}

// orcaClaudeDirs are the Claude Code folders Orca runs Claude Code in,
// those with transcripts.
func orcaClaudeDirs() []string {
	data := orcaUserData()
	if data == "" {
		return nil
	}
	homes, _ := filepath.Glob(filepath.Join(data, "claude-profiles", "*", "home"))
	var out []string
	for _, h := range homes {
		if dirOK(filepath.Join(h, "projects")) {
			out = append(out, h)
		}
	}
	return out
}

// orcaOwnFolder is whether the folder sub of Orca's home dir is not one of
// the user's homes' own (theirs), so is read as Orca's: one that is there
// and is no link to theirs.
func orcaOwnFolder(dir, sub string, theirs []string) bool {
	folder := filepath.Join(dir, sub)
	if !dirOK(folder) {
		return false
	}
	// a link Orca made to the user's own folder, read there already
	for _, t := range theirs {
		if sameFolder(folder, filepath.Join(t, sub)) {
			return false
		}
	}
	return true
}

// orcaCodexFiles are the rollouts in Orca's Codex homes that are not the
// user's own (orcaCopies), read only. theirs are the user's own Codex
// homes and lists the rollouts read from them.
func orcaCodexFiles(theirs []string, lists [][]file) [][]file {
	if !Reads("codex") {
		return nil
	}
	var out [][]file
	for _, dir := range orcaCodexDirs() {
		if !orcaOwnFolder(dir, "sessions", theirs) && !orcaOwnFolder(dir, "archived_sessions", theirs) {
			continue
		}
		fs := orcaCopies(codexFilesIn(dir), lists)
		key := "orca-codex\x00" + dir
		s := sameFiles{last: keptFiles(key)}
		for _, f := range fs {
			f.readOnly = true
			s.add(f)
		}
		out = append(out, sameAsKept(key, &s))
	}
	return out
}

// orcaCopies are fs without the rollouts that are the user's own: Orca
// hard-links each of the user's rollouts into its mirror home
// (linkCodexSessionFile), so one of the same name, size and time as one
// in lists is that one. Told apart by what was listed, not by a stat of
// each: a mirror holds every rollout the user has. A copy that differs
// is left to distinctCodexFiles.
func orcaCopies(fs []file, lists [][]file) []file {
	if len(fs) == 0 {
		return fs
	}
	type stamp struct {
		size int64
		mod  modTime
	}
	mine := make(map[string]stamp, len(fs))
	for _, f := range fs {
		mine[filepath.Base(f.path)] = stamp{f.size, f.mod}
	}
	same := map[string]bool{}
	for _, l := range lists {
		for _, f := range l {
			name := filepath.Base(f.path)
			if s, ok := mine[name]; ok && s == (stamp{f.size, f.mod}) {
				same[name] = true
			}
		}
	}
	if len(same) == 0 {
		return fs
	}
	out := make([]file, 0, len(fs)-len(same))
	for _, f := range fs {
		if !same[filepath.Base(f.path)] {
			out = append(out, f)
		}
	}
	return out
}

// orcaClaudeOwnDirs are Orca's Claude Code folders whose projects is no
// link to one of theirs, the user's own Claude Code folders.
func orcaClaudeOwnDirs(theirs []string) []string {
	var out []string
	for _, dir := range orcaClaudeDirs() {
		if orcaOwnFolder(dir, "projects", theirs) {
			out = append(out, dir)
		}
	}
	return out
}

// orcaClaudeFiles are the Claude Code transcripts in Orca's account
// folders whose projects is no link to one of theirs, the user's own
// Claude Code folders, read only, and the folder of each list.
func orcaClaudeFiles(theirs []string) (dirs []string, lists [][]file) {
	if !Reads("claude") {
		return nil, nil
	}
	for _, dir := range orcaClaudeOwnDirs(theirs) {
		key := "orca-claude\x00" + dir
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

// orcaFolders are Orca's session folders magpie reads, for the Sessions
// page's list of folders and their access: each home's own (not a link
// to the user's).
func orcaFolders() (codex, claude []string) {
	cx, cc := CodexDirs(), ClaudeDirs()
	for _, d := range orcaCodexDirs() {
		for _, sub := range []string{"sessions", "archived_sessions"} {
			if orcaOwnFolder(d, sub, cx) {
				codex = append(codex, filepath.Join(d, sub))
			}
		}
	}
	for _, d := range orcaClaudeOwnDirs(cc) {
		claude = append(claude, filepath.Join(d, "projects"))
	}
	return codex, claude
}

// Orca (read at f580700b) runs Antigravity CLI for each of its Antigravity
// chats as `agy acp --gemini-dir <home> --app-data-dir <slot>`, so every
// chat has an agy data folder of its own, with agy's usual brain,
// conversations and conversation_summaries.db in it, which nothing read
// (lyj1115 on X):
//
//   - <userData>/agy-sessions/<slot>, the slot being the first 32 hex
//     digits of the sha256 of Orca's chat id (antigravity-session-store's
//     antigravitySessionSlotDir, native-chat-scratch-folder's
//     nativeChatScratchFolderName); agy is handed it relative to the
//     home, and where that can't be (Windows, userData on another drive
//     than the home) it is <home>/sessions/<slot> instead
//     (resolveAntigravitySessionSlot). The home is ~/.gemini for a chat
//     on a Google account, Orca's own folder below for any other.
//   - <userData>/antigravity-agy-chat/antigravity-acp, the canonical
//     folder of the chats on any other sign-in (antigravity-agy-orca-home,
//     antigravityCanonicalAppDataDir): Orca moves a conversation from it
//     into the chat's slot when the chat resumes it, and a copy or fork
//     back into it.
//   - <userData>/antigravity-chat/antigravity-acp, where the server Orca
//     ran before kept its chats (antigravity-chat-home), which agy reads in
//     place.
//
// A Google chat's canonical folder is ~/.gemini/antigravity-cli, agy's own
// (AgyDir). They stay Antigravity CLI's sessions, read only, named by
// Orca (orca_titles.go): Orca's record of the chat names the conversation
// by agy's own id.

// orcaSlotName is the name of one chat's folder in agy-sessions.
var orcaSlotName = lazyre.New(`^[0-9a-f]{32}$`)

// orcaAgyDirs are the agy data folders Orca runs its Antigravity chats in,
// those with conversations.
func orcaAgyDirs() []string {
	home, err := appdir.Home()
	if err != nil {
		return nil
	}
	return orcaAgyDirsIn(runtime.GOOS, home, orcaUserData())
}

// orcaAgyDirsIn are orcaAgyDirs with Orca's userData folder data and the
// home folder home, on goos.
func orcaAgyDirsIn(goos, home, data string) []string {
	if data == "" {
		return nil
	}
	dirs := []string{
		filepath.Join(data, "antigravity-agy-chat", "antigravity-acp"),
		filepath.Join(data, "antigravity-chat", "antigravity-acp"),
	}
	for _, root := range orcaAgySlotRoots(goos, home, data) {
		entries, _ := os.ReadDir(root)
		for _, e := range entries {
			if orcaSlotName.MatchString(e.Name()) && dirent.IsFolder(root, e) {
				dirs = append(dirs, filepath.Join(root, e.Name()))
			}
		}
	}
	var out []string
	for _, d := range dirs {
		if dirOK(filepath.Join(d, "brain")) || dirOK(filepath.Join(d, "conversations")) {
			out = append(out, d)
		}
	}
	return out
}

// orcaAgySlotRoots are the folders Orca makes its chats' slots in on goos:
// <userData>/agy-sessions, and on Windows <home>/.gemini/sessions too, for
// a Google chat whose slot can't be named from ~/.gemini.
func orcaAgySlotRoots(goos, home, data string) []string {
	roots := []string{filepath.Join(data, "agy-sessions")}
	if goos == "windows" && home != "" {
		roots = append(roots, filepath.Join(home, ".gemini", "sessions"))
	}
	return roots
}

// orcaAgyShown is the folder the Sessions page names for dir, one of
// orcaAgyDirs: a chat's slot by the folder of slots it is in.
func orcaAgyShown(dir string) string {
	if orcaSlotName.MatchString(filepath.Base(dir)) {
		return filepath.Dir(dir)
	}
	return dir
}
