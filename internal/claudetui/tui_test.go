package claudetui

import (
	"bufio"
	"bytes"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/yetone/magpie/internal/testenv"
	"github.com/yetone/magpie/internal/tuidrive"
	"golang.org/x/text/unicode/norm"
)

// The test binary is also the shim (MAGPIE_TUI_TEST=shim) and a fake
// Claude Code (MAGPIE_TUI_TEST=claude): interactive, it shows a prompt,
// writes each line typed into its transcript as a turn answered "echo:
// <line>"; with -p it answers each stream-json line with a -p result.
func TestMain(m *testing.M) {
	switch os.Getenv("MAGPIE_TUI_TEST") {
	case "shim":
		// FAKE_IMAGE_PAD: imagePad, as another system's
		if pad := os.Getenv("FAKE_IMAGE_PAD"); pad != "" {
			imagePad, _ = strconv.Atoi(pad)
		}
		// FAKE_SENT_WAIT: sentWait, Enter's spacing in send
		if d, err := time.ParseDuration(os.Getenv("FAKE_SENT_WAIT")); err == nil {
			sentWait = d
		}
		// FAKE_PASTE_WAIT, FAKE_WHOLE_WAIT: pasteWait, wholeWait
		if d, err := time.ParseDuration(os.Getenv("FAKE_PASTE_WAIT")); err == nil {
			pasteWait = d
		}
		if d, err := time.ParseDuration(os.Getenv("FAKE_WHOLE_WAIT")); err == nil {
			wholeWait = d
		}
		// FAKE_TYPED: typedHead and typedTail, in bytes
		if h, t, ok := strings.Cut(os.Getenv("FAKE_TYPED"), ","); ok {
			typedHead, _ = strconv.Atoi(h)
			typedTail, _ = strconv.Atoi(t)
		}
		if err := Run(os.Args[1:]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	case "claude":
		fakeClaude(os.Args[1:])
		os.Exit(0)
	}
	// the tests run in a home of their own, never the user's: Bun, which
	// TestTapPutsTheGuardFilesSafeguards runs, writes its transpiler cache
	// under the home's .bun or $XDG_CACHE_HOME/bun
	os.Exit(testenv.Run(m))
}

// The package's tests run in testenv's home, never the user's (#5248).
func TestRunsInAHomeOfItsOwn(t *testing.T) {
	if home := os.Getenv(testenv.Marker); home == "" || os.Getenv("HOME") != home {
		t.Fatal("TestMain left the tests in the user's own home")
	}
}

// trustScreen is how Claude Code 2.1.329 first draws its trust question,
// as a real run drew it in a sandbox (its folder /private/tmp/
// magpie-trust-fixture): headed "Quick safety check", the No row first,
// and "trust this folder" in the Yes row alone.
//
//go:embed testdata/trust-2.1.329.bin
var trustScreen []byte

// fakeTrust asks whether to trust the folder as Claude Code 2.1.329 does
// (trustScreen): "No, exit" chosen, the keys before it listens lost, and
// nothing drawn again until a key moves the choice, when its two rows
// are, as 2.1.329 draws them. Enter on No exits. With always, it never listens, as a
// question whose answer never goes through.
func fakeTrust(r *bufio.Reader, always bool) {
	var mu sync.Mutex
	yes, deaf := false, true
	first := true
	draw := func() {
		if first {
			first = false
			_, _ = os.Stdout.Write(trustScreen)
			return
		}
		// 2.1.329's own redraw on a key (its cursor left on the No row
		// it started from)
		marks := map[bool]string{true: "\x1b[38;2;177;185;249m❯", false: " "}
		fmt.Printf("\x1b[?2026h\x1b[1D\x1b[4B\r\x1b[1C\x1b[4A%s\x1b[4GNo, exit\x1b[39m\r\x1b[1C\x1b[1B%s\x1b[4GYes, I trust this folder\x1b[39m\r\r\n\r\n\r\n\x1b[1C\x1b[4A\x1b[?2026l", marks[!yes], marks[yes])
	}
	draw()
	time.AfterFunc(150*time.Millisecond, func() {
		if always {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		deaf, yes = false, false
	})
	for {
		c, err := r.ReadByte()
		if err != nil {
			os.Exit(0)
		}
		if c == 0x1b {
			seq := make([]byte, 2)
			if _, err := io.ReadFull(r, seq); err != nil {
				os.Exit(0)
			}
			c = seq[1]
		}
		mu.Lock()
		switch {
		case deaf:
		case c == 'B' || c == 'A':
			yes = c == 'B'
			draw()
		case c == '\r' && !yes:
			os.Exit(1)
		case c == '\r':
			mu.Unlock()
			return
		}
		mu.Unlock()
	}
}

// fakeBypass shows Claude Code's Bypass Permissions disclaimer, drawn
// where it runs with --dangerously-skip-permissions and its config
// folder hasn't accepted it once (2.1.295): "No, exit" chosen, and drawn
// again on No once it listens, the keys before that lost. Enter on No
// exits. With always, it never listens, as a question whose answer never
// goes through.
func fakeBypass(r *bufio.Reader, always bool) {
	var mu sync.Mutex
	yes, deaf := false, true
	draw := func() {
		marks := map[bool]string{true: "\x1b[38;2;177;185;249m❯\x1b[39m", false: " "}
		fmt.Printf("\x1b[2J\x1b[H───── WARNING: Claude Code running in Bypass\x1b[1CPermissions\x1b[1Cmode\r\n\r\nIn\x1b[1CBypass\x1b[1CPermissions\x1b[1Cmode,\x1b[1CClaude\x1b[1CCode\x1b[1Cwill\x1b[1Cnot\x1b[1Cask\r\nfor\x1b[1Cyour\x1b[1Capproval\x1b[1Cbefore\x1b[1Crunning\x1b[1Cpotentially\r\ndangerous\x1b[1Ccommands.\r\n\r\n\x1b[2G%s\x1b[4GNo,\x1b[8Gexit\r\n\x1b[2G%s\x1b[4GYes,\x1b[9GI\x1b[11Gaccept\r\n\r\n Enter to confirm · Esc to cancel\r\n", marks[!yes], marks[yes])
	}
	draw()
	time.AfterFunc(150*time.Millisecond, func() {
		if always {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		deaf, yes = false, false
		draw()
	})
	for {
		c, err := r.ReadByte()
		if err != nil {
			os.Exit(0)
		}
		if c == 0x1b {
			seq := make([]byte, 2)
			if _, err := io.ReadFull(r, seq); err != nil {
				os.Exit(0)
			}
			c = seq[1]
		}
		mu.Lock()
		switch {
		case deaf:
		case c == 'B' || c == 'A':
			yes = c == 'B'
			draw()
		case c == '\r' && !yes:
			os.Exit(1)
		case c == '\r':
			mu.Unlock()
			return
		}
		mu.Unlock()
	}
}

// fakeOnboard shows Claude Code 2.1.316's onboarding where its config
// folder has none done (FAKE_ONBOARD set): the text style, the security
// notes, and with "terminal" whether to set up the terminal. Each is
// drawn again 150ms after it is first, the keys before that lost; Enter
// goes on, and Esc skips the terminal setup, whose Enter (Yes) is written
// down as "terminal-set-up". Gone through, it writes "onboarded" in the
// config folder, and shows none of it again. With "stuck" the notes come
// back after each Enter.
func fakeOnboard(r *bufio.Reader, how string) {
	cfg := os.Getenv("CLAUDE_CONFIG_DIR")
	if _, err := os.Stat(filepath.Join(cfg, "onboarded")); err == nil {
		return
	}
	screens := []string{
		"\r\n Let's get started.\r\n\r\n Choose\x1b[1Cthe text style that looks best with your terminal\r\n ❯ 1. Dark mode ✔\r\n   2. Light mode\r\n",
		// a space a move of the cursor or a no-break space, as 2.1.316
		// draws them
		"\r\n Security\x1b[1Cnotes:\r\n\r\n 1. Claude can make mistakes\r\n    You should always review Claude's responses\r\n\r\n 2. Due to prompt injection risks, only use it with code you trust\r\n\r\n Press\u00a0Enter\x1b[1Cto\x1b[1Ccontinue…\r\n",
	}
	if how == "terminal" {
		screens = append(screens, "\r\n Use Claude Code's terminal\x1b[1Csetup?\r\n\r\n For the optimal coding experience, enable the recommended settings\r\n for your terminal: Option+Enter for newlines and no audible bell\r\n\r\n ❯ 1. Yes, use recommended settings\r\n   2. No, maybe later with /terminal-setup\r\n\r\n Enter to confirm · Esc to skip\r\n")
	}
	for i := 0; i < len(screens); i++ {
		fmt.Print("\x1b[2J\x1b[H" + screens[i])
		deaf := make(chan struct{})
		time.AfterFunc(150*time.Millisecond, func() {
			fmt.Print("\x1b[2J\x1b[H" + screens[i])
			close(deaf)
		})
		for {
			c, err := r.ReadByte()
			if err != nil {
				os.Exit(0)
			}
			select {
			case <-deaf:
			default:
				continue
			}
			terminal := strings.Contains(screens[i], "terminal\x1b[1Csetup")
			if c == '\r' && terminal {
				_ = os.WriteFile(filepath.Join(cfg, "terminal-set-up"), nil, 0o600)
			}
			if c == '\r' && how == "stuck" && i == 1 {
				i--
				break
			}
			if c == '\r' || c == 0x1b && terminal {
				break
			}
		}
	}
	_ = os.MkdirAll(cfg, 0o700)
	_ = os.WriteFile(filepath.Join(cfg, "onboarded"), nil, 0o600)
}

// fakeChrome shows Claude Code 2.1.319's Claude in Chrome offer, drawn
// where the extension is found and no answer is recorded: "No, keep
// browser tools off" chosen. As 2.1.319's dialogs do, it turns away a key
// that comes within refuse of its opening and draws nothing again for it;
// a later Esc is the offer declined, recorded in the config folder, and
// it isn't shown again. With "deaf" it takes no key.
func fakeChrome(r *bufio.Reader, how string) {
	cfg := os.Getenv("CLAUDE_CONFIG_DIR")
	if _, err := os.Stat(filepath.Join(cfg, "chrome-declined")); err == nil {
		return
	}
	const refuse = 700 * time.Millisecond
	fmt.Print("\x1b[2J\x1b[H\r\n ╭───────────────────────────────────────╮\r\n │\x1b[1CClaude\x1b[1Cin\x1b[1CChrome\x1b[1Cextension\x1b[1Cdetected\r\n │\r\n │ Claude will use your Chrome browser by default — navigating sites,\r\n │ filling forms, and capturing screenshots in your existing session.\r\n │\r\n │\x1b[1C\x1b[38;2;177;185;249m❯\x1b[39m\x1b[1CNo,\x1b[1Ckeep\x1b[1Cbrowser\x1b[1Ctools\x1b[1Coff\r\n │   Yes, use my browser\r\n ╰───────────────────────────────────────╯\r\n  Enter to confirm · Esc to keep browser tools off\r\n")
	opened := time.Now()
	for {
		c, err := r.ReadByte()
		if err != nil {
			os.Exit(0)
		}
		if how == "deaf" || time.Since(opened) < refuse {
			continue
		}
		if c == 0x1b {
			_ = os.MkdirAll(cfg, 0o700)
			_ = os.WriteFile(filepath.Join(cfg, "chrome-declined"), nil, 0o600)
			fmt.Print("\x1b[2J\x1b[H")
			return
		}
	}
}

// fakeResume shows one of Claude Code's resume confirmation dialogs:
// "quota" is the cold-resume warning (tengu_amber_tally: "Resume this
// conversation?"), "older" is the older-session summary offer
// (tengu_gleaming_fair: "We recommend resuming from a summary."), and
// "deaf" draws the cold-resume warning and never accepts a key. Like
// Claude Code 2.1.319's dialogs, it ignores keys arriving within refuse
// of opening without redrawing; Esc dismisses both dialogs while keeping
// the full session as-is, whereas Enter on "older" would compact it.
func fakeResume(r *bufio.Reader, how string) {
	cfg := os.Getenv("CLAUDE_CONFIG_DIR")
	const refuse = 700 * time.Millisecond
	switch how {
	case "older":
		fmt.Print("\x1b[2J\x1b[H\r\n ───── This session is 2h old and 150k tokens.\r\n\r\n Resuming the full session will consume a substantial portion of your usage limits.\r\n We recommend resuming from a summary.\r\n\r\n \x1b[38;2;177;185;249m❯\x1b[39m 1. Resume from summary (recommended)\r\n   2. Resume full session as-is\r\n   3. Don't ask me again\r\n\r\n Enter to confirm · Esc to cancel\r\n")
	default:
		fmt.Print("\x1b[2J\x1b[H\r\n ───── Resume\x1b[1Cthis\x1b[1Cconversation?\r\n\r\n This conversation has been inactive for 12m and is 314.7k tokens long.\r\n Resuming it will use about 6% of your 5-hour usage limit.\r\n\r\n \x1b[38;2;177;185;249m❯\x1b[39m 1. Resume\r\n   2. Start a new conversation\r\n      Claude can look this one up if you refer to it later\r\n\r\n Enter to confirm · Esc to resume\r\n")
	}
	opened := time.Now()
	for {
		c, err := r.ReadByte()
		if err != nil {
			os.Exit(0)
		}
		if how == "deaf" || time.Since(opened) < refuse {
			continue
		}
		if c == '\r' && how == "older" {
			_ = os.MkdirAll(cfg, 0o700)
			_ = os.WriteFile(filepath.Join(cfg, "resume-compacted"), nil, 0o600)
			fmt.Print("\x1b[2J\x1b[H")
			return
		}
		if c == 0x1b {
			_ = os.MkdirAll(cfg, 0o700)
			_ = os.WriteFile(filepath.Join(cfg, "resume-dismissed"), nil, 0o600)
			fmt.Print("\x1b[2J\x1b[H")
			return
		}
	}
}

// filesNamed are the files Claude Code 2.1.356 tries pasted words p as,
// before it takes them in, as its own code finds them: each line, and each
// part of one that begins as a path does, trimmed as JavaScript trims, a
// pair of quotes and its escapes taken off, that ends as an image does.
func filesNamed(p string) (names []string) {
	for _, line := range strings.Split(p, "\n") {
		for {
			next := len(line)
			if at := pathBegins.FindStringIndex(line[min(1, len(line)):]); at != nil {
				next = at[0] + 1
			}
			name := strings.TrimFunc(line[:next], func(r rune) bool {
				return r == 0xfeff || '\t' <= r && r <= '\r' || r == 0x2028 || r == 0x2029 || unicode.Is(unicode.Zs, r)
			})
			if n := len(name); n > 1 && name[0] == name[n-1] && (name[0] == '"' || name[0] == '\'') {
				name = name[1 : n-1]
			}
			if name = escaped.ReplaceAllString(name, "$1"); imageName.MatchString(name) {
				names = append(names, name)
			}
			if next == len(line) {
				break
			}
			line = line[next:]
		}
	}
	return names
}

var (
	pathBegins = regexp.MustCompile(` ["']?(?:/|[A-Za-z]:\\)`)
	escaped    = regexp.MustCompile(`\\(.)`)
	imageName  = regexp.MustCompile(`(?i)\.(png|jpe?g|gif|webp)$`)
)

// asksClipboard is whether Claude Code takes p as a paste with nothing in
// it, a picture on the clipboard, which it looks for on macOS and in WSL.
func asksClipboard(p string) bool { return p == "" || p == "[I" || p == "[O" }

// fakeImage is an image the fake took in, as its prompt holds it.
var fakeImage = regexp.MustCompile(`\[Image #(\d+):([^\]]*)\]`)

// fakeUserRow is a message's content as Claude Code's transcript records
// it: its words, each image's mark "[Image #<n>]" and, with images, the
// images as blocks after them (whole.go reads it so).
func fakeUserRow(typed string) any {
	m := fakeImage.FindAllStringSubmatch(typed, -1)
	if len(m) == 0 {
		return typed
	}
	content := []any{map[string]any{"type": "text", "text": fakeImage.ReplaceAllString(typed, "[Image #$1]")}}
	for _, img := range m {
		content = append(content, map[string]any{"type": "image", "source": map[string]any{"type": "base64", "media_type": "image/png", "data": base64.StdEncoding.EncodeToString([]byte(img[2]))}})
	}
	return content
}

// nameWait is how long the fake takes words that name an image file to
// take in. Claude Code took 0.45s, asking the clipboard for the file; the
// fake's is longer than its image's 200ms and the Enter after it, for an
// Enter that doesn't wait for the words to come before them.
const nameWait = time.Second

func fakeClaude(args []string) {
	if slices.Contains(args, "-p") {
		sc := bufio.NewScanner(os.Stdin)
		for sc.Scan() {
			fmt.Printf(`{"type":"result","subtype":"success","is_error":false,"result":"print mode"}` + "\n")
		}
		return
	}
	// FAKE_SLOW_START: nothing drawn for that long, as a loaded machine
	// brings up the helper and Claude Code (#5079)
	if d, err := time.ParseDuration(os.Getenv("FAKE_SLOW_START")); err == nil {
		time.Sleep(d)
	}
	if os.Getenv("FAKE_FAIL") == "1" {
		fmt.Print("something went wrong\n")
		os.Exit(3)
	}
	if os.Getenv("FAKE_STALL") == "1" {
		// drawn, but no prompt ever comes
		fmt.Print("\r\nStarting up…\r\n")
		time.Sleep(time.Minute)
		os.Exit(0)
	}
	if v := os.Getenv("FAKE_KEYCHAIN"); v != "" {
		// reads its Keychain sign-in before it draws anything, as Claude
		// Code does, and the read never answers (sowhynot)
		c := exec.Command(v, "find-generic-password", "-a", "u", "-w", "-s", "Claude Code-credentials")
		c.Stdin = os.Stdin
		_ = c.Run()
		os.Exit(1)
	}
	if os.Getenv("FAKE_SILENT") == "1" {
		// draws nothing, and runs nothing meanwhile
		time.Sleep(time.Minute)
		os.Exit(1)
	}
	if os.Getenv("FAKE_LOGIN") == "1" {
		// signed in for -p alone: the interactive mode asks how to sign in
		fmt.Print("\r\nSelect login method:\r\n\r\n ❯ 1. Claude account with subscription\r\n   2. Anthropic Console account\r\n")
		time.Sleep(time.Minute)
		os.Exit(0)
	}
	sid := ""
	if i := slices.Index(args, "--session-id"); i >= 0 {
		sid = args[i+1]
	}
	dir := filepath.Join(os.Getenv("CLAUDE_CONFIG_DIR"), "projects", "work")
	_ = os.MkdirAll(dir, 0o700)
	// raw, as Claude Code's terminal is: a paste is taken whole, and Enter
	// outside one sends it
	fakeRaw()
	r := bufio.NewReader(os.Stdin)
	if v := os.Getenv("FAKE_ONBOARD"); v != "" {
		fakeOnboard(r, v)
	}
	if v := os.Getenv("FAKE_TRUST"); v != "" {
		fakeTrust(r, v == "deaf")
	}
	if v := os.Getenv("FAKE_BYPASS"); v != "" {
		fakeBypass(r, v == "deaf")
	}
	if v := os.Getenv("FAKE_CHROME"); v != "" {
		fakeChrome(r, v)
	}
	if v := os.Getenv("FAKE_RESUME"); v != "" {
		fakeResume(r, v)
	}
	// what it was started with, for the test to read
	_ = os.WriteFile(filepath.Join(os.Getenv("CLAUDE_CONFIG_DIR"), "args"), []byte(strings.Join(args, "\n")), 0o600)
	// FAKE_TAP: Bun loads the tap BUN_OPTIONS names, which says so, and
	// each reply is streamed to it before its message is written
	var tapped *os.File
	if os.Getenv("FAKE_TAP") == "1" {
		_, js, _ := strings.Cut(os.Getenv("BUN_OPTIONS"), "--preload ")
		if b, err := os.ReadFile(js); err == nil && string(b) == string(tapJS) {
			tapped, _ = os.OpenFile(os.Getenv(tapEnv), os.O_APPEND|os.O_WRONLY, 0)
		}
		if tapped != nil {
			_, _ = tapped.WriteString(`{"tap":"on"}` + "\n")
		}
	}
	// FAKE_MCP_DELAY: magpie's tool server is listed that long after the
	// prompt shows, as Claude Code connects its MCP servers beside it; a
	// message sent before then is answered without the tools
	listed := mcpListed(args)
	if d, err := time.ParseDuration(os.Getenv("FAKE_MCP_DELAY")); err == nil && listed != "" {
		time.AfterFunc(d, func() { _ = os.WriteFile(listed, nil, 0o600) })
	}
	streams := 0
	// FAKE_HISTORY: a resumed conversation's history is drawn above the
	// prompt, and it talks of the dialogs. Its first part is drawn alone
	// for a moment, as a long history reaches the helper in pieces: the
	// dialogs' words at the foot of what is drawn so far (#7341)
	if os.Getenv("FAKE_HISTORY") != "" {
		fmt.Print("\r\n> Why does it say asked to accept running in Bypass\x1b[1CPermissions\x1b[1Cmode?\r\n" +
			"  ❯ No, exit\r\n  ❯ Yes, I accept\r\n  Do you trust this folder? Yes, I trust this folder\r\n" +
			"  Choose the text style that looks best; Select login method; Press Enter to continue;\r\n" +
			"  Enter to confirm · Esc to skip, keep browser tools off\r\n" +
			"  Resume this conversation? ❯ 1. Resume 2. Start a new conversation\r\n" +
			"  We recommend resuming from a summary. ❯ 1. Resume from summary (recommended) 2. Resume full session as-is\r\n")
		time.Sleep(200 * time.Millisecond)
		fmt.Print(strings.Repeat("  and more history of that conversation, long past the dialogs' words\r\n", 40))
	}
	fmt.Print("\r\n❯ ")
	// the prompt's words, and the prompt as drawn, again as a paste
	// starts and as one is taken in. As Claude Code 2.1.318 does, it draws
	// a paste of over 800 UTF-16 units or 2 line breaks as "[Pasted text #<n>
	// +<breaks> lines]", numbered with the images. An image file's path
	// pasted alone is read a moment later and becomes "[Image #<n>:<its
	// bytes>]" where the prompt's words end then; words with a line that
	// names an image file are tried as one first, and taken in after
	// nameWait. One mark of a paste being taken in stands for all of them,
	// and is cleared as any is taken in: an Enter while it is set is lost,
	// as the one Claude Code holds is when a read ends, and an Enter after
	// sends the prompt as it stands.
	// With paste tagging on, as 2.1.316 has it, such a paste reaches the
	// model and the transcript wrapped in <pasted_content> tags.
	var mu sync.Mutex
	var typed, drawn, paste strings.Builder
	pasting, taking, pasted := false, false, 0
	pastes := 0 // the message's pastes so far
	keep := func(string) {}
	if os.Getenv("FAKE_KEEP") == "1" {
		var ended func()
		keep, ended = fakeKeep(sid)
		defer ended()
	}
	swallowed := 0 // Enters swallowed (FAKE_SWALLOW)
	take := func(text, draw string) {
		// FAKE_COMPOSE: a paste is taken with its letters composed, as
		// 2.1.357 takes one, and drawn without what shows as nothing;
		// "short": the transcript has it without its marks too; "take":
		// what shows as nothing is taken out on Enter (takenOut2_1_358)
		if compose := os.Getenv("FAKE_COMPOSE"); compose != "" {
			text = norm.NFC.String(text)
			draw = strings.Map(noFormat, norm.NFC.String(draw))
			if compose == "short" {
				text = strings.Map(func(r rune) rune {
					if unicode.Is(unicode.M, r) {
						return -1
					}
					return r
				}, text)
			}
		}
		typed.WriteString(text)
		drawn.WriteString(draw)
		taking = false
		fmt.Print("\r❯ " + drawn.String())
	}
	takeText := func(p string) {
		mu.Lock()
		defer mu.Unlock()
		// FAKE_CUT: a paste over 1024 bytes loses its whole blocks, as
		// Windows 10's own ConPTY lost them (#5205): the tail is left
		if os.Getenv("FAKE_CUT") == "1" && len(p) > 1024 {
			p = p[len(p)/1024*1024:]
		}
		// FAKE_LOSE: the message's paste of that number is lost on the
		// way in
		pastes++
		if strconv.Itoa(pastes) == os.Getenv("FAKE_LOSE") {
			p = ""
		}
		draw := p
		// 2.1.316 counts a JS string's length, UTF-16 units, a tab as four
		units := len(utf16.Encode([]rune(strings.ReplaceAll(p, "\t", "    "))))
		if breaks := strings.Count(p, "\n"); units > 800 || breaks > 2 {
			keep(p)
			pasted++
			draw = fmt.Sprintf("[Pasted text #%d +%d lines]", pasted, breaks)
			p = fmt.Sprintf("\n<pasted_content id=\"%04d\">\n%s\n</pasted_content id=\"%04d\">\n", pasted, p, pasted)
		}
		take(p, draw)
	}
	// pasteEnded takes in a paste that has ended
	pasteEnded := func(p string) {
		mu.Lock()
		taking = true
		fmt.Print("\r❯ " + drawn.String())
		mu.Unlock()
		// FAKE_NO_IMAGE: an image's path pasted stays words, as a
		// console whose pastes Claude Code can't tell from typing
		// leaves it (ok123now on X, Windows 10 LTSC 21H2)
		if b, err := os.ReadFile(strings.TrimSpace(p)); err == nil && strings.HasPrefix(filepath.Base(strings.TrimSpace(p)), "image-") && os.Getenv("FAKE_NO_IMAGE") != "1" {
			go func() {
				time.Sleep(200 * time.Millisecond)
				mu.Lock()
				defer mu.Unlock()
				pasted++
				take(fmt.Sprintf("[Image #%d:%s]", pasted, b), fmt.Sprintf("[Image #%d]", pasted))
			}()
			return
		}
		// a picture of this computer: the clipboard's for a paste with
		// nothing in it, and each file named that is there, its line left
		// out of the words. FAKE_ADD_IMAGE: one comes whatever the words
		picture := func(b string) {
			mu.Lock()
			defer mu.Unlock()
			pasted++
			take(fmt.Sprintf("[Image #%d:%s]", pasted, b), fmt.Sprintf("[Image #%d]", pasted))
		}
		if asksClipboard(p) || os.Getenv("FAKE_ADD_IMAGE") == "1" {
			picture("the clipboard's")
		}
		// what a terminal says as its window gains or loses the focus
		p = strings.TrimSuffix(strings.TrimSuffix(p, "[I"), "[O")
		if names := filesNamed(p); names != nil {
			time.AfterFunc(nameWait, func() {
				for _, name := range names {
					if b, err := os.ReadFile(name); err == nil && os.Getenv("FAKE_NO_IMAGE") != "1" {
						picture(string(b))
						p = strings.Replace(p, name, "", 1)
					}
				}
				takeText(p)
			})
			return
		}
		takeText(p)
	}
	// retry is what an "r" draws while /usage's panel says it couldn't
	// load the figures, nil when it says nothing of the kind
	var retry []byte
	for {
		c, err := r.ReadByte()
		if err != nil {
			return
		}
		switch {
		case c == 0x1b:
			seq := make([]byte, 5)
			if _, err := io.ReadFull(r, seq); err != nil {
				return
			}
			// FAKE_DROP_MARKS: the console drops the bracketed-paste
			// marks, as ok123now's Windows 10 LTSC 21H2 is thought to
			if os.Getenv("FAKE_DROP_MARKS") == "1" {
				continue
			}
			pasting = string(seq) == "[200~"
			if pasting {
				paste.Reset()
				continue
			}
			pasteEnded(paste.String())
			continue
		case pasting:
			paste.WriteByte(c)
			continue
		case c != '\r' && c != 0x1b && r.Buffered() >= 800:
			// a read of over 800 characters is a paste, marked or not, as
			// Claude Code takes one
			b := make([]byte, r.Buffered())
			_, _ = io.ReadFull(r, b)
			pasteEnded(string(c) + string(b))
			continue
		case c == 'r' && retry != nil:
			fakeFrames(retry)
			retry = nil
			continue
		case c != '\r':
			mu.Lock()
			typed.WriteByte(c)
			drawn.WriteByte(c)
			mu.Unlock()
			fmt.Printf("%c", c)
			continue
		}
		mu.Lock()
		if taking {
			mu.Unlock()
			continue
		}
		// FAKE_SWALLOW: that many Enters ("all": every one) are taken
		// as part of a paste still being taken in, as a slow machine's
		// Claude Code takes them (#6126); "exit": it ends on the first
		if sw := os.Getenv("FAKE_SWALLOW"); sw != "" {
			if sw == "exit" {
				os.Exit(3)
			}
			if n, err := strconv.Atoi(sw); sw == "all" || err == nil && swallowed < n {
				swallowed++
				mu.Unlock()
				continue
			}
		}
		line := typed.String()
		if os.Getenv("FAKE_COMPOSE") == "take" {
			line = strings.Map(func(r rune) rune {
				if takenOut2_1_358(r) {
					return -1
				}
				return r
			}, line)
			if strings.TrimSpace(line) == "" { // "nothing left to send"
				typed.Reset()
				drawn.Reset()
				mu.Unlock()
				continue
			}
		}
		asTyped := line // what the transcript records, as Claude Code does (fakeUserRow)
		typed.Reset()
		drawn.Reset()
		pastes = 0
		mu.Unlock()
		if listed != "" {
			if _, err := os.Stat(listed); err != nil {
				line += " (without magpie's tools)"
			}
		}
		if tapped != nil {
			streams++
			n := streams
			// FAKE_TAP_LIMITS: the reply's allowance headers, as tap.js
			// writes them when its stream opens
			if h := os.Getenv("FAKE_TAP_LIMITS"); h != "" {
				_, _ = fmt.Fprintf(tapped, `{"s":%d,"open":true,"h":%s}`+"\n", n, h)
			}
			for _, e := range []string{`{"type":"message_start","message":{"id":"msg_1","model":"claude-haiku","usage":{"input_tokens":3}}}`,
				`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
				`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"echo: "}}`,
				`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":` + strconvQuote(line) + `}}`,
				`{"type":"content_block_stop","index":0}`,
				`{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":2}}`,
				`{"type":"message_stop"}`} {
				_, _ = fmt.Fprintf(tapped, `{"s":%d,"e":%s}`+"\n", n, e)
			}
			_, _ = fmt.Fprintf(tapped, `{"s":%d,"end":"done"}`+"\n", n)
		}
		if line == "/usage" {
			// Claude Code drawn again before a slow /usage's panel: its
			// banner and folder, as ikunbots' read told them (v0.1.2738)
			if after := os.Getenv("FAKE_USAGE_BANNER"); after != "" {
				fmt.Print("\x1b[2J\x1b[H ▐▛███▜▌   Claude Code v2.1.316\r\n▝▜█████▛▘  Opus 4.8 · Claude Pro\r\n  ▘▘ ▝▝    /private/var/folders/3d/qhyx6qps/T/magpie-claude-work-501\r\n\r\n" +
					strings.Repeat("─", 80) + "\r\n❯ \r\n" + strings.Repeat("─", 80) + "\r\n")
				ms, err := strconv.Atoi(after)
				if err != nil {
					continue
				}
				time.Sleep(time.Duration(ms) * time.Millisecond)
			}
			// its panel, as Claude Code 2.1.316 drew it
			b, _ := os.ReadFile(os.Getenv("FAKE_USAGE"))
			// FAKE_USAGE_FIRST: drawn before it, as Windows' pseudo
			// console passed on 2.1.316's panel loading its figures, or
			// failing to; FAKE_USAGE_THEN says what comes after: the
			// figures 4s later ("slow"), or on an "r" ("retry"), or the
			// failure again on an "r" ("retry-fails")
			if first := os.Getenv("FAKE_USAGE_FIRST"); first != "" {
				f, _ := os.ReadFile(first)
				_, _ = os.Stdout.Write(f)
				switch os.Getenv("FAKE_USAGE_THEN") {
				case "slow":
					time.Sleep(4 * time.Second)
				case "stalled":
					// the figures 4s later, their redraw stalled a
					// moment after the screen is cleared, as a busy
					// machine can (#6376)
					time.Sleep(4 * time.Second)
					if clear := []byte("\x1b[2J\x1b[H"); bytes.HasPrefix(b, clear) {
						_, _ = os.Stdout.Write(clear)
						b = b[len(clear):]
					}
					time.Sleep(2 * time.Second)
				case "retry":
					retry = b
					continue
				case "retry-fails":
					retry = f
					continue
				}
			}
			fakeFrames(b)
			continue
		}
		f, _ := os.OpenFile(filepath.Join(dir, sid+".jsonl"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		rows := []any{
			map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": fakeUserRow(asTyped)}},
			map[string]any{"type": "assistant", "requestId": "req_1", "message": map[string]any{"id": "msg_1", "model": "claude-haiku", "role": "assistant",
				"content": []any{map[string]any{"type": "text", "text": "echo: " + line}}}},
			map[string]any{"type": "system", "subtype": "turn_duration"},
		}
		for _, row := range rows {
			b, _ := json.Marshal(row)
			_, _ = f.Write(append(b, '\n'))
		}
		f.Close()
		fmt.Print("\r\n❯ ")
	}
}

// fakeFrames draws b a frame at a time, as Claude Code does: each frame
// ends parking the cursor at the screen's foot (ESC[24;1H in the 80 by 24
// the captures were made in, ESC[50;1H in the helper's 200 by 50), and the
// next comes a moment later. A terminal that renders what it is given
// (Windows' pseudo console) passes on each frame, not only how the last
// one left the screen.
func fakeFrames(b []byte) {
	parks := [][]byte{[]byte("\x1b[24;1H"), []byte("\x1b[50;1H")}
	for len(b) > 0 {
		i, n := -1, 0
		for _, park := range parks {
			if j := bytes.Index(b, park); j >= 0 && (i < 0 || j < i) {
				i, n = j, len(park)
			}
		}
		if i < 0 {
			_, _ = os.Stdout.Write(b)
			return
		}
		_, _ = os.Stdout.Write(b[:i+n])
		b = b[i+n:]
		time.Sleep(50 * time.Millisecond)
	}
}

// shim runs the shim on the fake Claude Code with pargs, says lines on its
// input and returns what it wrote, once it wrote want lines.
func runShim(t *testing.T, env []string, pargs []string, lines []string, want int) []map[string]any {
	t.Helper()
	out, _, _ := startShim(t, env, pargs, lines, want)
	return out
}

// startShim is runShim, the shim still running, and its input.
func startShim(t *testing.T, env []string, pargs []string, lines []string, want int) (out []map[string]any, cmd *exec.Cmd, stdin io.Closer) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	cfg := filepath.Join(home, "claude")
	cmd = exec.Command(exe, pargs...)
	tmp := filepath.Join(home, "tmp")
	_ = os.Mkdir(tmp, 0o700)
	cmd.Env = append(os.Environ(), "MAGPIE_TUI_TEST=shim", "HOME="+home, "XDG_CACHE_HOME="+filepath.Join(home, "cache"), "LOCALAPPDATA="+filepath.Join(home, "cache"),
		"TMPDIR="+tmp, "TMP="+tmp, "TEMP="+tmp, "CLAUDE_CONFIG_DIR="+cfg)
	cmd.Env = append(cmd.Env, env...)
	in, _ := cmd.StdinPipe()
	stdout, _ := cmd.StdoutPipe()
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
	t.Setenv("MAGPIE_TUI_TEST_CFG", cfg)
	for _, l := range lines {
		// a line after "raw:" is said as it is
		if raw, ok := strings.CutPrefix(l, "raw:"); ok {
			_, _ = io.WriteString(in, raw+"\n")
			continue
		}
		// a line that is JSON is the message's content blocks
		var content any = l
		if json.Valid([]byte(l)) {
			content = json.RawMessage(l)
		}
		b, _ := json.Marshal(map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": content}})
		_, _ = in.Write(append(b, '\n'))
	}
	got := make(chan map[string]any)
	go func() {
		sc := bufio.NewScanner(stdout)
		for sc.Scan() {
			var m map[string]any
			_ = json.Unmarshal(sc.Bytes(), &m)
			got <- m
		}
	}()
	by := time.After(30 * time.Second)
	for len(out) < want {
		select {
		case m := <-got:
			out = append(out, m)
		case <-by:
			t.Fatalf("the shim wrote %d lines of %d in 30s: %v", len(out), want, out)
		}
	}
	return out, cmd, in
}

func strconvQuote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func fakePath(t *testing.T) string {
	t.Helper()
	exe, _ := os.Executable()
	// the fake is the test binary, told so by its environment: a script
	// beside it starts it so
	p, script := fakeScript(t.TempDir(), exe)
	if err := os.WriteFile(p, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return p
}

var pArgs = []string{"-p", "--output-format", "stream-json", "--input-format", "stream-json", "--include-partial-messages", "--verbose",
	"--model", "haiku", "--tools", "WebSearch", "--strict-mcp-config", "--mcp-config", "{}", "--setting-sources", "",
	"--dangerously-skip-permissions", "--effort", "high", "--thinking-display", "summarized"}

func TestShimTurnsInteractive(t *testing.T) {
	out := runShim(t, nil, append([]string{fakePath(t)}, pArgs...), []string{"hello", "/help"}, 5)
	if out[0]["type"] != "system" || out[0]["subtype"] != "init" || out[0]["session_id"] == "" {
		t.Fatalf("first line %v, want the init", out[0])
	}
	var texts []string
	results := 0
	for _, m := range out[1:] {
		switch m["type"] {
		case "assistant":
			b, _ := json.Marshal(m["message"])
			texts = append(texts, string(b))
		case "result":
			results++
		}
	}
	if len(texts) != 2 || !strings.Contains(texts[0], "echo: hello") || results != 2 {
		t.Fatalf("got %v", out)
	}
	// a slash opening the message is pasted after a line break: words,
	// not a command
	if !strings.Contains(texts[1], `\n/help"`) {
		t.Fatalf("the second turn said %s", texts[1])
	}
	args, _ := os.ReadFile(filepath.Join(os.Getenv("MAGPIE_TUI_TEST_CFG"), "args"))
	got := strings.Split(string(args), "\n")
	for _, no := range []string{"-p", "--dangerously-skip-permissions", "--output-format", "--verbose", "--thinking-display"} {
		if slices.Contains(got, no) {
			t.Errorf("the interactive Claude Code was given %s: %q", no, got)
		}
	}
	for _, yes := range []string{"--no-chrome", "mcp__" + MCPServer + ",WebSearch", "--session-id", "high"} {
		if !slices.Contains(got, yes) {
			t.Errorf("the interactive Claude Code wasn't given %s: %q", yes, got)
		}
	}
}

// Bidi marks in the reported Hebrew and Arabic message are removed before
// the interactive paste reaches Claude Code. ZWJ emoji and zero-width
// spaces remain part of the user's text.
func TestShimPastesBidiMarks(t *testing.T) {
	marks := "\u061c\u200e\u200f\u202a\u202b\u202c\u202d\u202e\u2066\u2067\u2068\u2069"
	fixture := "\u05e9\u05dc\u05d5\u05dd" + marks + " \u0645\u0631\u062d\u0628\u0627 👩\u200d💻 a\u200bb"
	want := "echo: \u05e9\u05dc\u05d5\u05dd \u0645\u0631\u062d\u0628\u0627 👩\u200d💻 a\u200bb"
	out := runShim(t, nil, append([]string{fakePath(t)}, pArgs...), []string{fixture}, 3)
	if out[1]["type"] != "assistant" {
		t.Fatalf("the turn ended %v, want an assistant reply", out)
	}
	message, ok := out[1]["message"].(map[string]any)
	if !ok {
		t.Fatalf("assistant message has type %T, want an object", out[1]["message"])
	}
	content, ok := message["content"].([]any)
	if !ok || len(content) != 1 {
		t.Fatalf("assistant content is %v, want one text block", message["content"])
	}
	block, ok := content[0].(map[string]any)
	if !ok || block["text"] != want {
		t.Fatalf("Claude Code received %v, want %q", content[0], want)
	}
}

// Claude Code 2.1.332 holds a message that opens with / or !, or is a
// word that leaves, once it took any invisible character out of it on
// Enter: such a message is pasted without format characters, every
// piece of it. Other messages keep them (Claude Code sends those).
func TestHeldBareMessages(t *testing.T) {
	for _, c := range []struct {
		in   string
		held bool
	}{
		{"/help", true},
		{"\u200b/help", true},
		{"  !ls", true},
		{"\ufeffexit", true},
		{":wq!\u2060", true},
		{"\u200f\u2066/compact\u2069", true},
		{"\u3000\ufe0f/x", true},
		{"\u2800!x", true},
		{"\u3164quit\u00a0", true},
		{"\u3164한글 /x", false},
		{"a /help", false},
		{"# note", false},
		{"exit now", false},
		{"a\u200bb", false},
		{"", false},
	} {
		if got := heldBare(c.in); got != c.held {
			t.Errorf("heldBare(%q) = %v, want %v", c.in, got, c.held)
		}
	}
	if got := strings.Map(noFormat, "\u200b/he\u2060lp \U000E0041x\ufeff 👩\u200d💻"); got != "/help x 👩💻" {
		t.Errorf("noFormat left %q", got)
	}
}

// A command-like message's zero-width and joiner characters are taken out
// before the paste, so Claude Code removes nothing and sends it.
func TestShimPastesHeldMessageBare(t *testing.T) {
	out := runShim(t, nil, append([]string{fakePath(t)}, pArgs...), []string{"\u200b/he\u2060lp\ufeff me"}, 3)
	if out[1]["type"] != "assistant" {
		t.Fatalf("the turn ended %v, want an assistant reply", out)
	}
	message, _ := out[1]["message"].(map[string]any)
	content, _ := message["content"].([]any)
	if len(content) != 1 {
		t.Fatalf("assistant content is %v, want one text block", message["content"])
	}
	block, _ := content[0].(map[string]any)
	if text, _ := block["text"].(string); strings.ContainsAny(text, "\u200b\u2060\ufeff") || !strings.Contains(text, "/help me") {
		t.Fatalf("Claude Code received %q, want /help me without format characters", text)
	}
}

// A message's images are pasted as their files' paths, each alone and
// after the prompt shows the one before: the words and images reach
// Claude Code in their order. One it can't take as a file is an error.
func TestShimPastesImages(t *testing.T) {
	b64 := func(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }
	msg := `[{"type":"text","text":"look:"},{"type":"image","source":{"type":"base64","media_type":"image/png","data":"` + b64("red") + `"}},` +
		`{"type":"text","text":"and"},{"type":"image","source":{"type":"base64","media_type":"image/gif","data":"` + b64("blue") + `"}},{"type":"text","text":"now"}]`
	byURL := `[{"type":"text","text":"see"},{"type":"image","source":{"type":"url","url":"https://example.com/a.png"}}]`
	out := runShim(t, nil, append([]string{fakePath(t)}, pArgs...), []string{msg, byURL}, 4)
	var said string
	var failed bool
	for _, m := range out[1:] {
		switch m["type"] {
		case "assistant":
			b, _ := json.Marshal(m["message"])
			said = string(b)
		case "result":
			failed = failed || m["is_error"] == true && strings.Contains(fmt.Sprint(m["result"]), "an image by url")
		}
	}
	// "and" between its breaks is typed in parts (parts), so it takes no
	// number of the images'
	if want := `echo: look:\n\n[Image #1:red]\n\nand\n\n[Image #2:blue]\n\nnow"`; !strings.Contains(said, want) {
		t.Fatalf("Claude Code was sent %s, want %s", said, want)
	}
	if !failed {
		t.Fatalf("an image by its URL wasn't an error: %v", out)
	}
	// Claude Code has them once their message is in the transcript: the
	// files are gone while the helper goes on
	left, _ := filepath.Glob(filepath.Join(filepath.Dir(os.Getenv("MAGPIE_TUI_TEST_CFG")), "tmp", imagesPrefix+"*"))
	if len(left) > 0 {
		t.Fatalf("the images are left after their message: %v", left)
	}
}

// An image whose path Claude Code leaves as words ends the turn in an
// error that begins Unpastable, which the bridge asks again as claude -p
// (ok123now on X): it was an exit with no result, a 502 the client asked
// again and again. The helper ends with it, the prompt holding the path.
func TestShimImageNotTakenIsUnpastable(t *testing.T) {
	img := `[{"type":"text","text":"what colour?"},{"type":"image","source":{"type":"base64","media_type":"image/png","data":"` +
		base64.StdEncoding.EncodeToString([]byte("red")) + `"}}]`
	out := runShim(t, []string{"FAKE_NO_IMAGE=1"}, append([]string{fakePath(t)}, pArgs...), []string{img}, 2)
	if out[1]["type"] != "result" || out[1]["is_error"] != true || !strings.HasPrefix(fmt.Sprint(out[1]["result"]), Unpastable+ImageNotTaken) {
		t.Fatalf("the turn ended %v, want an error beginning %q", out[1], Unpastable+ImageNotTaken)
	}
}

// A message that reaches Claude Code cut, as Windows 10's own ConPTY cut
// one over 1KB (#5205), ends the turn in an error that begins Unpastable
// before any of its reply, which the bridge asks again as claude -p: it
// was answered as sent, the model given the cut's tail. A short one on the
// same console is answered as before. A long one is pasted in parts under
// 1KB each (parts), which such a console keeps whole.
func TestShimCutMessageIsUnpastable(t *testing.T) {
	long := "K-HEAD " + strings.Repeat("filler words ", 400) + " K-TAIL"
	// told by its row, with no wait for another Enter
	out := runShim(t, []string{"FAKE_LOSE=2", "FAKE_SENT_WAIT=1h"}, append([]string{fakePath(t)}, pArgs...), []string{long}, 2)
	if r := out[1]; r["type"] != "result" || r["is_error"] != true || !strings.HasPrefix(fmt.Sprint(r["result"]), Unpastable) ||
		!strings.Contains(fmt.Sprint(r["result"]), "characters; missing: ") {
		t.Fatalf("a cut message ended %v, want an error beginning %q", out, Unpastable)
	}
	for _, m := range out {
		if m["type"] == "assistant" || m["type"] == "stream_event" {
			t.Fatalf("a cut message's reply got out: %v", out)
		}
	}
	for _, msg := range []string{"hello", long} {
		short := runShim(t, []string{"FAKE_CUT=1"}, append([]string{fakePath(t)}, pArgs...), []string{msg}, 3)
		if r := short[2]; r["type"] != "result" || r["is_error"] != false {
			t.Fatalf("%.20q ended %v, want answered", msg, short)
		}
	}
}

// A message whose Enters Claude Code takes as part of a paste it still
// takes in is sent all the same: send presses Enter for longer than four
// tries (sentTries). The window was 4 x 3s whatever the paste weighed, and
// a 256KB whole-conversation paste, or a 7-line one on a slow ARM64 box,
// ended in a 502 (#6126).
func TestShimSendsWhileAPasteIsTakenIn(t *testing.T) {
	msg := "S-HEAD " + strings.Repeat("filler words ", 400) + " S-TAIL"
	out := runShim(t, []string{"FAKE_SWALLOW=6", "FAKE_SENT_WAIT=100ms"}, append([]string{fakePath(t)}, pArgs...), []string{msg}, 3)
	if r := out[2]; r["type"] != "result" || r["is_error"] != false || !strings.Contains(fmt.Sprint(out[1]["message"]), "S-TAIL") {
		t.Fatalf("a message sent on its seventh Enter ended %v, want answered", out)
	}
}

// A message Claude Code never sends, or ends on, ends the turn in an
// error that begins Unpastable, which the bridge asks again as claude -p:
// it was an exit with no result, a 502 whose error ended in the prompt's
// own words, a diff the user had pasted (alien_jambob on X). The error
// says what happened and none of the message.
func TestShimUntakenMessageIsUnpastable(t *testing.T) {
	msg := "diff --git a/internal/maintenance/backup/section_test.go\n" + strings.Repeat("+	t.Run(PRIVATE-WORDS)\n", 60)
	for _, c := range []struct{ name, swallow, why string }{
		{"never sent", "all", "Claude Code did not take the message: 2 KB pasted, Enter pressed 15 times"},
		{"ended on Enter", "exit", "Claude Code ended (exit status 3) while a 2 KB message was pasted into its prompt"},
	} {
		t.Run(c.name, func(t *testing.T) {
			out := runShim(t, []string{"FAKE_SWALLOW=" + c.swallow, "FAKE_SENT_WAIT=100ms"}, append([]string{fakePath(t)}, pArgs...), []string{msg}, 2)
			r := out[1]
			said := fmt.Sprint(r["result"])
			if r["type"] != "result" || r["is_error"] != true || !strings.HasPrefix(said, Unpastable+c.why) {
				t.Fatalf("the turn ended %v, want an error beginning %q", out, Unpastable+c.why)
			}
			for _, w := range []string{"PRIVATE", "section_test", "diff --git", "Pasted text"} {
				if strings.Contains(said, w) {
					t.Errorf("the error tells the message's words (%q): %s", w, said)
				}
			}
		})
	}
}

// A message is sent, and is whole, once the prompt shows it, however its
// letters were typed: Claude Code composes them, and such a message waited
// ten seconds to be seen as it was written, then two for a row that had it
// so, and was asked again as claude -p. Neither wait is over in this test.
func TestShimSendsWordsHoweverTheyAreTyped(t *testing.T) {
	for name, msg := range map[string]string{
		"plain":            "hello there",
		"accents":          "le café est très bon",
		"accents, in two":  norm.NFD.String("le café est très bon"),
		"Korean, in parts": norm.NFD.String("한국어 파일을 봐 주세요"),
		"a long line":      norm.NFD.String(strings.Repeat("déjà vu ", 60) + "là"),
		"a soft hyphen":    "auto­matic",
	} {
		t.Run(name, func(t *testing.T) {
			out := runShim(t, []string{"FAKE_COMPOSE=1", "FAKE_PASTE_WAIT=1h", "FAKE_WHOLE_WAIT=1h"}, append([]string{fakePath(t)}, pArgs...), []string{msg}, 3)
			if r := out[2]; r["type"] != "result" || r["is_error"] != false || !strings.Contains(fmt.Sprint(out[1]["message"]), "echo: "+norm.NFC.String(msg)) {
				t.Fatalf("the turn ended %v, want answered", out)
			}
		})
	}
	// one whose marks were lost on the way is the message's own row, and
	// no other is waited for
	out := runShim(t, []string{"FAKE_COMPOSE=short", "FAKE_PASTE_WAIT=1h", "FAKE_WHOLE_WAIT=1h"}, append([]string{fakePath(t)}, pArgs...), []string{"नमस्ते क्षत्रिय"}, 2)
	if r := out[1]; r["type"] != "result" || r["is_error"] != true || !strings.HasPrefix(fmt.Sprint(r["result"]), Unpastable) {
		t.Fatalf("the turn ended %v, want an error beginning %q", out, Unpastable)
	}
}

// takenOut2_1_358 is whether Claude Code 2.1.358 takes r out of a message
// on Enter, by the rule in its own program:
// [^\P{Default_Ignorable_Code_Point}\uFE0E\uFE0F]|[\u{1107F}\u{16FE4}], and
// the two variation selectors where they follow no picture. The property is
// written out as Unicode lists it, not asked of the code under test.
func takenOut2_1_358(r rune) bool {
	for _, in := range [][2]rune{{0xad, 0xad}, {0x34f, 0x34f}, {0x61c, 0x61c}, {0x115f, 0x1160}, {0x17b4, 0x17b5},
		{0x180b, 0x180f}, {0x200b, 0x200f}, {0x202a, 0x202e}, {0x2060, 0x206f}, {0x3164, 0x3164}, {0xfe00, 0xfe0f},
		{0xfeff, 0xfeff}, {0xffa0, 0xffa0}, {0xfff0, 0xfff8}, {0x1bca0, 0x1bca3}, {0x1d173, 0x1d17a}, {0xe0000, 0xe0fff},
		{0x1107f, 0x1107f}, {0x16fe4, 0x16fe4}} {
		if in[0] <= r && r <= in[1] {
			return true
		}
	}
	return false
}

// A message Claude Code takes characters that show as nothing out of is
// answered as it is, its words whole (linxule, #9629): with one of two
// signs among them it was asked again as claude -p. One of nothing else is
// sent as a blank one is: Claude Code had nothing left to send, and every
// Enter was used up before claude -p was asked.
func TestShimSendsWordsWithWhatClaudeCodeTakesOut(t *testing.T) {
	all := func(sep string) string {
		var b strings.Builder
		for r := rune(0x80); r < 0x20000; r++ {
			if takenOut2_1_358(r) {
				b.WriteString(string(r) + sep)
			}
		}
		return b.String()
	}
	for name, c := range map[string][2]string{
		"in its words":       {"see " + all("x") + " here", "see "},
		"a long one":         {strings.Repeat("a line of words\n", 400) + all("x"), "a line of words"},
		"two signs":          {"a\U0001107fb \U00016fe4c", "echo: ab c"},
		"nothing else":       {"\u3164", "echo: ."},
		"two of nothing":     {"\u00ad\u200b", "echo: ."},
		"nothing but blanks": {" \u3164\n\ufe0f\u200b\U0001107f ", "echo: ."},
	} {
		t.Run(name, func(t *testing.T) {
			out := runShim(t, []string{"FAKE_COMPOSE=take", "FAKE_SENT_WAIT=100ms", "FAKE_PASTE_WAIT=1h", "FAKE_WHOLE_WAIT=1h"},
				append([]string{fakePath(t)}, pArgs...), []string{c[0]}, 3)
			r := out[2]
			if r["type"] != "result" || r["is_error"] != false || !strings.Contains(fmt.Sprint(out[1]["message"]), c[1]) {
				t.Fatalf("the turn ended %.300v, want answered with %q", out, c[1])
			}
		})
	}
}

// An image's path sent padded, with no bracketed-paste marks, is taken as
// the image on a console that drops the marks, as Claude Code takes a read
// of over 800 characters as a paste; bracketed, it stays words there
// (ok123now on X, Windows 10 LTSC 21H2). Windows sends it padded.
func TestShimPaddedImageTakenWithoutMarks(t *testing.T) {
	img := `[{"type":"text","text":"what colour?"},{"type":"image","source":{"type":"base64","media_type":"image/png","data":"` +
		base64.StdEncoding.EncodeToString([]byte("red")) + `"}}]`
	out := runShim(t, []string{"FAKE_DROP_MARKS=1", "FAKE_IMAGE_PAD=900"}, append([]string{fakePath(t)}, pArgs...), []string{img}, 3)
	var said string
	for _, m := range out[1:] {
		if m["type"] == "assistant" {
			b, _ := json.Marshal(m["message"])
			said = string(b)
		}
	}
	if !strings.Contains(said, `[Image #1:red]`) || strings.Contains(said, imagesPrefix) {
		t.Fatalf("Claude Code was sent %s, want the image taken: %v", said, out)
	}
	bracketed := runShim(t, []string{"FAKE_DROP_MARKS=1", "FAKE_IMAGE_PAD=0"}, append([]string{fakePath(t)}, pArgs...), []string{img}, 2)
	if r := bracketed[1]; r["type"] != "result" || r["is_error"] != true || !strings.HasPrefix(fmt.Sprint(r["result"]), Unpastable+ImageNotTaken) {
		t.Fatalf("a bracketed path on a console that drops the marks ended %v, want %q", r, Unpastable+ImageNotTaken)
	}
}

// Windows' padded path is one read of over 800 characters, which Claude
// Code takes as a paste, and under the 1024-byte blocks Windows 10's
// conhost loses of a longer write (#5205), for a short path, a long one and
// one with a user name in Chinese.
func TestImagePasteWindowsLength(t *testing.T) {
	for _, path := range []string{
		`C:\x\image-1.png`,
		`C:\Users\administrator\AppData\Local\Temp\magpie-claude-images-123456-987654321\image-12.png`,
		`C:\Users\张三丰\AppData\Local\Temp\magpie-claude-images-123456-987654321\image-1.png`,
	} {
		w := imagePaste(path, 900)
		if n := utf8.RuneCountInString(w); n <= 800 || len(w) >= 1024 || strings.TrimRight(w, " ") != path || strings.Contains(w, "\x1b") {
			t.Errorf("%s padded to %d characters, %d bytes: %q", path, n, len(w), w)
		}
	}
	if w := imagePaste(`C:\x\image-1.png`, 0); w != "\x1b[200~C:\\x\\image-1.png\x1b[201~" {
		t.Errorf("unpadded = %q, want the path bracketed", w)
	}
}

// Words with a line that names an image file ("foo.png" in an ls) are
// taken in a moment after they are pasted, and an image pasted meanwhile
// that is taken in first lets Enter send the message without them. Typed
// in parts (parts), no part has such a line. Pasted whole, as the middle
// of a long message is (typedSplit; FAKE_TYPED=0,0 pastes every piece
// so), each piece waits for the prompt to show the one before, words as
// a "[Pasted text" numbered past the paste before them, not one drawn
// again. Either way the message reaches Claude Code whole and in order,
// as one whose lines name no image does (#5548).
func TestShimWaitsForWordsNamingImages(t *testing.T) {
	image := func(s string) map[string]any {
		return map[string]any{"type": "image", "source": map[string]any{"type": "base64", "media_type": "image/png", "data": base64.StdEncoding.EncodeToString([]byte(s))}}
	}
	text := func(s string) map[string]any { return map[string]any{"type": "text", "text": s} }
	tagged := func(n int, s string) string {
		return fmt.Sprintf("\n<pasted_content id=\"%04d\">\n%s\n</pasted_content id=\"%04d\">\n", n, s, n)
	}
	for _, typed := range []bool{true, false} {
		for _, ext := range []string{".png", ".txt"} {
			t.Run(fmt.Sprint(ext, " typed ", typed), func(t *testing.T) {
				first := "The codeword is MANGO.\nSome notes.\nfoo" + ext + "\nmore notes."
				second := "$ ls\nbar" + ext + "\nbaz" + ext + "\nthat is all."
				last := "(The images above are the tool's results.)\nReply with the codeword."
				msg, _ := json.Marshal([]any{text(first), image("red"), text(second), image("blue"), text(last)})
				env, want := []string(nil), "echo: "+first+"\n\n[Image #1:red]\n\n"+second+"\n\n[Image #2:blue]\n\n"+last
				if !typed {
					env = []string{"FAKE_TYPED=0,0"}
					want = "echo: " + tagged(1, unnamed(first)+"\n\n") + "[Image #2:red]" + tagged(3, "\n\n"+unnamed(second)+"\n\n") + "[Image #4:blue]" + tagged(5, "\n\n"+last)
				}
				out := runShim(t, env, append([]string{fakePath(t)}, pArgs...), []string{string(msg)}, 3)
				var said string
				for _, m := range out[1:] {
					if m["type"] == "assistant" {
						c, _ := m["message"].(map[string]any)["content"].([]any)
						said, _ = c[0].(map[string]any)["text"].(string)
					}
				}
				if said != want {
					t.Fatalf("Claude Code was sent %q, want %q", said, want)
				}
			})
		}
	}
}

// Claude Code 2.1.319 draws a prompt grown past a row again only where
// it changed, moving the cursor past the cells already right, so what is
// drawn after a paste can hold a digit of the mark it took: after the
// 33rd piece of the reporter's message, nineteen images between words,
// the stream held "3" of "[Image #33]", and the helper waited out
// pasteWait and ended (#5654, Chapin2018: "ended after 13s (exit status
// 1)"). Each piece is seen taken on the screen, as Claude Code drew it.
// The bytes are a real run's, its folder's name changed.
func TestShimSeesPastesOnAPromptDrawnInPart(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("testdata", "paste-images-2.1.319.bin"))
	if err != nil {
		t.Fatal(err)
	}
	// where the helper cleared the screen, before each paste, and where
	// the run ended
	clears := []int{1994, 2794, 3007, 3163, 3281, 3434, 3505, 3605, 3679, 3783, 3857, 3962, 4037, 5372, 5504, 5661, 5733, 5832, 5906, 6011, 6086, 6191, 6266, 7774, 7905, 8062, 8181, 8335, 8407, 8511, 8586, 8691, 8766, 8871, len(b)}
	// the pieces from the first image on: an image, then words long
	// enough to be a "[Pasted text", 33 marks in all
	var images, texts, inPart int
	for i := 1; i < len(clears); i++ {
		s := drawn(b[:clears[i]], clears[i-1])
		on := s.prompt()
		img, txt := lastMark(imageShown, on), lastMark(textLast, on)
		switch {
		case img > 0:
			images++
			if n := s.imageTaken(img - 1); n != img {
				t.Errorf("the paste before %d: image %d not seen taken (%d) on %q", clears[i], img, n, on)
			}
			if !strings.Contains(s.Plain(), fmt.Sprintf("[Image #%d]", img)) {
				inPart++
			}
		case txt > 0:
			texts++
			if n, ok := s.textTaken("", txt-1); !ok || n != txt {
				t.Errorf("the paste before %d: text %d not seen taken (%d, %v) on %q", clears[i], txt, n, ok, on)
			}
			if !textShown.MatchString(s.Plain()) {
				inPart++
			}
		}
	}
	if images != 17 || texts != 16 {
		t.Fatalf("read %d images and %d texts (%d in part), want 17 and 16", images, texts, inPart)
	}
	// the case this guards: the stream alone misses a mark
	if inPart == 0 {
		t.Fatal("every mark was drawn whole: the fixture no longer shows #5654")
	}
	s := drawn(b, 8871)
	if n := s.imageTaken(32); n != 33 {
		t.Fatalf("the last image was seen as %d, want 33, on %q", n, s.prompt())
	}
}

// A folder of images or a tap's a killed helper left is removed by a
// later one after imagesLeft, and one in use isn't.
func TestDropLeft(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	t.Setenv("TMP", tmp)
	t.Setenv("TEMP", tmp)
	for _, prefix := range []string{imagesPrefix, tapPrefix} {
		old, now := filepath.Join(tmp, prefix+"1-a"), filepath.Join(tmp, prefix+"2-b")
		for _, d := range []string{old, now} {
			if err := os.MkdirAll(d, 0o700); err != nil {
				t.Fatal(err)
			}
			_ = os.WriteFile(filepath.Join(d, "image-1.png"), []byte("x"), 0o600)
		}
		then := time.Now().Add(-imagesLeft - time.Minute)
		if err := os.Chtimes(old, then, then); err != nil {
			t.Fatal(err)
		}
		dropLeft()
		if _, err := os.Stat(old); !os.IsNotExist(err) {
			t.Errorf("the %s folder left %s ago is still there (%v)", prefix, imagesLeft, err)
		}
		if _, err := os.Stat(now); err != nil {
			t.Errorf("the %s folder in use was removed: %v", prefix, err)
		}
	}
}

// runEnds runs the shim in home, told "hello", until it
// exits or answers: what it wrote, its stderr, and how it ended.
func runEnds(t *testing.T, home string, env []string) (out, stderr string, err error) {
	t.Helper()
	b, _ := json.Marshal(map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": "hello"}})
	return runEndsTold(t, home, env, string(b))
}

// runEndsTold is runEnds told line, a stream-json line, for "hello".
func runEndsTold(t *testing.T, home string, env []string, line string) (out, stderr string, err error) {
	t.Helper()
	exe, _ := os.Executable()
	cfg := filepath.Join(home, "claude")
	tmp := filepath.Join(home, "tmp")
	_ = os.Mkdir(tmp, 0o700)
	cmd := exec.Command(exe, append([]string{fakePath(t)}, pArgs...)...)
	cmd.Env = append(os.Environ(), "MAGPIE_TUI_TEST=shim", "HOME="+home, "XDG_CACHE_HOME="+filepath.Join(home, "cache"), "LOCALAPPDATA="+filepath.Join(home, "cache"),
		"TMPDIR="+tmp, "TMP="+tmp, "TEMP="+tmp, "CLAUDE_CONFIG_DIR="+cfg)
	cmd.Env = append(cmd.Env, env...)
	stdin, _ := cmd.StdinPipe()
	stdout, _ := cmd.StdoutPipe()
	var errb strings.Builder
	cmd.Stderr = &errb
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
	_, _ = io.WriteString(stdin, line+"\n")
	done := make(chan string, 1)
	go func() {
		var all strings.Builder
		sc := bufio.NewScanner(stdout)
		for sc.Scan() {
			all.WriteString(sc.Text() + "\n")
			if strings.Contains(sc.Text(), `"type":"result"`) {
				break
			}
		}
		done <- all.String()
	}()
	select {
	case out = <-done:
	case <-time.After(30 * time.Second):
		t.Fatal("the shim neither answered nor ended in 30s")
	}
	if !strings.Contains(out, `"type":"result"`) {
		err = cmd.Wait()
	}
	return out, errb.String(), err
}

// An interactive mode that doesn't come up ends the run, saying why, and
// never becomes -p: a -p request counts against the plan as another
// client's would, and starts without the interactive mode's cache. Nothing
// is kept for the next run, which tries the interactive mode again.
func TestShimNeverPrints(t *testing.T) {
	for _, c := range []struct {
		name, why string
		env       []string
	}{
		{"failed start", "something went wrong", []string{"FAKE_FAIL=1"}},
		{"untrusted folder", "trust the folder", []string{"FAKE_TRUST=1"}},
		// the disclaimer is the user's to accept in their own Claude Code
		// (#5042), said at once, not waited out
		{"bypass disclaimer left to the user", "asks to accept", []string{"FAKE_BYPASS=1"}},
		// a folder trusted for the run is not the disclaimer accepted:
		// the bridge trusts magpie's folder in the user's own account too
		{"bypass disclaimer with the folder trusted", "asks to accept", []string{"FAKE_BYPASS=1", TrustEnv + "=1"}},
		// at once, not after readyWait: runEnds waits 30s (#4504)
		{"asks to sign in", "sign", []string{"FAKE_LOGIN=1"}},
		{"first-run screens it stays on", "first-run screens", []string{"FAKE_ONBOARD=stuck"}},
		{"resume dialog it stays on", "resume the conversation", []string{"FAKE_RESUME=deaf"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			home := t.TempDir()
			out, stderr, err := runEnds(t, home, c.env)
			if err == nil || strings.Contains(out, "print mode") {
				t.Fatalf("ended %v, wrote %q", err, out)
			}
			if !strings.Contains(stderr, "claude-tui: ") || !strings.Contains(strings.ToLower(stderr), c.why) || strings.Contains(stderr, "-p") {
				t.Fatalf("stderr %q", stderr)
			}
			// the next run, Claude Code fixed, is the interactive mode
			out, stderr, err = runEnds(t, home, nil)
			if err != nil || strings.Contains(out, "print mode") || !strings.Contains(out, "echo: hello") {
				t.Fatalf("the next run ended %v, wrote %q, stderr %q", err, out, stderr)
			}
		})
	}
}

// The first message waits for Claude Code to have listed the tools of
// magpie's tool server, which it connects as its prompt shows: sent at
// the prompt, it was answered without the agent's tools (MinhuWang on X,
// a pi agent, the MCP server slow to load).
func TestShimFirstMessageWaitsForTools(t *testing.T) {
	listed := filepath.Join(t.TempDir(), "listed")
	cfg, _ := json.Marshal(map[string]any{"mcpServers": map[string]any{
		MCPServer: map[string]any{"command": "magpie", "args": []string{MCPCommand, "callback", "tools.json", listed}},
	}})
	args := slices.Clone(pArgs)
	args[slices.Index(args, "--mcp-config")+1] = string(cfg)
	start := time.Now()
	out := runShim(t, []string{"FAKE_MCP_DELAY=2s"}, append([]string{fakePath(t)}, args...), []string{"hello"}, 3)
	b, _ := json.Marshal(out[1]["message"])
	if out[1]["type"] != "assistant" || !strings.Contains(string(b), "echo: hello") || strings.Contains(string(b), "without magpie's tools") {
		t.Fatalf("the first turn said %s", b)
	}
	if d := time.Since(start); d < 2*time.Second {
		t.Fatalf("answered in %s, before the tools were listed", d)
	}
}

// A config folder whose onboarding isn't done (the account Claude Code
// is signed in to where `claude` was never run, #4817) is gone through
// as a person would: the text style kept, the security notes read on,
// the terminal setup skipped. Claude Code records it done, and the next
// run is shown none of it.
func TestShimGoesThroughOnboarding(t *testing.T) {
	for _, how := range []string{"1", "terminal"} {
		t.Run(how, func(t *testing.T) {
			home := t.TempDir()
			for run := range 2 {
				out, stderr, err := runEnds(t, home, []string{"FAKE_ONBOARD=" + how})
				if err != nil || !strings.Contains(out, "echo: hello") || strings.Contains(out, "print mode") {
					t.Fatalf("run %d ended %v, wrote %q, stderr %q", run, err, out, stderr)
				}
			}
			cfg := filepath.Join(home, "claude")
			if _, err := os.Stat(filepath.Join(cfg, "onboarded")); err != nil {
				t.Fatal("the onboarding wasn't recorded done")
			}
			if _, err := os.Stat(filepath.Join(cfg, "terminal-set-up")); err == nil {
				t.Fatal("the user's terminal was set up")
			}
		})
	}
}

// shimNoPrompt is the helper's verdict on a Claude Code that drew no prompt
// by its caller's deadline.
const shimNoPrompt = "claude-tui: Claude Code showed no prompt in the "

// shimCaseNotUp is whether a TestShimEndsAtItsCallersDeadline run ended
// before Claude Code reached what its case is about, and so says nothing
// of the case: the case's screen isn't in stderr, or the verdict is "no
// prompt" in a case that expects another. The screen is dumped after the
// verdict, so a slow start can draw the case's screen in between: the
// verdict "no prompt", then the trust question below it (#8417).
func shimCaseNotUp(stderr, why, screen string) bool {
	return !strings.HasPrefix(why, "showed no prompt") && strings.Contains(stderr, shimNoPrompt) ||
		screen != "" && !strings.Contains(stderr, screen)
}

// The verdict and the screen below it, as a full WSL run had them (#8417):
// run again, not failed; a case that expects "no prompt" isn't run again
// for it, and one whose screen has its question is judged.
func TestShimCaseNotUp(t *testing.T) {
	wd, _ := os.Getwd()
	const late = "claude-tui: Claude Code showed no prompt in the 3s its caller waits for it: nothing on its screen (0 bytes read); it runs no command, 8 MiB resident\n" +
		"claude-tui: screen| Accessing workspace:\nclaude-tui: screen| /private/tmp/magpie-trust-fixture\n" +
		"claude-tui: screen| Yes, I trust this folder\nclaude-tui: screen| Enter to confirm · Esc to cancel\n"
	trust := "asked whether to trust " + wd + ", not answered in the"
	for _, c := range []struct {
		name, stderr, why, screen string
		want                      bool
	}{
		{"no prompt, the trust question drawn after", late, trust, "trust this folder", true},
		{"the trust question told", "claude-tui: Claude Code " + trust + " 3s its caller waits for it\nclaude-tui: screen| Yes, I trust this folder\n", trust, "trust this folder", false},
		{"the trust question not drawn", "claude-tui: Claude Code " + trust + " 3s its caller waits for it\nclaude-tui: screen| Accessing workspace:\n", trust, "trust this folder", true},
		{"no prompt, as its case expects", shimNoPrompt + "3s its caller waits for it\nclaude-tui: screen| Starting up\n", "showed no prompt in the", "Starting up", false},
		{"no prompt, no /usage panel expected", shimNoPrompt + "3s its caller waits for it\n", "hadn't drawn /usage's panel in the", "", true},
		{"no /usage panel told", "claude-tui: Claude Code hadn't drawn /usage's panel in the 3s its caller waits for it\n", "hadn't drawn /usage's panel in the", "", false},
	} {
		if got := shimCaseNotUp(c.stderr, c.why, c.screen); got != c.want {
			t.Errorf("%s: not up = %v, want %v", c.name, got, c.want)
		}
	}
}

// A one-off run's caller (a /usage read, a test's "hi") tells the helper
// when it stops waiting (DeadlineEnv), and the helper ends then on its
// own, saying what Claude Code hadn't done and what it last drew. Killed
// at the caller's deadline instead, it said nothing, and the reading's
// error was "exit status 1" (#4830, mydosu, Windows).
func TestShimEndsAtItsCallersDeadline(t *testing.T) {
	wd, _ := os.Getwd()
	for _, c := range []struct {
		name, line, why, screen string
		env                     []string
	}{
		{"no prompt", `{"type":"user","message":{"role":"user","content":"hello"}}`, "showed no prompt in the", "Starting up", []string{"FAKE_STALL=1"}},
		// the question a saved account's reads waited out on (#4830,
		// mydosu): said, with the folder, never "showed no prompt"
		{"trust unanswered", `{"type":"user","message":{"role":"user","content":"hello"}}`, "asked whether to trust " + wd + ", not answered in the", "trust this folder", []string{"FAKE_TRUST=deaf", TrustEnv + "=1"}},
		// the disclaimer the spawned claude sat on for 45s, then died in a
		// loop of them (#5042): said, never "showed no prompt"
		{"bypass disclaimer unanswered", `{"type":"user","message":{"role":"user","content":"hello"}}`, "asked to accept running in Bypass Permissions mode, not answered in the", "Bypass Permissions mode", []string{"FAKE_BYPASS=deaf", BypassEnv + "=1"}},
		// the Claude in Chrome offer taking no key: said, with what the
		// screen shows. Its Esc cleared the screen, and the error ended
		// on nothing (sowhynot)
		{"chrome offer unanswered", `{"type":"user","message":{"role":"user","content":"hello"}}`, "asked whether to use Claude in Chrome, not answered in the", "No, keep browser tools off", []string{"FAKE_CHROME=deaf"}},
		{"resume dialog unanswered", `{"type":"user","message":{"role":"user","content":"hello"}}`, "asked whether to resume the conversation, not answered in the", "Resume this conversation?", []string{"FAKE_RESUME=deaf"}},
		// FAKE_USAGE names no panel: nothing is drawn for /usage
		{"no /usage panel", `{"type":"command","command":"/usage"}`, "hadn't drawn /usage's panel in the", "", []string{"FAKE_USAGE=" + filepath.Join(t.TempDir(), "none")}},
		// the banner drawn again and no panel after it: never told as one
		{"banner, no /usage panel", `{"type":"command","command":"/usage"}`, "hadn't drawn /usage's panel in the", "magpie-claude-work-501", []string{"FAKE_USAGE_BANNER=never"}},
		// Claude Code up only after the first deadline, as on a loaded
		// machine: run again with more time, never failed for it
		{"trust unanswered, slow to start", `{"type":"user","message":{"role":"user","content":"hello"}}`, "asked whether to trust " + wd + ", not answered in the", "trust this folder", []string{"FAKE_TRUST=deaf", TrustEnv + "=1", "FAKE_SLOW_START=3500ms"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			// The deadline counts from before the helper and Claude Code
			// start, and a loaded machine can take longer than it to bring
			// them up: "showed no prompt in the 2.8s" at load 13-20, and
			// in other full runs (#5079). A run that ended at it with no
			// prompt shown, before Claude Code drew what the case is about,
			// says nothing of the case, and runs again with twice the time;
			// so does one that ended after the prompt but before the case's
			// screen was drawn (the banner case, "❯ /usage" alone).
			// One whose screen has it is told as it is: the helper misread it.
			for wait := 3 * time.Second; ; wait *= 2 {
				start := time.Now()
				by := start.Add(wait).UnixMilli()
				out, stderr, err := runEndsTold(t, t.TempDir(), append(c.env, DeadlineEnv+"="+strconv.FormatInt(by, 10)), c.line)
				d := time.Since(start)
				if err == nil || strings.Contains(out, `"type":"result"`) {
					t.Fatalf("ended %v, wrote %q", err, out)
				}
				notUp := shimCaseNotUp(stderr, c.why, c.screen)
				if notUp && wait < 12*time.Second {
					t.Logf("not up in %s, again with %s: %q", wait, 2*wait, stderr)
					continue
				}
				if !strings.Contains(stderr, "claude-tui: Claude Code "+c.why) || !strings.Contains(stderr, c.screen) {
					t.Fatalf("stderr %q", stderr)
				}
				// at the deadline, with room for a slow machine to end it;
				// the helper's own waits (20s, 45s) say "in 20s", never "in
				// the …s its caller waits for it" (c.why)
				if d < wait-500*time.Millisecond || d > wait+12*time.Second {
					t.Fatalf("ended after %s, the deadline %s", d, wait)
				}
				return
			}
		})
	}
}

// Claude Code 2.1.319's Claude in Chrome offer turns away a key sent just
// after it opens and draws nothing again: the Esc sent the moment it was
// drawn was lost, and every run waited on it until its caller gave up,
// "showed no prompt" and nothing after it (sowhynot, a /usage read and
// the endpoint test alike). It is declined once it has stayed drawn, and
// declined again when the screen stays as it was.
func TestShimDeclinesChromeOffer(t *testing.T) {
	home := t.TempDir()
	for run := range 2 {
		out, stderr, err := runEnds(t, home, []string{"FAKE_CHROME=1"})
		if err != nil || !strings.Contains(out, "echo: hello") || strings.Contains(out, "print mode") {
			t.Fatalf("run %d ended %v, wrote %q, stderr %q", run, err, out, stderr)
		}
	}
	if _, err := os.Stat(filepath.Join(home, "claude", "chrome-declined")); err != nil {
		t.Fatal("the offer wasn't declined")
	}
}

// TestResumeDialogRecognition checks that Claude Code's cold-resume quota
// warning and older-session summary offer are recognised as live dialogs
// while conversation history quoting them above a prompt is ignored.
func TestResumeDialogRecognition(t *testing.T) {
	quota := "───── Resume this conversation? This conversation has been inactive for 12m and is 314.7k tokens long. " +
		"Resuming it will use about 6% of your 5-hour usage limit. ❯ 1. Resume 2. Start a new conversation " +
		"Claude can look this one up if you refer to it later Enter to confirm · Esc to resume"
	older := "───── This session is 2h old and 150k tokens. Resuming the full session will consume a substantial portion of your usage limits. " +
		"We recommend resuming from a summary. ❯ 1. Resume from summary (instant, recommended) 2. Resume full session as-is 3. Don't ask me again Enter to confirm · Esc to cancel"
	// Claude Code 2.1.332's wording of the summary offer
	summary := "───── This session is 2h old and 150k tokens. Resuming the full session uses a lot of your usage limits. " +
		"Resuming from a summary uses less. ❯ 1. Resume from summary (instant, recommended) 2. Resume full session as-is 3. Don't ask again Enter to confirm · Esc to cancel"
	for name, words := range map[string]string{
		"cold-resume quota":             quota,
		"older-session summary":         older,
		"older-session summary 2.1.332": summary,
	} {
		if !resumeDialog(words) {
			t.Errorf("%s: not recognised as a resume dialog: %q", name, words)
		}
		if resumeDialog(words + " " + strings.Repeat("later conversation history ", 20) + "❯ ") {
			t.Errorf("%s: history quoting the dialog above a prompt matched as a live dialog", name)
		}
	}
}

// Claude Code's interactive mode can show a confirmation dialog when
// resuming a long/inactive session (cold-resume quota warning or
// older-session summary offer). The helper dismisses both with Esc once
// settled (retrying past an initial deaf window) so the full session
// resumes as-is without starting a new conversation or compacting.
func TestShimResumesPastResumeDialogs(t *testing.T) {
	for _, how := range []string{"quota", "older"} {
		t.Run(how, func(t *testing.T) {
			home := t.TempDir()
			out, stderr, err := runEnds(t, home, []string{"FAKE_RESUME=" + how})
			if err != nil || !strings.Contains(out, "echo: hello") || strings.Contains(out, "print mode") {
				t.Fatalf("ended %v, wrote %q, stderr %q", err, out, stderr)
			}
			cfg := filepath.Join(home, "claude")
			if _, err := os.Stat(filepath.Join(cfg, "resume-dismissed")); err != nil {
				t.Fatal("the resume dialog wasn't dismissed with Esc")
			}
			if _, err := os.Stat(filepath.Join(cfg, "resume-compacted")); err == nil {
				t.Fatal("the older-session dialog compacted the session instead of resuming as-is")
			}
		})
	}
}

// Claude Code 2.1.329's trust question, as a real run drew it, is the
// question, read from what was drawn and from the screen alike, with "No,
// exit" chosen: its heading is "Quick safety check", and "trust this
// folder" is in its Yes row alone, under the No row. Read as a question
// with its words above both rows, it was none, and a run told to trust
// the folder waited out readyWait on it, 502 on every account
// (@ahz2ygnhjmIJ0E0 on X).
func TestTrustQuestionOf2_1_329(t *testing.T) {
	s := drawn(trustScreen, 0)
	now, _ := s.looks()
	for name, p := range map[string]string{"drawn": s.Plain(), "screen": now} {
		words := strings.Join(strings.Fields(p), " ")
		if !optionDialog(words, trustAsk, trustRow) {
			t.Errorf("%s: not the trust question: %q", name, words)
		}
		if optionDialog(words, bypassAsk, bypassRow) {
			t.Errorf("%s: read as the Bypass Permissions disclaimer", name)
		}
	}
	if p := s.Plain(); tuidrive.LastAt(trustNo, p) < 0 || tuidrive.LastAt(trustYes, p) >= 0 {
		t.Errorf("No isn't the choice drawn: %q", p)
	}
}

func TestShimTrustsWhenTold(t *testing.T) {
	out := runShim(t, []string{"FAKE_TRUST=1", TrustEnv + "=1"}, append([]string{fakePath(t)}, pArgs...), []string{"hello"}, 3)
	if out[0]["subtype"] != "init" || out[1]["type"] != "assistant" {
		t.Fatalf("got %v, want an interactive turn", out)
	}
}

// The Bypass Permissions disclaimer, drawn where the claude magpie spawns
// runs with --dangerously-skip-permissions (the user's claude may be a
// wrapper that adds it, #5042) and the config folder hasn't accepted it
// once, is told yes when BypassEnv says so: only in an account folder of
// magpie's (claudeBypassEnv), since Claude Code records the acceptance in
// that folder's settings.json and the next run is shown none of it.
func TestShimAcceptsBypassDisclaimer(t *testing.T) {
	out := runShim(t, []string{"FAKE_BYPASS=1", BypassEnv + "=1"}, append([]string{fakePath(t)}, pArgs...), []string{"hello"}, 3)
	if out[0]["subtype"] != "init" || out[1]["type"] != "assistant" {
		t.Fatalf("got %v, want an interactive turn", out)
	}
}

// A resumed conversation whose history holds the dialogs' words and
// option rows is not a dialog: the prompt box is showing, and the run
// goes on, with no BypassEnv or TrustEnv to answer one (@alisenray on X:
// every --resume failed at 45s, "not answered", no dialog on screen).
func TestShimIgnoresDialogWordsInHistory(t *testing.T) {
	out := runShim(t, []string{"FAKE_HISTORY=1"}, append([]string{fakePath(t)}, pArgs...), []string{"hello"}, 3)
	if out[0]["subtype"] != "init" || out[1]["type"] != "assistant" {
		t.Fatalf("got %v, want an interactive turn", out)
	}
}

// longMessage is a message Claude Code 2.1.316 would take pasted whole
// as pasted material: lines, a line that is an image file's name, one of
// 2000 characters with no space, words in Chinese, tabs and an emoji
// joined of several.
func longMessage() string {
	var b strings.Builder
	b.WriteString("Fix the failing test, then run the suite again.\n")
	for i := range 40 {
		fmt.Fprintf(&b, "line %d:\tsome words of the request, %s\n", i, strings.Repeat("修复这个测试 ", i%3))
	}
	b.WriteString("screenshot.png\n'shot two.jpeg'\n")
	b.WriteString(strings.Repeat("x", 2000) + "\n")
	b.WriteString(strings.Repeat("👩‍👩‍👧‍👦", 300) + "\n")
	b.WriteString("Then tell me what changed.")
	return b.String()
}

// parts cuts text into parts Claude Code takes as typed words (2.1.316:
// at most 800 UTF-16 units, a tab as four, and 2 line breaks), each
// written under the 1024 bytes Windows 10's conhost loses, with no line
// Claude Code would try as an image file first, and together the text.
func TestParts(t *testing.T) {
	texts := []string{"", "short", "a\nb\nc\nd", longMessage(), strings.Repeat("\n", 7), strings.Repeat("\t", 300),
		"[I", "[O", "see [I", "[I[O[I", strings.Repeat("a", 778) + "[Ibc", strings.Repeat("a", 778) + "[Obc"}
	for _, name := range imageNames("/s/a") {
		texts = append(texts, name, "see\n"+name+"\nhere", "at "+name+" and "+name)
	}
	// a name cut out of a longer word, whichever character the part ends at
	for n := 770; n < 1000; n++ {
		texts = append(texts, "/s"+strings.Repeat("/", n)+"a.pngs and more", "/s"+strings.Repeat("/", n)+`a.\j\p\e\gs`)
	}
	for _, text := range texts {
		ps := parts(text)
		if got := strings.Join(ps, ""); got != text {
			t.Fatalf("parts of %.40q join to %.40q", text, got)
		}
		for _, p := range ps {
			units := 0
			for _, r := range p {
				units += utf16Len(r)
				if r == '\t' {
					units += 3
				}
			}
			if p == "" || units > 800 || strings.Count(p, "\n") > 2 || len("\x1b[200~"+p+"\x1b[201~") >= 1024 {
				t.Errorf("part %q: %d units, %d breaks, %d bytes", p, units, strings.Count(p, "\n"), len(p))
			}
			if names := filesNamed(p); names != nil {
				t.Errorf("part %q of %.40q names image files: %q", p, text, names)
			}
			if strings.HasSuffix(p, "[I") || strings.HasSuffix(p, "[O") {
				t.Errorf("part %q of %.40q ends as a change of focus does", p, text)
			}
			if r, _ := utf8.DecodeRuneInString(p); r == 0x200d {
				t.Errorf("part %q starts with a joiner", p)
			}
		}
	}
}

// imageNames are the spellings of the image file at base (its extension
// left out) that Claude Code reads as it.
func imageNames(base string) (names []string) {
	for _, ext := range []string{".png", ".PNG", ".jpg", ".jpeg", ".gif", ".webp", `.\png`, `\.p\n\g`, `.\j\p\e\g`, `.we\bp`} {
		names = append(names, base+ext)
	}
	for _, blank := range "\t \u00a0\u1680\u2003\u202f\u205f\u3000\ufeff" {
		names = append(names, base+".png"+string(blank), string(blank)+base+`.p\ng`+string(blank)+string(blank))
	}
	return append(names, `"`+base+`.png"`, `'`+base+`.p\ng'`+"\u3000")
}

// What a message's middle, pasted whole, says is left as it is but for a
// blank and what shows as nothing after a name, and names no file.
func TestUnnamed(t *testing.T) {
	for _, name := range imageNames("/s/a") {
		if filesNamed(name) == nil {
			t.Fatalf("%q isn't a name Claude Code reads", name)
		}
		for _, text := range []string{name, "see\n" + name + "\nhere", "at " + name + " and " + name, name + "\n" + name} {
			got := unnamed(text)
			if names := filesNamed(got); names != nil {
				t.Errorf("unnamed(%q) = %q names %q", text, got, names)
			}
			if strings.ReplaceAll(got, " \u2060", "") != text {
				t.Errorf("unnamed(%q) = %q, other words", text, got)
			}
			if again := unnamed(got); again != got {
				t.Errorf("unnamed(%q) = %q", got, again)
			}
		}
	}
	for _, text := range []string{"", "no name", "a.pngs", "a.png, b.jpg; c.gif|", "[I"} {
		if got := unnamed(text); got != text {
			t.Errorf("unnamed(%q) = %q", text, got)
		}
	}
}

// A caller's words reach Claude Code as words: none is read as an image
// file of this computer, however its name is spelled and wherever it
// stands, in a message typed in parts and in the middle of one too long for
// that, nor as a paste of the clipboard's picture. The words may be those
// of someone on another computer.
func TestShimWordsAddNoPicture(t *testing.T) {
	file := filepath.ToSlash(filepath.Join(t.TempDir(), "red.png"))
	if err := os.WriteFile(file, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	lines := strings.Repeat("a line of the history\n", 200)
	padded := filepath.ToSlash(filepath.VolumeName(file)) + strings.Repeat("/", 780-len("look at\n")-len(file)) + strings.TrimPrefix(file, filepath.ToSlash(filepath.VolumeName(file)))
	for name, c := range map[string]struct {
		msg string
		env []string
	}{
		"on a line":                {"look at\n" + file + "\nnow", nil},
		"before a wide blank":      {"look at\n" + file + "\u3000\nnow", nil},
		"escaped":                  {"look at\n" + strings.TrimSuffix(file, "ng") + "\\ng\nnow", nil},
		"cut out of a longer word": {"look at\n" + padded + "xyz and more", nil},
		"in a huge one's middle":   {lines + file + "\n'" + file + "'\n" + lines, []string{"FAKE_TYPED=1000,1000"}},
		"the clipboard's":          {"[I", nil},
		"the clipboard's, lost":    {"[O", nil},
		"a focus tail":             {"what does it send? \\e[I", nil},
	} {
		t.Run(name, func(t *testing.T) {
			out := runShim(t, append(c.env, "FAKE_COMPOSE=take"), append([]string{fakePath(t)}, pArgs...), []string{c.msg}, 3)
			var said string
			for _, m := range out[1:] {
				if m["type"] == "assistant" {
					b, _ := m["message"].(map[string]any)["content"].([]any)
					said, _ = b[0].(map[string]any)["text"].(string)
				}
			}
			if strings.Contains(said, "[Image #") || strings.Contains(said, "secret") {
				t.Fatalf("Claude Code took a picture of this computer: %.300q", said)
			}
			said = regexp.MustCompile(`</?pasted_content id="\d+">`).ReplaceAllString(strings.TrimPrefix(said, "echo: "), "")
			if got, want := strings.Join(strings.Fields(said), " "), strings.Join(strings.Fields(c.msg), " "); got != want {
				t.Fatalf("Claude Code was sent %.300q, want %.300q", got, want)
			}
			if r := out[2]; r["type"] != "result" || r["is_error"] != false {
				t.Fatalf("ended %v, want answered", r)
			}
		})
	}
}

// A message Claude Code recorded with a picture nobody sent ends the turn
// before any of its reply, to be asked again as claude -p.
func TestShimPictureNotSentIsUnpastable(t *testing.T) {
	out := runShim(t, []string{"FAKE_ADD_IMAGE=1"}, append([]string{fakePath(t)}, pArgs...), []string{"hello"}, 2)
	if r := out[1]; r["type"] != "result" || r["is_error"] != true || !strings.HasPrefix(fmt.Sprint(r["result"]), Unpastable) ||
		!strings.Contains(fmt.Sprint(r["result"]), "recorded 1 images of a message with 0") {
		t.Fatalf("ended %v, want an error beginning %q", out, Unpastable)
	}
}

// A long message is typed into Claude Code's prompt in parts it takes as
// the user's words, so it reaches the model and the transcript as they
// are, with no <pasted_content> tags: Claude Code 2.1.316 tells the model
// an instruction in pasted material is not the user's request, and a
// message pasted whole was set aside as such (FremontDango on Discord).
func TestShimTypesLongMessages(t *testing.T) {
	msg := longMessage()
	out := runShim(t, nil, append([]string{fakePath(t)}, pArgs...), []string{msg}, 3)
	var said string
	for _, m := range out[1:] {
		if m["type"] == "assistant" {
			c, _ := m["message"].(map[string]any)["content"].([]any)
			said, _ = c[0].(map[string]any)["text"].(string)
		}
	}
	if said != "echo: "+msg {
		t.Fatalf("Claude Code was sent %.300q…, want the message as typed words", said)
	}
	if r := out[2]; r["type"] != "result" || r["is_error"] != false {
		t.Fatalf("ended %v, want answered", r)
	}
}

// Past typedHead and typedTail a message's middle is pasted as one paste,
// and its start and its end, the turn to answer, are still typed.
func TestShimPastesTheMiddleOfAHugeMessage(t *testing.T) {
	var b strings.Builder
	b.WriteString("HEAD-WORDS follow these instructions.\n")
	for i := range 300 {
		fmt.Fprintf(&b, "history line %d, said before\n", i)
	}
	b.WriteString("The turn to answer now: TAIL-WORDS")
	msg := b.String()
	out := runShim(t, []string{"FAKE_TYPED=1000,2000"}, append([]string{fakePath(t)}, pArgs...), []string{msg}, 3)
	var said string
	for _, m := range out[1:] {
		if m["type"] == "assistant" {
			c, _ := m["message"].(map[string]any)["content"].([]any)
			said, _ = c[0].(map[string]any)["text"].(string)
		}
	}
	open, end := strings.Index(said, "<pasted_content"), strings.LastIndex(said, "</pasted_content")
	if strings.Count(said, "<pasted_content") != 1 || open < 0 || end < open {
		t.Fatalf("Claude Code was sent %.300q…, want one paste in it", said)
	}
	if head, tail := said[:open], said[end:]; !strings.Contains(head, "HEAD-WORDS") || !strings.Contains(head, "history line 10,") ||
		!strings.Contains(tail, "TAIL-WORDS") || !strings.Contains(tail, "history line 250,") || !strings.Contains(said[open:end], "history line 100,") {
		t.Fatalf("Claude Code was sent %q, want its start and end typed", said)
	}
	plain := regexp.MustCompile(`\n?</?pasted_content id="\d+">\n?`).ReplaceAllString(strings.TrimPrefix(said, "echo: "), "")
	if plain != msg {
		t.Fatalf("Claude Code was sent %q without its tags, want %q", plain, msg)
	}
}

func TestPasteable(t *testing.T) {
	// a blank, or what shows as nothing, is seen through, and kept
	for _, r := range "\u00a0\u1680\u2000\u2009\u202f\u205f\u3000\ufeff\u200b\u2060\u00ad\u034f\u115f\u1160\u180e\u2800\u3164\uffa0\ufe0f\ufff9\ufffc\ufffd\ue000\u0301\u0378\U000E0001" {
		for _, before := range []string{string(r), " " + string(r), string(r) + "\n" + string(r)} {
			for _, sign := range []string{"/", "!", "#", "&"} {
				if got, want := pasteable(before+sign+"x"), userMark+strings.TrimLeft(before, " ")+sign+"x"; got != want {
					t.Errorf("pasteable(%q) = %q, want %q", before+sign+"x", got, want)
				}
			}
			if got := pasteable(before + "x /y"); got != before+"x /y" {
				t.Errorf("pasteable(%q) = %q", before+"x /y", got)
			}
		}
		// in the middle of a word it is read without
		in := "ex" + string(r) + "it"
		if got := pasteable(in); Unshown(r) && got != userMark+in || !Unshown(r) && got != in {
			t.Errorf("pasteable(%q) = %q", in, got)
		}
		if Unshown(r) && !heldBare(in) {
			t.Errorf("%q isn't held", in)
		}
	}
	// a message is judged as it is once its characters are composed, and
	// no two that only look alike are taken for one
	marked := func(s string) bool { return strings.HasPrefix(pasteable(s), userMark) }
	for r := rune(0x80); r <= unicode.MaxRune; r++ {
		s := string(r)
		c, k := norm.NFC.String(s), norm.NFKC.String(s)
		for _, rest := range []string{"x", "x /y", ""} {
			if c != s && marked(s+rest) != marked(c+rest) {
				t.Errorf("%q is judged otherwise than %q", s+rest, c+rest)
			}
			if k != c && !unread(r) && marked(s+rest) {
				t.Errorf("%q is taken for %q", s+rest, k+rest)
			}
		}
	}
	for _, c := range []struct {
		in   string
		want string
	}{
		{"hello", "hello"},
		{"/help", userMark + "/help"},
		{"  !ls", userMark + "!ls"},
		{"# note", userMark + "# note"},
		{"a\r\nb\x1b[201~c", "a\nb[201~c"},
		{"x / y", "x / y"},
		{"\u200f/help", userMark + "/help"},
		{"\u061c!run", userMark + "!run"},
		{"\u202a# note\u202c", userMark + "# note"},
		{"\u2067&task\u2069", userMark + "&task"},
		{"a\u200bb 👩\u200d💻", "a\u200bb 👩\u200d💻"},
		{"exit", userMark + "exit"},
		{" :q!\u00a0", userMark + ":q!\u00a0"},
		{"\u3000quit\n", userMark + "\u3000quit\n"},
		{"exit now", "exit now"},
		{"Exit", "Exit"},
		{"\u3164한글 /x", "\u3164한글 /x"},
		{"\u3000看 #1", "\u3000看 #1"},
		{"❤\ufe0f /x", "❤\ufe0f /x"},
		{"می\u200cخواهم !", "می\u200cخواهم !"},
		{"a\u0085b\u009bc", "abc"},
		{"a\u2028b\u2029c", "a\nb\nc"},
	} {
		if got := pasteable(c.in); got != c.want {
			t.Errorf("pasteable(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

type lines struct {
	out          []map[string]any
	rows, overed int
}

func (l *lines) emit(v any) {
	b, _ := json.Marshal(v)
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	l.out = append(l.out, m)
}
func (l *lines) sawRow()   { l.rows++ }
func (l *lines) turnOver() { l.overed++ }

func TestTranslatorAPIError(t *testing.T) {
	l := &lines{}
	tr := newTranslator(l)
	for _, row := range []string{
		`{"type":"user","message":{"role":"user","content":"hi"}}`,
		`{"type":"assistant","isApiErrorMessage":true,"apiErrorStatus":429,"apiErrorParams":{"rate_limit_info":{"status":"rejected"}},"message":{"id":"x","model":"<synthetic>","content":[{"type":"text","text":"You've hit your limit"}]}}`,
		`{"type":"system","subtype":"turn_duration"}`,
		`{"type":"user","isSidechain":true,"message":{"role":"user","content":"agent"}}`,
	} {
		tr.row([]byte(row))
	}
	kinds := []string{}
	for _, m := range l.out {
		kinds = append(kinds, m["type"].(string))
	}
	if !slices.Equal(kinds, []string{"assistant", "rate_limit_event", "result"}) || l.rows != 1 || l.overed != 2 {
		t.Fatalf("got %v (rows %d, over %d)", l.out, l.rows, l.overed)
	}
	if r := l.out[2]; r["is_error"] != true || r["result"] != "You've hit your limit" || r["api_error_status"] != float64(429) {
		t.Fatalf("result %v", r)
	}
}

// A refusal Anthropic gave a code of its own is told with it, as -p's result
// has it, and one without says none.
func TestTranslatorAPIErrorCode(t *testing.T) {
	for code, row := range map[any]string{
		"claude_code_version_too_old": `{"type":"assistant","isApiErrorMessage":true,"apiErrorStatus":400,"apiErrorCode":"claude_code_version_too_old","error":"invalid_request","message":{"id":"x","model":"<synthetic>","content":[{"type":"text","text":"API Error: 400 no"}]}}`,
		nil:                           `{"type":"assistant","isApiErrorMessage":true,"apiErrorStatus":400,"error":"invalid_request","message":{"id":"x","model":"<synthetic>","content":[{"type":"text","text":"API Error: 400 no"}]}}`,
	} {
		l := &lines{}
		tr := newTranslator(l)
		for _, r := range []string{`{"type":"user","message":{"role":"user","content":"hi"}}`, row, `{"type":"system","subtype":"turn_duration"}`} {
			tr.row([]byte(r))
		}
		last := l.out[len(l.out)-1]
		if last["type"] != "result" || last["api_error_status"] != float64(400) || last["api_error_code"] != code {
			t.Errorf("result %v, want the code %v", last, code)
		}
	}
}

// An assistant row is told with its uuid, its place in the session, as
// -p tells it: the bridge cuts a branch of the session there (bbfatx on
// X). Told without it, no branch could be made of an interactive run's
// session.
func TestTranslatorTellsTheRowsUUID(t *testing.T) {
	l := &lines{}
	tr := newTranslator(l)
	tr.row([]byte(`{"type":"assistant","uuid":"row-1","message":{"id":"m","model":"claude-opus-5-5","content":[{"type":"tool_use","id":"toolu_1","name":"mcp__tools__Read","input":{}}]}}`))
	if len(l.out) != 1 || l.out[0]["uuid"] != "row-1" {
		t.Fatalf("got %v", l.out)
	}
}

// A Claude Code in WSL is pasted an image's path as the distro reads it,
// and is handed TERM through WSLENV, the gateway's own names kept.
func TestShimInWSL(t *testing.T) {
	s := &shim{wsl: &WSL{Args: []string{"-d", "Ubuntu"}, Mount: "/mnt/", Projects: `\\wsl$\Ubuntu\home\me\.claude\projects`}}
	if got := s.path(`C:\Users\me\AppData\Local\Temp\magpie-images-1\1.png`); got != "/mnt/c/Users/me/AppData/Local/Temp/magpie-images-1/1.png" {
		t.Fatalf("path %q", got)
	}
	if got := (&shim{}).path("/tmp/a.png"); got != "/tmp/a.png" {
		t.Fatalf("this machine's path %q", got)
	}
	t.Setenv(WSLEnv, `{"args":["-d","Ubuntu"],"projects":"x"}`)
	t.Setenv("WSLENV", "CLAUDE_CONFIG_DIR/p")
	env := childEnv()
	var wslenv []string
	for _, e := range env {
		if strings.HasPrefix(e, WSLEnv+"=") {
			t.Fatalf("the child was handed %s", e)
		}
		if strings.HasPrefix(strings.ToUpper(e), "WSLENV=") {
			wslenv = append(wslenv, e)
		}
	}
	if len(wslenv) != 1 || wslenv[0] != "WSLENV=CLAUDE_CONFIG_DIR/p:TERM" {
		t.Fatalf("WSLENV %q", wslenv)
	}
	// the tap's go through WSLENV too, in place of the shim's own
	t.Setenv("BUN_OPTIONS", "--smol")
	env = childEnv("BUN_OPTIONS=--preload /mnt/c/t/tap.js", tapEnv+"=/mnt/c/t/tap.jsonl")
	var bun []string
	for _, e := range env {
		if strings.HasPrefix(e, "BUN_OPTIONS=") || strings.HasPrefix(e, tapEnv+"=") || strings.HasPrefix(e, "WSLENV=") {
			bun = append(bun, e)
		}
	}
	if want := []string{"WSLENV=CLAUDE_CONFIG_DIR/p:TERM:BUN_OPTIONS:" + tapEnv, "BUN_OPTIONS=--preload /mnt/c/t/tap.js", tapEnv + "=/mnt/c/t/tap.jsonl"}; !slices.Equal(bun, want) {
		t.Fatalf("env %q, want %q", bun, want)
	}
}

// /usage is typed, and the windows its panel shows are told as -p's
// /usage lines say them, in a result naming its local command; the
// panel is the bytes Claude Code 2.1.316 drew, a bar, then "81%", then
// "used", each placed by a move of the cursor.
func TestShimReadsUsage(t *testing.T) {
	panel, _ := filepath.Abs(filepath.Join("testdata", "usage-2.1.316.bin"))
	out := runShim(t, []string{"FAKE_USAGE=" + panel}, append([]string{fakePath(t)}, pArgs...), []string{`raw:{"type":"command","command":"/usage"}`}, 2)
	want := "Current session: 0% used · resets 12am (Asia/Shanghai)\nCurrent week (all models): 81% used · resets Nov 4 at 6am (Asia/Shanghai)"
	if r := out[1]; r["type"] != "result" || r["is_error"] != false || r["local_command"] != "usage" || r["result"] != want {
		t.Fatalf("told %v", r)
	}
}

// Claude Code draws in the terminal the helper gives it, 200 by 50 on
// every system, so a panel with three windows sits below the 24th row.
// Each is read: read on an 80 by 24 grid, the rows under the 24th were
// drawn over one another, and only the last window drawn was told
// (#4988, "7 days · Fable" alone on a Team plan; shinnqy on X).
func TestShimReadsUsageBelowTheTwentyFourthRow(t *testing.T) {
	// as 2.1.316 draws: from the top, down by rows (CR, ESC[nB), each
	// figure placed at its column (ESC[55G)
	var b strings.Builder
	b.WriteString("\x1b[H\r\x1b[29B   Settings  Status   Config   Usage   Stats\x1b[K")
	for _, w := range []struct{ name, used, reset string }{
		{"Current session", "29%", "Resets 2pm (Asia/Shanghai)"},
		{"Current week (all models)", "17%", "Resets Nov 8 at 4am (Asia/Shanghai)"},
		{"Current week (Fable)", "0%", "Resets Nov 8 at 4am (Asia/Shanghai)"},
	} {
		b.WriteString("\r\x1b[2B   " + w.name + "\x1b[K")
		b.WriteString("\r\x1b[1B   " + strings.Repeat("█", 10) + "\x1b[55G" + w.used + "\x1b[59Gused\x1b[K")
		b.WriteString("\r\x1b[1B   " + w.reset + "\x1b[K")
	}
	b.WriteString("\r\x1b[2B   Esc to cancel\x1b[K\x1b[50;1H")
	// a frame later the session's figure is drawn again, only the cells
	// that changed, as Claude Code's renderer does
	b.WriteString("\x1b[H\r\x1b[32B\x1b[55G30%\x1b[50;1H")
	panel := filepath.Join(t.TempDir(), "usage-200x50.bin")
	if err := os.WriteFile(panel, []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	out := runShim(t, []string{"FAKE_USAGE=" + panel}, append([]string{fakePath(t)}, pArgs...), []string{`raw:{"type":"command","command":"/usage"}`}, 2)
	want := "Current session: 30% used · resets 2pm (Asia/Shanghai)\nCurrent week (all models): 17% used · resets Nov 8 at 4am (Asia/Shanghai)\nCurrent week (Fable): 0% used · resets Nov 8 at 4am (Asia/Shanghai)"
	if r := out[1]; r["type"] != "result" || r["is_error"] != false || r["result"] != want {
		t.Fatalf("told %v", r)
	}
}

// usagePanel200 is /usage's panel as Claude Code 2.1.316 draws it in the
// helper's 200 by 50 terminal, from its Usage tab (ko: the tabs, the
// session's cost, then what gi draws for the plan), a row at a time
// (CR, ESC[nB). The words are 2.1.316's own; the Enterprise panels below
// weren't captured from a real account, and are built from them.
func usagePanel200(t *testing.T, rows ...string) string {
	t.Helper()
	var b strings.Builder
	b.WriteString("\x1b[H\r\x1b[20B   Settings  Status   Config   Usage   Stats\x1b[K")
	for _, r := range append([]string{"", " Session", "", " Total cost:            $0.0000", " Total duration (API):  0s",
		" Total duration (wall): 10s", " Total code changes:    0 lines added, 0 lines removed",
		" Usage:                 0 input, 0 output, 0 cache read, 0 cache write", ""}, rows...) {
		b.WriteString("\r\x1b[1B   " + r + "\x1b[K")
	}
	b.WriteString("\x1b[50;1H")
	panel := filepath.Join(t.TempDir(), "usage-200x50.bin")
	if err := os.WriteFile(panel, []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	return panel
}

// A Claude Enterprise account with a five-hour window only, idle: its
// panel draws no window, Anthropic leaving each out until the request that
// starts it, at most the plan's credit. It was told as the panel's words,
// and Claude Code's banner above them was the card's error ("Claude Code's
// usage showed no usage figures: …magpie-claude-work…", koohoko5924,
// v0.1.3057). It is told as no window started.
func TestShimReadsUsageWithNoWindow(t *testing.T) {
	for name, rows := range map[string][]string{
		"none":                {" Esc to cancel"},
		"credit":              {" Usage credits", " ████▌" + strings.Repeat(" ", 46) + "12% used", " Resets Dec 1 (Asia/Shanghai)", "", " Esc to cancel"},
		"what's contributing": {" What's contributing to your usage?", " Approximate · sessions on this machine only", "", " Esc to cancel"},
	} {
		t.Run(name, func(t *testing.T) {
			out := runShim(t, []string{"FAKE_USAGE=" + usagePanel200(t, rows...), "FAKE_USAGE_BANNER=0"},
				append([]string{fakePath(t)}, pArgs...), []string{`raw:{"type":"command","command":"/usage"}`}, 2)
			if r := out[1]; r["type"] != "result" || r["is_error"] != false || r["result"] != NoUsageWindow {
				t.Fatalf("told %v", r)
			}
		})
	}
}

// Anthropic turning the usage page's requests away for a while is a
// failure to load, told with the panel's own words, retried once: read as
// a panel with no window, its reason was lost. The banner above the panel
// is never the reason (koohoko5924).
func TestShimToldWhyUsageFailed(t *testing.T) {
	for _, why := range []string{
		"Failed to load usage data",
		"Claude is temporarily limiting requests to the usage page (not your usage limit). Try again in a moment.",
		"Usage endpoint is rate limited until 12:11am.",
	} {
		t.Run(why, func(t *testing.T) {
			failed := usagePanel200(t, " Error: "+why, "", " r to retry · Esc to cancel")
			out := runShim(t, []string{"FAKE_USAGE=" + failed, "FAKE_USAGE_FIRST=" + failed, "FAKE_USAGE_THEN=retry-fails", "FAKE_USAGE_BANNER=0"},
				append([]string{fakePath(t)}, pArgs...), []string{`raw:{"type":"command","command":"/usage"}`}, 2)
			want := "/usage couldn't load the plan's usage: Error: " + why
			if r := out[1]; r["type"] != "result" || r["is_error"] != true || r["result"] != want {
				t.Fatalf("told %v, want %q", r, want)
			}
		})
	}
}

func TestUsageWhy(t *testing.T) {
	banner := "▐▛███▜▌ Claude Code v2.1.316 ▘▘ ▝▝ /private/var/folders/3d/x/T/magpie-claude-work-501 ──── ❯ /usage ──── "
	for screen, want := range map[string]string{
		banner + "Settings Status Config Usage Stats Session Total cost: $0.0000 Usage: 0 input, 0 output, 0 cache read, 0 cache write Error: Failed to load usage data r to retry · Esc to cancel":            "Error: Failed to load usage data",
		banner + "Settings Status Config Usage Stats Session Total cost: $1.20 Total code changes: 403 lines added, 2 lines removed Usage: 9 input, 0 output, 0 cache read, 0 cache write Loading usage data…": "Settings Status Config Usage Stats Session Loading usage data…",
		"no panel at all": "no panel at all",
	} {
		if got := usageWhy(screen); got != want {
			t.Errorf("usageWhy(%q) = %q, want %q", screen, got, want)
		}
	}
}

func TestUsageNoWindow(t *testing.T) {
	tab := "Settings Status Config Usage Stats Session Total cost: $0.0000 Usage: 0 input, 0 output, 0 cache read, 0 cache write "
	for screen, want := range map[string]bool{
		tab + "Esc to cancel": true,
		tab + "Usage credits ██ 12% used Resets Dec 1 Esc to cancel":            true,
		tab + "Current session ██ 12% used Resets 7pm Esc to cancel":            false,
		tab + "Current week (all models) █ 3% used Esc to cancel":               false,
		tab + "Loading usage data…":                                             false,
		tab + "Error: Usage endpoint is rate limited until 12:11am. r to retry": false,
		tab + "Refreshing…":                                               false,
		tab + "Spend limit $50 Esc to cancel":                             false,
		"Settings Usage /usage is only available for subscription plans.": false,
		"▐▛███▜▌ Claude Code v2.1.316 /private/var/folders/3d/x/T/magpie-claude-work-501": false,
	} {
		if got := usageNoWindow(screen); got != want {
			t.Errorf("usageNoWindow(%q) = %v, want %v", screen, got, want)
		}
	}
}

// Claude Code draws its banner again before /usage's panel, and a slow
// /usage leaves it still for seconds. It is waited past, never told as the
// panel: read as one, the banner was an allowance's error (ikunbots on X,
// v0.1.2738, "/usage told no allowance: ▘▘ ▝▝ /private/var/folders/…").
func TestShimWaitsPastTheBanner(t *testing.T) {
	panel, _ := filepath.Abs(filepath.Join("testdata", "usage-2.1.316.bin"))
	out := runShim(t, []string{"FAKE_USAGE=" + panel, "FAKE_USAGE_BANNER=4500"}, append([]string{fakePath(t)}, pArgs...), []string{`raw:{"type":"command","command":"/usage"}`}, 2)
	want := "Current session: 0% used · resets 12am (Asia/Shanghai)\nCurrent week (all models): 81% used · resets Nov 4 at 6am (Asia/Shanghai)"
	if r := out[1]; r["type"] != "result" || r["is_error"] != false || r["result"] != want {
		t.Fatalf("told %v", r)
	}
}

func TestUsageDrawn(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("testdata", "usage-2.1.316.bin"))
	if err != nil {
		t.Fatal(err)
	}
	if !usageDrawn(tuidrive.ANSI.ReplaceAllString(string(b), " ")) {
		t.Fatal("2.1.316's panel isn't taken as drawn")
	}
	for screen, want := range map[string]bool{
		"▐▛███▜▌ Claude Code v2.1.316 ▘▘ ▝▝ /private/var/folders/3d/x/T/magpie-claude-work-501 ──── ❯ ────": false,
		"Settings Status Config Usage Stats Loading usage…":               false,
		"Settings Usage /usage is only available for subscription plans.": true,
	} {
		if got := usageDrawn(screen); got != want {
			t.Errorf("usageDrawn(%q) = %v, want %v", screen, got, want)
		}
	}
}

// Windows' pseudo console (Seagull fries, Claude Code 2.1.316 on Windows
// 11): /usage's panel is drawn "Loading usage data…" while Claude Code
// asks for the figures, and an answer slower than 3s had the panel's
// frame told as the figures ("❯ /usage ─── Settin s Status Config Usage
// …"), which the card read as an account with no allowance. A panel that
// failed to load ("Error: Failed to load usage data", "r to retry") was
// told the same way. The figures are waited for, a failure retried once,
// and a panel still with no figures told as an error. The first frames
// are the bytes the pseudo console passed on for a real 2.1.316 in a
// sandbox (testdata/usage-*-win-2.1.316.bin).
func TestShimWaitsForUsageFigures(t *testing.T) {
	panel, _ := filepath.Abs(filepath.Join("testdata", "usage-2.1.316.bin"))
	loading, _ := filepath.Abs(filepath.Join("testdata", "usage-loading-win-2.1.316.bin"))
	failed, _ := filepath.Abs(filepath.Join("testdata", "usage-failed-win-2.1.316.bin"))
	want := "Current session: 0% used · resets 12am (Asia/Shanghai)\nCurrent week (all models): 81% used · resets Nov 4 at 6am (Asia/Shanghai)"
	for _, c := range []struct{ name, first, then, err string }{
		{"slow", loading, "slow", ""},
		{"retried", failed, "retry", ""},
		{"failed again", failed, "retry-fails", "/usage couldn't load the plan's usage: "},
	} {
		t.Run(c.name, func(t *testing.T) {
			out := runShim(t, []string{"FAKE_USAGE=" + panel, "FAKE_USAGE_FIRST=" + c.first, "FAKE_USAGE_THEN=" + c.then},
				append([]string{fakePath(t)}, pArgs...), []string{`raw:{"type":"command","command":"/usage"}`}, 2)
			r := out[1]
			if c.err == "" {
				if r["type"] != "result" || r["is_error"] != false || r["result"] != want {
					t.Fatalf("told %v", r)
				}
				return
			}
			got, _ := r["result"].(string)
			if r["type"] != "result" || r["is_error"] != true || !strings.HasPrefix(got, c.err) || !strings.Contains(got, "Failed to load usage data") {
				t.Fatalf("told %v", r)
			}
		})
	}
}

// /usage's panel draws the figures Claude Code saved on its last read
// (cachedUsageUtilization, kept an hour) at once, "Refreshing…" under
// them, while it asks for today's, and "Showing last-known usage as of
// 20m ago (rate limited until 12:11am)" once it couldn't. Both were told
// as the account's figures, read now: the card showed the read before,
// up to an hour old (jsc9495: 92% left where Claude's usage page said
// 53%). The first frames are the bytes a real Claude Code 2.1.316 drew in
// a sandbox whose saved figures were 20 minutes old, its sign-in refused
// (testdata/usage-refreshing-2.1.316.bin, usage-last-known-2.1.316.bin).
// The refreshed panel is the earlier capture, drawn on a cleared screen.
func TestShimWaitsPastSavedUsage(t *testing.T) {
	refreshing, _ := filepath.Abs(filepath.Join("testdata", "usage-refreshing-2.1.316.bin"))
	lastKnown, _ := filepath.Abs(filepath.Join("testdata", "usage-last-known-2.1.316.bin"))
	b, err := os.ReadFile(filepath.Join("testdata", "usage-2.1.316.bin"))
	if err != nil {
		t.Fatal(err)
	}
	fresh := filepath.Join(t.TempDir(), "usage-refreshed.bin")
	if err := os.WriteFile(fresh, append([]byte("\x1b[2J\x1b[H"), b...), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Run("refreshed", func(t *testing.T) {
		out := runShim(t, []string{"FAKE_USAGE=" + fresh, "FAKE_USAGE_FIRST=" + refreshing, "FAKE_USAGE_THEN=slow"},
			append([]string{fakePath(t)}, pArgs...), []string{`raw:{"type":"command","command":"/usage"}`}, 2)
		want := "Current session: 0% used · resets 12am (Asia/Shanghai)\nCurrent week (all models): 81% used · resets Nov 4 at 6am (Asia/Shanghai)"
		if r := out[1]; r["type"] != "result" || r["is_error"] != false || r["result"] != want {
			t.Fatalf("told %v", r)
		}
	})
	// the refreshed panel's redraw stalls after the clear: the saved
	// figures drawn before it are not told (#6376)
	t.Run("refreshed after a stall", func(t *testing.T) {
		out := runShim(t, []string{"FAKE_USAGE=" + fresh, "FAKE_USAGE_FIRST=" + refreshing, "FAKE_USAGE_THEN=stalled"},
			append([]string{fakePath(t)}, pArgs...), []string{`raw:{"type":"command","command":"/usage"}`}, 2)
		want := "Current session: 0% used · resets 12am (Asia/Shanghai)\nCurrent week (all models): 81% used · resets Nov 4 at 6am (Asia/Shanghai)"
		if r := out[1]; r["type"] != "result" || r["is_error"] != false || r["result"] != want {
			t.Fatalf("told %v", r)
		}
	})
	t.Run("last known", func(t *testing.T) {
		out := runShim(t, []string{"FAKE_USAGE=" + lastKnown},
			append([]string{fakePath(t)}, pArgs...), []string{`raw:{"type":"command","command":"/usage"}`}, 2)
		r := out[1]
		want := "/usage couldn't load the plan's usage: Showing last-known usage as of 20m ago (rate limited until 12:11am)"
		if r["type"] != "result" || r["is_error"] != true || r["result"] != want {
			t.Fatalf("told %v", r)
		}
	})
}

// A command other than /usage is told as an error, and none is typed.
func TestShimRunsNoOtherCommand(t *testing.T) {
	out := runShim(t, nil, append([]string{fakePath(t)}, pArgs...), []string{`raw:{"type":"command","command":"/login"}`}, 2)
	if r := out[1]; r["type"] != "result" || r["is_error"] != true || !strings.Contains(r["result"].(string), "/login") {
		t.Fatalf("told %v", r)
	}
}

func TestUsageText(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("testdata", "usage-2.1.316.bin"))
	if err != nil {
		t.Fatal(err)
	}
	want := "Current session: 0% used · resets 12am (Asia/Shanghai)\nCurrent week (all models): 81% used · resets Nov 4 at 6am (Asia/Shanghai)"
	if got := usageText(tuidrive.ANSI.ReplaceAllString(string(b), " ")); got != want {
		t.Fatalf("usageText = %q, want %q", got, want)
	}
	for screen, want := range map[string]string{
		// a window drawn again is told as drawn last, the Sonnet week its own
		"Current session ██ 10% used Resets 7pm (Asia/Shanghai) Current session ███ 12% used Resets 7pm (Asia/Shanghai) Current week (Sonnet only) █ 4% used Resets Nov 4 at 6am (UTC)": "Current session: 12% used · resets 7pm (Asia/Shanghai)\nCurrent week (Sonnet only): 4% used · resets Nov 4 at 6am (UTC)",
		// with no reset drawn
		"Current session  0% used": "Current session: 0% used",
		"Current session ████ 100% used Resets 7pm (UTC) You are using your overages": "Current session: 100% used · resets 7pm (UTC)\nYou are currently using your overages to power your Claude Code usage.",
		// no window: told as drawn, for its words to say why
		"Settings  Usage   /usage is only available for subscription plans.": "Settings Usage /usage is only available for subscription plans.",
	} {
		if got := usageText(screen); got != want {
			t.Errorf("usageText(%q) = %q, want %q", screen, got, want)
		}
	}
}

// A long paste is waited for as long as Claude Code takes it in: a real
// 3MB one showed "[Pasted text" after 35s, where pasteWait alone would
// press Enter while the paste was still being taken in.
func TestShownWaitGrowsWithThePaste(t *testing.T) {
	if got := shownWait(100); got != pasteWait {
		t.Fatalf("a short paste: %v", got)
	}
	if got := shownWait(3 << 20); got < 40*time.Second {
		t.Fatalf("a 3MB paste waits %v", got)
	}
}

// drawn is a shim whose Claude Code drew all, the screen last cleared
// before all[from:].
func drawn(all []byte, from int) *shim {
	s := &shim{Term: tuidrive.New()}
	if from > 0 {
		s.Feed(all[:from])
		s.ClearScreen()
	}
	s.Feed(all[from:])
	return s
}

// The screen is answered while Claude Code is still starting (#8075):
// FAKE_STALL draws "Starting up…" and never a prompt, so the helper is in
// ready, where it read nothing of its input before and the look waited
// out the 45s. The rows are as drawn, and nothing is typed.
func TestShimShowsItsScreenWhileStarting(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	tmp := filepath.Join(home, "tmp")
	_ = os.Mkdir(tmp, 0o700)
	cmd := exec.Command(exe, append([]string{fakePath(t)}, pArgs...)...)
	cmd.Env = append(os.Environ(), "MAGPIE_TUI_TEST=shim", "FAKE_STALL=1", "HOME="+home, "XDG_CACHE_HOME="+filepath.Join(home, "cache"),
		"LOCALAPPDATA="+filepath.Join(home, "cache"), "TMPDIR="+tmp, "TMP="+tmp, "TEMP="+tmp, "CLAUDE_CONFIG_DIR="+filepath.Join(home, "claude"))
	stdin, _ := cmd.StdinPipe()
	stdout, _ := cmd.StdoutPipe()
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
	got := make(chan map[string]any, 16)
	go func() {
		sc := bufio.NewScanner(stdout)
		for sc.Scan() {
			var m map[string]any
			_ = json.Unmarshal(sc.Bytes(), &m)
			got <- m
		}
		close(got)
	}()
	// asked again until the fake has drawn: a first look may come before
	by := time.After(20 * time.Second)
	for i := 0; ; i++ {
		id := fmt.Sprintf("screen-%d", i)
		b, _ := json.Marshal(map[string]any{"type": "control_request", "request_id": id, "request": map[string]any{"subtype": ScreenRequest}})
		if _, err := stdin.Write(append(b, '\n')); err != nil {
			t.Fatal(err)
		}
		var m map[string]any
		select {
		case m = <-got:
		case <-by:
			t.Fatal("no answer to the look at the screen in 20s, while Claude Code starts")
		}
		if m == nil {
			t.Fatal("the helper ended")
		}
		resp, _ := m["response"].(map[string]any)
		if m["type"] != "control_response" || resp["request_id"] != id || resp["subtype"] != "success" {
			t.Fatalf("answered %v", m)
		}
		inner, _ := resp["response"].(map[string]any)
		rows, ok := inner["rows"].([]any)
		if !ok {
			t.Fatalf("no rows: %v", m)
		}
		if slices.Contains(rows, any("Starting up…")) {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
}
