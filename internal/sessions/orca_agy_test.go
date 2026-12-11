package sessions

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/settings"
)

// orcaAgySlot is the agy data folder Orca runs its chat chat's agy in:
// <userData>/agy-sessions/<the first 32 hex digits of the sha256 of the
// chat id> (antigravitySessionSlotDir, nativeChatScratchFolderName).
func orcaAgySlot(data, chat string) string {
	sum := sha256.Sum256([]byte(chat))
	return filepath.Join(data, "agy-sessions", hex.EncodeToString(sum[:])[:32])
}

// orcaAgyChat is Orca's record of an Antigravity chat: provider
// "antigravity", its last handle the neutral form Orca stores an ACP
// handle in (encodePersistedAgentSessionProviderHandle), agy's
// conversation id the native id.
func orcaAgyChat(t *testing.T, id, conversation, name, source string, updated int64) orcaChat {
	t.Helper()
	return orcaChatWith(t, id, "antigravity", map[string]any{"transport": "acp", "agent": "antigravity", "nativeId": conversation}, name, source, updated)
}

// lyj1115 on X: Orca's Antigravity chats were in no Sessions list. Orca
// runs `agy acp --app-data-dir <slot>` for each chat, so its conversations
// are in a folder of the chat's own under Orca's userData folder, and the
// chats on a sign-in other than Google's in Orca's own agy folder. They are
// listed now, as Antigravity CLI's, read only, by agy's own ids, and named
// as Orca names them.
func TestOrcaAgySessions(t *testing.T) {
	inZone(t, 0)
	setup(t)
	freshOrcaTitles(t)
	data := orcaUserData()
	if data == "" {
		t.Fatal("no userData folder for Orca")
	}
	const (
		chatA    = "5f0c2b8e-6c1d-4a7e-9b3f-2d1e0a9c8b7a"
		chatB    = "7a1e3c9d-2b4f-4e6a-8c5d-1f0e9b8a7c6d"
		chatC    = "0b9c8d7e-6f5a-4b3c-9d2e-1f0a9b8c7d6e"
		agyOwned = "8ac63d53-9162-4a29-af29-bda3428931ae"
		gone     = "3e4f5a6b-7c8d-4e9f-a0b1-c2d3e4f5a6b7"
	)
	// agy's own files, as agy writes them in any data folder (agy 1.5.10):
	// the chat's slot, and Orca's folder for chats on another sign-in
	slot := orcaAgySlot(data, chatA)
	copyTree(t, "testdata/agy-sessions", slot)
	acp := filepath.Join(data, "antigravity-agy-chat", "antigravity-acp")
	copyTree(t, "testdata/agy", acp)
	// a folder in agy-sessions that is no chat's slot is not read
	copyTree(t, "testdata/agy", filepath.Join(data, "agy-sessions", "not-a-slot"))
	orcaStoreHere(t, []orcaChat{
		orcaAgyChat(t, chatA, agyRead, "在 Orca 里改的名字", "user", 300),
		orcaAgyChat(t, chatB, agyOwned, "Orca 起的名字", "", 200),
		orcaAgyChat(t, chatC, gone, "会话文件不在了", "", 200),
		// another agent's chat of the same native id is not agy's name
		orcaChatOf(t, "a1000000-0000-0000-0000-000000000009", "codex", agyTwoTurns, "Codex 的名字", "", 400),
	})
	Reset()

	ss := List(0)
	for _, s := range ss {
		if s.Agent == "agy" && strings.HasPrefix(s.ID, "cindy-") {
			t.Errorf("Orca's agy session with Cindy's prefix: %+v", s)
		}
	}
	read := findAgyConversation(t, ss, agyRead)
	owned := findAgyConversation(t, ss, agyOwned)
	two := findAgyConversation(t, ss, agyTwoTurns)
	findAgyConversation(t, ss, agyNoRow)
	findAgyConversation(t, ss, "2b0e6c1a-1d3e-4f6a-9a51-0f1c2d3e4f5a")
	for want, s := range map[string]Session{"在 Orca 里改的名字": read, "Orca 起的名字": owned, "Hello from the fake.": two} {
		if s.Title != want {
			t.Errorf("%s titled %q, want %q", s.ID, s.Title, want)
		}
	}
	for _, s := range []Session{read, owned, two} {
		if s.ID != filepath.Base(filepath.Dir(filepath.Dir(filepath.Dir(s.Path)))) {
			t.Errorf("Orca's agy session's id %q is not agy's own (%s)", s.ID, s.Path)
		}
		if !s.ReadOnly || s.Resume != "" || s.App != "" {
			t.Errorf("Orca's agy session is not a read-only Antigravity CLI one: %+v", s)
		}
	}
	if !strings.HasPrefix(read.Path, slot+string(filepath.Separator)) || !strings.HasPrefix(owned.Path, acp+string(filepath.Separator)) {
		t.Errorf("read from %s and %s", read.Path, owned.Path)
	}
	tr, err := TranscriptOf(read)
	if err != nil || !slices.ContainsFunc(tr.Parts, func(p Part) bool { return p.Role == "user" && p.Kind == "text" && p.Text != "" }) {
		t.Fatalf("transcript of %s: %v %+v", read.ID, err, tr.Parts)
	}

	// the Requests page's calls, as agy's, by agy's own id
	calls := Calls(time.Time{})
	i := slices.IndexFunc(calls, func(c Call) bool { return c.Agent == "agy" && c.Session == agyRead })
	if i < 0 {
		t.Fatalf("no agy call of Orca's chat: %+v", calls)
	}
	if got, err := ContentOf(calls[i]); err != nil || len(got.Input)+len(got.Output) == 0 {
		t.Fatalf("Orca's agy call's content: %+v, %v", got, err)
	}
	if slices.ContainsFunc(calls, func(c Call) bool { return c.Agent == "cindy" }) {
		t.Error("Orca's agy calls counted as Cindy's")
	}
	titles := Titles([]string{"agy:" + agyRead, "agy:" + gone, "agy:" + agyTwoTurns})
	if titles["agy:"+agyRead] != "在 Orca 里改的名字" || titles["agy:"+gone] != "会话文件不在了" || titles["agy:"+agyTwoTurns] == "Codex 的名字" {
		t.Errorf("Titles: %v", titles)
	}
	if found := Found(); !slices.Contains(found, "agy") || slices.Contains(found, "cindy") {
		t.Errorf("Found() = %v, want agy and no cindy", found)
	}
	// the folder of the chats' slots is named once, not each chat's
	dirs := Dirs()
	for _, want := range []string{filepath.Join(data, "agy-sessions"), acp} {
		if !slices.Contains(dirs, want) {
			t.Errorf("Dirs() = %v, want %s", dirs, want)
		}
	}
	if slices.Contains(dirs, slot) {
		t.Errorf("Dirs() names a chat's slot: %v", dirs)
	}

	// with agy's sessions not read, neither Orca's agy folders nor its
	// names of agy's conversations are
	if err := settings.SetSessionReads(func(*settings.SessionReads) *settings.SessionReads {
		return &settings.SessionReads{Asked: true, Agents: map[string]bool{"claude": true, "codex": true}}
	}); err != nil {
		t.Fatal(err)
	}
	Reset()
	if slices.ContainsFunc(List(0), func(s Session) bool { return s.Agent == "agy" }) {
		t.Error("listed Orca's agy sessions with agy not read")
	}
	if got := Titles([]string{"agy:" + gone}); got["agy:"+gone] != "" {
		t.Errorf("named an agy conversation with agy not read: %v", got)
	}
}

// Orca's agy folders on each system: its userData folder is the one its
// store is in (orcaAppData), and on Windows a Google chat's slot is under
// ~/.gemini/sessions when the userData folder is on another drive than the
// home (resolveAntigravitySessionSlot), a folder no other system has.
func TestOrcaAgyDirsOnEachSystem(t *testing.T) {
	home := t.TempDir()
	t.Setenv("APPDATA", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	const chat = "5f0c2b8e-6c1d-4a7e-9b3f-2d1e0a9c8b7a"
	sum := sha256.Sum256([]byte(chat))
	name := hex.EncodeToString(sum[:])[:32]
	conversation := func(dir string) string {
		t.Helper()
		copyTree(t, "testdata/agy-sessions", dir)
		return dir
	}
	fallback := conversation(filepath.Join(home, ".gemini", "sessions", name))
	// a slot with no conversation yet, and a file of a slot's name
	os.MkdirAll(filepath.Join(home, ".gemini", "sessions", strings.Repeat("0", 32), "conversations-not"), 0o755)
	for goos, appData := range map[string]string{
		"darwin":  filepath.Join(home, "Library", "Application Support"),
		"windows": filepath.Join(home, "AppData", "Roaming"),
		"linux":   filepath.Join(home, ".config"),
	} {
		data := filepath.Join(orcaAppData(goos, home), "orca")
		if data != filepath.Join(appData, "orca") {
			t.Fatalf("%s: Orca's userData %s", goos, data)
		}
		slot := conversation(orcaAgySlot(data, chat))
		agyChat := conversation(filepath.Join(data, "antigravity-agy-chat", "antigravity-acp"))
		legacy := conversation(filepath.Join(data, "antigravity-chat", "antigravity-acp"))
		os.WriteFile(filepath.Join(data, "agy-sessions", strings.Repeat("a", 32)), nil, 0o644)
		want := []string{agyChat, legacy, slot}
		if goos == "windows" {
			want = append(want, fallback)
		}
		if got := orcaAgyDirsIn(goos, home, data); !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", goos, got, want)
		}
		if got := orcaAgyShown(slot); got != filepath.Join(data, "agy-sessions") {
			t.Errorf("%s: slot shown as %s", goos, got)
		}
		if got := orcaAgyShown(agyChat); got != agyChat {
			t.Errorf("%s: Orca's agy folder shown as %s", goos, got)
		}
	}
	if got := orcaAgyDirsIn("linux", home, ""); got != nil {
		t.Errorf("no userData folder: %v", got)
	}
}
