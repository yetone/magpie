// Package claudetui runs Claude Code's interactive mode for magpie's Claude
// subscription bridge, as `magpie claude-tui-helper`: the bridge talks to
// it as it talks to `claude -p --input-format stream-json --output-format
// stream-json`, and it runs the real interactive Claude Code in a
// pseudo-terminal of its own. A user message is pasted into Claude Code's
// prompt and sent with Enter, as a person does; what Claude Code answers is
// read from the session's transcript, which Claude Code writes as it goes,
// and told back as stream-json; a reply as Anthropic streams it, where
// Claude Code loads the helper's tap (tap.go), and one whole message at a
// time where it doesn't.
//
// Anthropic counts a request by its entrypoint: the interactive mode's
// "cli", where -p's is "sdk-cli", and an sdk-cli request costs about
// twice as much of the plan's allowance (anthropics/claude-code#97074).
// The run is the real interactive Claude Code: nothing sets its
// entrypoint.
package claudetui

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/bridgesid"
	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/tuidrive"
	"github.com/yetone/magpie/internal/wslrun"
	"golang.org/x/text/unicode/norm"
)

// ReadyWait is how long Claude Code may take to show its prompt before
// the helper ends, saying why. The bridge's wait for the helper's answer
// to its initialize request is longer (#4504): a wait shorter than this
// one ended the helper as it waited, and the turn was answered 502 with
// no reason.
const ReadyWait = 45 * time.Second

// how long Claude Code may take to show its prompt, a pasted message to
// show in it, and a sent one to reach its transcript
var (
	readyWait = ReadyWait
	pasteWait = 10 * time.Second
	sentWait  = 3 * time.Second
	// rows of one message are written together: a message is whole once
	// none of its rows came for this long, or anything else did
	messageQuiet = 150 * time.Millisecond
)

type shim struct {
	outMu sync.Mutex
	out   io.Writer
	// held takes what is written meanwhile, nil when none (whole.go)
	held io.Writer

	// Term is Claude Code's terminal (internal/tuidrive): what it draws
	// is read from it, and what is typed written to it
	*tuidrive.Term
	sid string
	// projects is Claude Code's projects folder, where it keeps the
	// session's transcript (<projects>/<folder>/<sid>.jsonl)
	projects string

	// panel is how the screen looked last while a /usage read was going
	// (watch) and showed a window, "" once the screen is cleared; both
	// kept under the Term's lock (Locked)
	watch bool
	panel string

	// rows ticks when a user message (or one queued mid-turn) reaches the
	// transcript: a pasted message was sent
	rowsMu sync.Mutex
	rows   int
	rowsCh chan struct{}
	// said is the words of the messages that reached the transcript since
	// one was sent, to check it whole (whole.go); nil when none is
	said []heardRow
	// a turn is going: from a message's row to the turn's end
	busy bool

	// images is where a message's images are written for their paths to
	// be pasted, made with the first; images counts them
	images  string
	nimages int

	// began is when Claude Code was started, and pastes the texts pasted
	// into it as one paste (paste_cache.go)
	began    time.Time
	pastesMu sync.Mutex
	pastes   []string

	// wsl is a Claude Code in a WSL distro (WSLEnv); nil for this
	// machine's. wslr reads its transcript inside the distro, when
	// Windows can't (wslread.go)
	wsl  *WSL
	wslr *wslRead

	// tap copies the replies' streams (tap.go), nil with none; env is
	// what Claude Code is given for it
	tap *tap
	env []string

	// statusLine reads the usage Claude Code's status line tells (status.go),
	// nil with none
	statusLine *status

	// listed is the file magpie's tool server writes once Claude Code has
	// listed its tools (mcpListed), "" for a run without it
	listed string

	// doing is what Claude Code is being waited on for, as late says it
	// once its caller stops waiting (DeadlineEnv)
	doing atomic.Value
}

// Run runs Claude Code at path, args being the bridge's `claude -p` ones,
// with stream-json on standard input and output: interactive, with the
// same model, tools and settings (interactiveArgs). One that doesn't come
// up ends, saying why: it never becomes the -p run it stands for, as a -p
// request counts against the plan as another client's would, and starts
// without the interactive mode's cache.
func Run(args []string) error {
	// One P, as tuihelper's: the helper relays one Claude Code's terminal,
	// transcript and tap a read at a time, with nothing to run in
	// parallel, and on one P a core each read woke idle Ps' threads. On a
	// test Mac with 18 cores, mid-turn behind a 30fps redraw: 0.77% of a
	// core and 14-15 threads, on one P 0.40% and 10.
	runtime.GOMAXPROCS(1)
	if len(args) < 1 {
		return errors.New("usage: magpie " + Command + " <claude> [claude -p's arguments]")
	}
	path, pargs := args[0], args[1:]
	var wsl *WSL
	if v := os.Getenv(WSLEnv); v != "" {
		wsl = &WSL{}
		if err := json.Unmarshal([]byte(v), wsl); err != nil || len(wsl.Args) == 0 || wsl.Projects == "" && wsl.Distro == "" {
			return fmt.Errorf("%s: %q", WSLEnv, v)
		}
		// wsl.exe's own arguments, then Claude Code's
		pargs = append(slices.Clone(wsl.Args), pargs...)
	}
	args = interactiveArgs(pargs[len(wslArgs(wsl)):])
	s := &shim{Term: tuidrive.New(), out: os.Stdout, rowsCh: make(chan struct{}, 1), wsl: wsl, listed: mcpListed(args)}
	fail := func(why string) error {
		s.say(os.Stderr, why)
		return fmt.Errorf("Claude Code's interactive mode didn't run: %s", why)
	}
	s.watchPanel()
	s.Undrawn = s.undrawn
	resume, named := "", ""
	for i, a := range args {
		if a == "--resume" && i+1 < len(args) {
			resume = args[i+1]
		}
		if a == "--session-id" && i+1 < len(args) {
			named = args[i+1]
		}
	}
	if resume != "" {
		s.sid = resume
	} else if named != "" {
		// the bridge's own id, which the local-session readers know
		// (bridgesid)
		s.sid = named
	} else {
		s.sid = bridgesid.New()
		args = append(args, "--session-id", s.sid)
	}
	s.projects = filepath.Join(configDir(), "projects")
	if wsl != nil && wsl.Projects != "" {
		s.projects = wsl.Projects
	} else if wsl != nil {
		dir, err := appdir.MkdirTemp("", "claude-wsl-")
		if err != nil {
			return fail(err.Error())
		}
		defer os.RemoveAll(dir)
		if s.wslr, err = startWSLRead(wsl.Distro, s.sid, dir); err != nil {
			return fail(err.Error())
		}
		defer s.wslr.stop()
		s.projects = dir
	}
	// a resumed session's file has its earlier turns: only what is
	// written after the start is read
	var from int64
	if p := s.transcript(); p != "" {
		if fi, err := os.Stat(p); err == nil {
			from = fi.Size()
		}
	}
	if s.tap, s.env = newTap(s.path); s.tap != nil {
		s.tap.out, s.tap.sid = s, s.sid
	}
	defer s.tap.drop()
	// a Claude Code in WSL runs its status line there, where the helper's
	// file and magpie aren't what it names
	if s.tap != nil && wsl == nil {
		if exe, err := os.Executable(); err == nil {
			s.statusLine, args = newStatus(s.tap.dir, exe, args)
		}
	}
	defer s.statusLine.drop()
	s.began = time.Now()
	if err := s.Start(path, append(slices.Clone(wslArgs(wsl)), args...), childEnv(s.env...)); err != nil {
		s.tap.drop()
		return fail(fmt.Sprintf("Claude Code's interactive mode could not start (%v)", err))
	}
	defer s.end()
	go dropLeft()
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, tuidrive.EndSignals...)
	go func() {
		<-sigs
		s.end()
		s.tap.drop()
		os.Exit(1)
	}()
	if by, ok := tuidrive.Deadline(os.Getenv(DeadlineEnv)); ok {
		started := time.Now()
		t := time.AfterFunc(time.Until(by), func() {
			s.say(os.Stderr, s.late(time.Since(started)))
			s.end()
			s.tap.drop()
			os.Exit(1)
		})
		defer t.Stop()
	}
	// read from now on, for a look at the screen (ScreenRequest) to be
	// answered while Claude Code starts; what else comes waits for it
	in := s.reading(os.Stdin)
	s.doing.Store("showed no prompt")
	if err := s.ready(); err != nil {
		signal.Reset()
		s.Stop()
		s.tap.drop()
		return fail(err.Error())
	}
	s.emit(map[string]any{"type": "system", "subtype": "init", "session_id": s.sid})
	go s.tail(from)
	if err := s.take(in); err != nil {
		// a message Claude Code didn't take, or its end mid-turn: said
		// on the line magpie logs, as fail's are, with the screen whole
		s.say(os.Stderr, err.Error())
		return err
	}
	return nil
}

// end ends Claude Code and removes the files its messages left.
func (s *shim) end() {
	s.Stop()
	s.dropImages()
	s.dropPastes()
}

// say writes, on w (the helper's stderr), why it ends, on the lines magpie
// logs ("claude-tui: ", the gateway's lockedWriter): why first, where a
// one-off run's card reads it (oneOffErr), then the screen as it stands,
// row by row (tuidrive.Term.Rows), as why keeps only its end
// (LastScreen). The error Run returns is printed after them, last, where
// a run's tail of stderr is read (endedBefore).
func (s *shim) say(w io.Writer, why string) {
	var b strings.Builder
	b.WriteString("claude-tui: " + why + "\n")
	for _, r := range s.Rows() {
		b.WriteString("claude-tui: screen| " + r + "\n")
	}
	_, _ = io.WriteString(w, b.String())
}

// wslArgs is wsl.exe's arguments before Claude Code's, none for this
// machine's Claude Code.
func wslArgs(wsl *WSL) []string {
	if wsl == nil {
		return nil
	}
	return wsl.Args
}

// configDir is the folder Claude Code keeps its state in.
func configDir() string {
	if d := appdir.Getenv("CLAUDE_CONFIG_DIR"); d != "" {
		return d
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".claude")
}

// childEnv is the environment for Claude Code: the shim's, without what a
// Claude Code above it marks its own children with (one started from a
// Claude Code session keeps no transcript, "inherited
// CLAUDE_CODE_CHILD_SESSION marker"), in a terminal it can draw in, with
// extra (the tap's) in place of the shim's own.
func childEnv(extra ...string) []string {
	var env []string
	for _, e := range os.Environ() {
		k, _, _ := strings.Cut(e, "=")
		switch {
		case k == "CLAUDECODE", k == "CLAUDE_CODE_ENTRYPOINT", k == "CLAUDE_CODE_CHILD_SESSION",
			k == "CLAUDE_CODE_SESSION_ID", k == "CLAUDE_CODE_SESSION_ATTENDED", k == "CLAUDE_CODE_EXECPATH",
			k == "CLAUDE_PID", k == "CLAUDE_EFFORT", k == "TERM", k == "COLUMNS", k == "LINES",
			strings.HasPrefix(k, "CLAUDE_CODE_MESSAGING_"),
			strings.HasPrefix(strings.ToUpper(k), "MAGPIE_"):
			continue
		case slices.ContainsFunc(extra, func(x string) bool { return strings.HasPrefix(x, k+"=") }):
			continue
		case strings.EqualFold(k, "WSLENV") && os.Getenv(WSLEnv) != "":
			// a Claude Code in WSL is given only what WSLENV names
			continue
		}
		env = append(env, e)
	}
	if os.Getenv(WSLEnv) != "" {
		pass := os.Getenv("WSLENV") + ":TERM"
		for _, x := range extra {
			k, _, _ := strings.Cut(x, "=")
			pass += ":" + k
		}
		env = append(env, "WSLENV="+strings.Trim(pass, ":"))
	}
	return append(append(env, extra...), "TERM=xterm-256color")
}

// watchPanel keeps each look of the screen with a usage window while a
// /usage read is going (watch): a panel can be drawn only for a moment
// (Claude Code 2.1.316 draws /usage's windows, then the panel again
// without them). A look saying "Refreshing…" is of the figures Claude Code
// saved, not kept (#6376). Clearing the screen forgets them.
func (s *shim) watchPanel() {
	s.OnDraw = func(g *tuidrive.Grid) {
		if !s.watch {
			return
		}
		if t := g.Text(); usageUsed.MatchString(t) && !usageRefreshing.MatchString(t) {
			s.panel = t
		}
	}
	s.OnClear = func() { s.panel = "" }
}

// dropPanel forgets the looks of /usage's panel kept so far: they are of
// the figures Claude Code saved, drawn before it said "Refreshing…".
func (s *shim) dropPanel() {
	s.Locked(func() { s.panel = "" })
}

// looks is the screen as it is now, and the last look of it with a
// usage window since it was cleared, while watched.
func (s *shim) looks() (now, panel string) {
	s.Locked(func() { now, panel = s.NowLocked(), s.panel })
	return now, panel
}

var (
	trustNo  = lazyre.New(`❯\s*No,\s*exit`)
	trustYes = lazyre.New(`❯\s*Yes,\s*I trust`)
	// the Bypass Permissions disclaimer's Yes (#5042): the disclaimer
	// pairs the same "No, exit" with it as the trust question does
	bypassYes = lazyre.New(`❯\s*Yes,\s*I accept`)
	// how long a Yes stays drawn before Enter is pressed on it
	trustSettle = 300 * time.Millisecond
	// how long a question only the user answers stays drawn before the
	// run ends on it: nothing else drawn under it in that time
	endSettle = time.Second
)

var (
	// the option rows a question is answered on: the unselected row has
	// no ❯, so they are matched by their words
	noRow     = lazyre.New(`No,\s*exit`)
	trustRow  = lazyre.New(`Yes,\s*I trust`)
	bypassRow = lazyre.New(`Yes,\s*I accept`)
	trustAsk  = "trust this folder"
	bypassAsk = "Bypass Permissions mode"
	chromeAsk = "keep browser tools off"
	themeAsk  = "Choose the text style"
	// Claude Code's resume dialogs: the cold-resume quota confirmation
	// ("Resume this conversation?", tengu_amber_tally) and the
	// older-session summary offer ("We recommend resuming from a
	// summary.", tengu_gleaming_fair). Both are matched by their option
	// rows at the foot of the screen so a resumed history quoting them is
	// never mistaken for a live dialog.
	resumeRow      = lazyre.New(`(?:1\.|❯)\s*Resume\b`)
	newConvRow     = lazyre.New(`Start a new conversation`)
	resumeAsk      = "Resume this conversation?"
	summaryRow     = lazyre.New(`Resume from summary`)
	fullSessionRow = lazyre.New(`Resume full session as-is`)
	olderResumeAsk = "We recommend resuming from a summary."
	// the summary offer's wording from Claude Code 2.1.332 on
	summaryResumeAsk = "Resuming from a summary uses less."
	// the most a dialog draws under its option rows: its footer
	// ("Enter to confirm · Esc to cancel"). A resumed conversation that
	// talks of the dialog has its prompt box and status line there.
	dialogFoot = 160
	// the most a dialog draws under its heading: its options, and a
	// preview of the choice
	dialogBody = 1500
)

// dialog finds Claude Code's dialogs at the foot of its screen.
var dialog = tuidrive.Dialog{Foot: dialogFoot, Body: dialogBody}

// optionDialog is whether words end on a question with a "No, exit" row
// and the yes row, its words ask in reach (tuidrive.Dialog.Options).
func optionDialog(words, ask string, yes *lazyre.RE) bool {
	return dialog.Options(words, ask, noRow, yes)
}

// resumeDialog is whether words end on one of Claude Code's resume
// confirmation dialogs (cold-resume quota warning or older-session
// summary offer), both of which resume the full conversation as-is on
// Esc without starting a new conversation or compacting.
func resumeDialog(words string) bool {
	return dialog.Options(words, resumeAsk, resumeRow, newConvRow) ||
		dialog.Options(words, olderResumeAsk, summaryRow, fullSessionRow) ||
		dialog.Options(words, summaryResumeAsk, summaryRow, fullSessionRow)
}

// headingDialog is whether words end on a screen drawn under heading ask
// (an onboarding screen, the Claude in Chrome offer, sign-in).
func headingDialog(words, ask string) bool { return dialog.Heading(words, ask) }

// late is why the run ends at its caller's deadline (DeadlineEnv), d
// after it started: what Claude Code hadn't done by then, and the rows
// under its prompt (status), as messageUntaken says them, or that nothing
// was drawn. Never the screen's words (LastScreen): at a deadline the
// prompt and the transcript hold the message pasted and the answer under
// way, and this line, unlike the screen| rows say writes after it, is in
// the stderr tail the gateway puts into the 502 (#9355, after e07ea01f37).
func (s *shim) late(d time.Duration) string {
	doing, _ := s.doing.Load().(string)
	if doing == "" {
		doing = "showed no prompt"
	}
	why := fmt.Sprintf("Claude Code %s in the %s its caller waits for it", doing, d.Round(100*time.Millisecond))
	if s.Term == nil || strings.TrimSpace(s.Plain()+s.Now()) == "" {
		// nothing drawn: LastScreen says so, with the bytes read and
		// why (Undrawn), and holds no one's words
		return why + ": " + s.LastScreen()
	}
	if st := s.status(); st != "" {
		why += "; under the prompt: " + st
	}
	return why
}

var errUntrusted = errors.New(Untrusted + ", which only its user answers")

// signIn is what Claude Code's interactive mode shows where it is not
// signed in, as -p may be (CLAUDE_CODE_OAUTH_TOKEN, a container whose
// ~/.claude.json has no onboarding done): nothing the helper may answer.
var signIn = lazyre.New(`Select login method|Log in with your Claude account|claude\.ai/oauth/authorize`)

// The screens Claude Code's interactive mode shows where its onboarding
// isn't done (a config folder only -p was run in, or one signed in where
// `claude` was never run, #4817), after its text style (theme): the
// security notes, which Enter goes past as it would for a person, and,
// in a terminal it knows how to set up (TERM_PROGRAM Apple_Terminal,
// vscode, …), whether to set it up, which Esc skips: magpie's terminal is
// no one's. Once past them, Claude Code records the onboarding done
// itself (2.1.316: hasCompletedOnboarding, lastOnboardingVersion), and
// the next run shows none of them. They are matched in the screen's
// words, any space between them one: Claude Code draws some by moving the
// cursor.
var (
	firstRun      = lazyre.New(`Security notes:.*Press Enter to continue`)
	terminalSetup = lazyre.New(`terminal setup\?.*Esc to skip`)
)

// onboardTries is how often one onboarding screen is answered before the
// run ends.
const onboardTries = 3

// ready waits for Claude Code's prompt. Asked whether to trust the folder
// it runs in, it is told yes, as a person would, when TrustEnv says so,
// and so is the Bypass Permissions disclaimer, asked where the claude
// magpie spawns runs with --dangerously-skip-permissions (a wrapper's own
// flag, or the account's default mode, #5042), when BypassEnv says so;
// otherwise each is its user's to answer, and the run ends, saying so.
func (s *shim) ready() error {
	deadline := time.After(readyWait)
	answered := 0
	prompted := false
	var yesAt, downAt, endsAt time.Time
	// an onboarding screen is answered once it has stayed drawn
	// trustSettle: a key sent as it is first drawn can be lost to its
	// being drawn again, and nothing then draws it once more
	shownAt := map[string]time.Time{}
	pressed := map[string]int{}
	// the folder the trust question is about, for the reason a run that
	// ends on it gives: "showed no prompt" said nothing of the question
	// a saved account's reads waited out on (#4830, mydosu)
	folder, _ := os.Getwd()
	if folder == "" {
		folder = "the folder it runs in"
	}
	// each said as "Claude Code <asking> in <wait>" (Unanswered)
	unanswered := strings.TrimSuffix(Unanswered, " in ")
	asking := "asked whether to trust " + folder + unanswered
	bypassAsking := "asked to accept running in Bypass Permissions mode" + unanswered
	chromeAsking := "asked whether to use Claude in Chrome" + unanswered
	resumeAsking := "asked whether to resume the conversation" + unanswered
	onboard := func(screen, key string) error {
		if shownAt[screen].IsZero() {
			shownAt[screen] = time.Now()
		}
		if time.Since(shownAt[screen]) < trustSettle {
			return nil
		}
		if pressed[screen] >= onboardTries {
			return fmt.Errorf("Claude Code's interactive mode stays on its first-run screens, its onboarding not done; run Claude Code once in a terminal and go through them: %s", s.LastScreen())
		}
		pressed[screen]++
		delete(shownAt, screen)
		s.ClearScreen()
		_, _ = io.WriteString(s.Term, key)
		return nil
	}
	for {
		p := s.Seen()
		words := strings.Join(strings.Fields(p), " ")
		// what it hadn't done, by the screen as it stands: what was
		// drawn since a key is nothing until the next screen is drawn
		now, _ := s.looks()
		nowWords := strings.Join(strings.Fields(now+" "+p), " ")
		doing := "showed no prompt"
		if optionDialog(nowWords, trustAsk, trustRow) {
			doing = asking
		} else if optionDialog(nowWords, bypassAsk, bypassRow) {
			doing = bypassAsking
		} else if headingDialog(nowWords, chromeAsk) {
			doing = chromeAsking
		} else if resumeDialog(nowWords) {
			doing = resumeAsking
		}
		s.doing.Store(doing)
		if !resumeDialog(words) {
			delete(shownAt, "resume")
		}
		// the input, drawn between the screen's last two rules (prompt):
		// what was drawn before it is the conversation a resumed run
		// shows, and a reply in it that quotes one of these screens is
		// not the screen
		atPrompt := strings.HasPrefix(s.prompt(), "❯")
		// a question only its user answers ends the run once it has
		// stayed drawn endSettle: a long history reaches the helper in
		// pieces, and the dialogs' words in one at the foot of what was
		// drawn so far ended every resumed run at once (#7341)
		var ends error
		switch {
		case atPrompt:
		case optionDialog(words, trustAsk, trustRow) && os.Getenv(TrustEnv) != "1":
			ends = errUntrusted
		case optionDialog(words, bypassAsk, bypassRow) && os.Getenv(BypassEnv) != "1":
			ends = fmt.Errorf("Claude Code's interactive mode runs in Bypass Permissions mode and asks to accept it, which only its user answers: %s", s.LastScreen())
		case signIn.MatchString(p) && tuidrive.LastMatchNear(signIn, words, dialogBody):
			ends = fmt.Errorf("Claude Code's interactive mode asks to sign in: %s", s.LastScreen())
		}
		if ends == nil {
			endsAt = time.Time{}
		} else if endsAt.IsZero() {
			endsAt = time.Now()
		}
		switch {
		case atPrompt:
		case ends != nil:
			if time.Since(endsAt) >= endSettle {
				return ends
			}
		case tuidrive.LastMatchNear(firstRun, words, dialogFoot):
			if err := onboard("notes", "\r"); err != nil {
				return err
			}
		case tuidrive.LastMatchNear(terminalSetup, words, dialogFoot):
			if err := onboard("terminal", "\x1b"); err != nil {
				return err
			}
		case (optionDialog(words, trustAsk, trustRow) || optionDialog(words, bypassAsk, bypassRow)) && answered < 3:
			// the choice is the last one drawn after ❯, "No, exit" at
			// first. A key sent as the question is first drawn can be lost
			// to its being drawn again on No, so Enter goes only to a Yes
			// drawn trustSettle ago and not drawn over since.
			no, yes := tuidrive.LastAt(trustNo, p), tuidrive.LastAt(trustYes, p)
			if b := tuidrive.LastAt(bypassYes, p); b > yes {
				yes = b
			}
			switch {
			case yes > no:
				if yesAt.IsZero() {
					yesAt = time.Now()
				}
				if time.Since(yesAt) < trustSettle {
					break
				}
				answered++
				yesAt = time.Time{}
				s.ClearScreen()
				_, _ = io.WriteString(s.Term, "\r")
			case no >= 0:
				yesAt = time.Time{}
				if time.Since(downAt) >= time.Second {
					downAt = time.Now()
					_, _ = io.WriteString(s.Term, "\x1b[B")
				}
			}
		case headingDialog(words, chromeAsk):
			// Claude in Chrome found: kept off, as the bridge runs it
			// --no-chrome. Answered once the offer has stayed drawn, as
			// the onboarding is: 2.1.319 turns away a key sent just after
			// it opens and draws nothing again, and an Esc sent at once
			// left every run on it (sowhynot)
			if err := onboard("chrome", "\x1b"); err != nil {
				return fmt.Errorf("Claude Code's interactive mode asks whether to use Claude in Chrome and takes no answer; run Claude Code once in a terminal and answer it: %s", s.LastScreen())
			}
		case headingDialog(words, themeAsk):
			if err := onboard("theme", "\r"); err != nil {
				return err
			}
		case resumeDialog(words):
			// Resume confirmation on an inactive/long session: Esc
			// dismisses both the cold-resume quota warning ("Esc to
			// resume") and the older-session summary offer without
			// starting a new conversation or compacting.
			if err := onboard("resume", "\x1b"); err != nil {
				return fmt.Errorf("Claude Code's interactive mode asks whether to resume the conversation and takes no answer: %s", s.LastScreen())
			}
		case strings.Contains(p, "❯ "):
			atPrompt = true
		}
		if atPrompt {
			if !s.toolsListed() {
				// drawn before Claude Code has its MCP servers' tools: it
				// connects them as the prompt shows, and a message sent
				// now is answered without the agent's tools, which
				// magpie's tool server carries (MinhuWang on X)
				prompted = true
			} else {
				// drawn: a moment for its input to be listened to, and for
				// the tools just listed to be taken up
				time.Sleep(300 * time.Millisecond)
				return nil
			}
		}
		select {
		case <-s.Changed():
		case <-time.After(200 * time.Millisecond):
		case <-s.Exited():
			return fmt.Errorf(EndedEarly+" (%v): %s", s.Exit(), s.LastScreen())
		case <-deadline:
			if prompted {
				return fmt.Errorf("Claude Code showed its prompt, but hadn't listed the tools of magpie's tool server in %s", readyWait)
			}
			doing, _ := s.doing.Load().(string)
			return fmt.Errorf("Claude Code %s in %s: %s", doing, readyWait, s.LastScreen())
		}
	}
}

// toolsListed is whether Claude Code has listed magpie's tool server's
// tools, or the run has no such server.
func (s *shim) toolsListed() bool {
	if s.listed == "" {
		return true
	}
	_, err := os.Stat(s.listed)
	return err == nil
}

// mcpListed is the file magpie's tool server (MCPCommand) is told, in the
// --mcp-config of args, to write once Claude Code has listed its tools;
// "" when it isn't told one.
func mcpListed(args []string) string {
	for i, a := range args {
		if a != "--mcp-config" || i+1 >= len(args) {
			continue
		}
		var c struct {
			Servers map[string]struct {
				Args []string `json:"args"`
			} `json:"mcpServers"`
		}
		if json.Unmarshal([]byte(args[i+1]), &c) != nil {
			continue
		}
		for _, srv := range c.Servers {
			if len(srv.Args) == 4 && srv.Args[0] == MCPCommand {
				return srv.Args[3]
			}
		}
	}
	return ""
}

func (s *shim) emit(v any) {
	b, _ := json.Marshal(v)
	s.outMu.Lock()
	defer s.outMu.Unlock()
	if s.held != nil {
		_, _ = s.held.Write(append(b, '\n'))
		return
	}
	_, _ = s.out.Write(append(b, '\n'))
}

// input reads the bridge's stream-json: user messages, sent to Claude Code,
// and control requests, of which interactive mode takes none but initialize
// and ScreenRequest.
func (s *shim) input(r io.Reader) error { return s.take(s.reading(r)) }

// inLines are the bridge's, as reading reads them; err is why they ended,
// set once ch is closed.
type inLines struct {
	ch  chan []byte
	err error
}

// reading reads r's lines, from now on: a look at the screen is answered
// as it comes, even while a message is pasted or Claude Code starts
// (looked), and every other line is handed on in order, to take.
func (s *shim) reading(r io.Reader) *inLines {
	l := &inLines{ch: make(chan []byte, 64)}
	go func() {
		defer close(l.ch)
		sc := bufio.NewScanner(r)
		sc.Buffer(make([]byte, 64<<10), 64<<20)
		for sc.Scan() {
			if s.looked(sc.Bytes()) {
				continue
			}
			l.ch <- bytes.Clone(sc.Bytes())
		}
		l.err = sc.Err()
	}()
	return l
}

// looked answers b when it asks for the screen (ScreenRequest), with its
// rows as drawn: past what is held (tell), as it answers no message.
func (s *shim) looked(b []byte) bool {
	if !bytes.Contains(b, []byte(ScreenRequest)) {
		return false
	}
	var m struct {
		Type      string `json:"type"`
		RequestID string `json:"request_id"`
		Request   struct {
			Subtype string `json:"subtype"`
		} `json:"request"`
	}
	if json.Unmarshal(b, &m) != nil || m.Type != "control_request" || m.Request.Subtype != ScreenRequest {
		return false
	}
	rows := s.Screen()
	if rows == nil {
		rows = []string{}
	}
	s.tell(map[string]any{"type": "control_response", "response": map[string]any{
		"subtype": "success", "request_id": m.RequestID, "response": map[string]any{"rows": rows}}})
	return true
}

// take does what the bridge's lines ask, in order.
func (s *shim) take(in *inLines) error {
	for b := range in.ch {
		var m struct {
			Type      string `json:"type"`
			UUID      string `json:"uuid"`
			RequestID string `json:"request_id"`
			Request   struct {
				Subtype string `json:"subtype"`
			} `json:"request"`
			Message struct {
				Content json.RawMessage `json:"content"`
			} `json:"message"`
			Command string `json:"command"`
		}
		if json.Unmarshal(b, &m) != nil {
			continue
		}
		switch m.Type {
		case "control_request":
			resp := map[string]any{"subtype": "success", "request_id": m.RequestID, "response": map[string]any{}}
			if m.Request.Subtype != "initialize" {
				resp = map[string]any{"subtype": "error", "request_id": m.RequestID,
					"error": "Claude Code's interactive mode takes no " + m.Request.Subtype + " request"}
			}
			s.emit(map[string]any{"type": "control_response", "response": resp})
		case "command":
			if err := s.command(m.Command); err != nil {
				return err
			}
		case "user":
			s.doing.Store("hadn't answered")
			pieces, err := s.userPieces(m.Message.Content)
			if err != nil {
				s.emit(map[string]any{"type": "result", "subtype": "error_during_execution", "is_error": true, "session_id": s.sid,
					"result": Unpastable + err.Error()})
				continue
			}
			err = s.send(pieces)
			s.dropImages()
			var unpasted *imageUnpasted
			var cut *messageCut
			var untaken *messageUntaken
			if errors.As(err, &unpasted) || errors.As(err, &cut) || errors.As(err, &untaken) {
				// the prompt holds the path as words, the message didn't
				// arrive whole, or it wasn't sent: the turn is told it
				// failed, for the bridge to ask it as claude -p, and this
				// Claude Code ends with it
				s.tell(map[string]any{"type": "result", "subtype": "error_during_execution", "is_error": true, "session_id": s.sid,
					"result": Unpastable + err.Error()})
			}
			if err != nil {
				return err
			}
			if m.UUID != "" {
				s.emit(map[string]any{"type": "command_lifecycle", "command_uuid": m.UUID, "state": "queued"})
			}
		}
	}
	return in.err
}

// how long a command's panel may take to be drawn, and how long it stays
// as it is before it is taken as drawn whole
var (
	commandWait   = 20 * time.Second
	commandSettle = time.Second
)

// command runs /usage, which Claude Code answers itself, asking no model:
// it is typed, and what Claude Code shows for it is told as the result -p's
// /usage gives (usageText), its local_command named. The panel is closed
// after. It is the one command a line {"type":"command"} runs. magpie's
// own /usage reads no longer send it (#5582): the interactive Claude Code
// (2.1.316) sends a counted model request as it starts, which opened an
// idle account's five-hour window, so the gateway reads /usage through -p,
// which prints the plan's windows for a subscription's sign-in.
func (s *shim) command(name string) error {
	s.doing.Store("hadn't drawn " + name + "'s panel")
	if name != "/usage" {
		s.emit(map[string]any{"type": "result", "subtype": "error_during_execution", "is_error": true, "session_id": s.sid,
			"result": "the helper types no " + name + " in Claude Code's interactive mode"})
		return nil
	}
	for _, c := range name {
		if _, err := io.WriteString(s.Term, string(c)); err != nil {
			return err
		}
		time.Sleep(20 * time.Millisecond)
	}
	// the command menu drawn as it was typed settles, and is left out of
	// what is read
	time.Sleep(commandSettle)
	s.ClearScreen()
	if _, err := io.WriteString(s.Term, "\r"); err != nil {
		return err
	}
	s.Locked(func() { s.watch = true })
	defer s.Locked(func() { s.watch = false })
	by := time.After(commandWait)
	last, quiet, drawn, retried, refreshing := "", time.Now(), false, false, false
	var now, panel string
	for waiting := true; waiting; {
		p := s.Plain()
		now, panel = s.looks()
		if p+now != last {
			last, quiet = p+now, time.Now()
		}
		still := time.Since(quiet)
		loading, failed := usageLoading.MatchString(now), usageFailed.MatchString(now)
		// once "Refreshing…" was drawn, what was drawn before it is the
		// figures Claude Code saved: only the screen as it is now, or a
		// look of it kept since, has today's. A redraw stalled after its
		// clear had the saved ones told as today's (#6376).
		figures := panel != "" || usageUsed.MatchString(p) && !refreshing ||
			refreshing && usageUsed.MatchString(now) && !usageRefreshing.MatchString(now)
		switch {
		case usageStale.MatchString(now) && still >= commandSettle:
			// the figures drawn are the last ones Claude Code saved,
			// which it couldn't refresh: told as unknown below
			drawn = true
		case usageRefreshing.MatchString(now):
			// "Refreshing…": the figures drawn are the last ones Claude
			// Code saved (up to an hour old) while it asks for today's.
			// Taken once they stood still a second, every read told the
			// one before it, its time now (jsc9495)
			s.doing.Store("was still refreshing " + name + "'s figures")
			if !refreshing {
				refreshing = true
				s.dropPanel()
			}
		case loading:
			// the panel is drawn before its figures, which Claude Code
			// asks Anthropic for: a slow answer kept "Loading usage
			// data…" on screen past the 3s below, and the panel's
			// frame was told as the figures (Seagull fries)
			s.doing.Store("was still loading " + name + "'s figures")
			if figures && still >= 3*commandSettle {
				drawn = true
			}
		case failed && !figures && !retried && still >= commandSettle:
			// "Error: Failed to load usage data", "r to retry"
			s.doing.Store("couldn't load " + name + "'s figures")
			if _, err := io.WriteString(s.Term, "r"); err != nil {
				return err
			}
			retried, quiet = true, time.Now()
		// drawn: its windows, and the panel still a moment; or the
		// panel's words with no window (a failure, a plan with no
		// allowance) still for longer. Claude Code draws itself again
		// first (its banner, the folder, the prompt's rules), which
		// stays still while a slow /usage loads: told as the panel, its
		// banner was read as an allowance (ikunbots on X, v0.1.2738).
		// Anything else is waited for only once the panel's tabs are
		// drawn, and not loading.
		case figures && still >= commandSettle,
			(failed || usageDrawn(p) && !refreshing || usageDrawn(now)) && still >= 3*commandSettle:
			drawn = true
		}
		if drawn {
			break
		}
		select {
		case <-s.Changed():
		case <-time.After(100 * time.Millisecond):
		case <-by:
			waiting = false
		case <-s.Exited():
			return fmt.Errorf("Claude Code ended (%v): %s", s.Exit(), s.LastScreen())
		}
	}
	_, _ = io.WriteString(s.Term, "\x1b")
	p := s.Plain()
	text := usageText(panel)
	switch {
	case panel == "" && refreshing:
		text = usageText(now)
	case panel == "":
		text = usageText(p)
	}
	stale := usageStale.FindString(now)
	if stale == "" && usageRefreshing.MatchString(now) {
		stale = "still refreshing its figures after " + commandWait.String()
	}
	switch {
	case stale != "":
		// figures Claude Code saved before, not refreshed: unknown, the
		// card keeping its own last reading and that reading's time
		s.emit(map[string]any{"type": "result", "subtype": "error_during_execution", "is_error": true, "session_id": s.sid,
			"result": name + " couldn't load the plan's usage: " + stale})
		return nil
	case !usageUsed.MatchString(panel+p) && (usageLoading.MatchString(now) || usageFailed.MatchString(now)):
		// no figures, the panel still loading them or saying it
		// couldn't: unknown, not a plan with no allowance
		s.emit(map[string]any{"type": "result", "subtype": "error_during_execution", "is_error": true, "session_id": s.sid,
			"result": name + " couldn't load the plan's usage: " + usageWhy(now)})
		return nil
	case !drawn:
		s.emit(map[string]any{"type": "result", "subtype": "error_during_execution", "is_error": true, "session_id": s.sid,
			"result": fmt.Sprintf("Claude Code hadn't drawn /usage's panel in %s: %s", commandWait, s.LastScreen())})
		return nil
	case !usageWindow.MatchString(text) && (usageNoWindow(now) || usageNoWindow(panel)):
		// the panel loaded, and none of the account's windows is
		// running: Anthropic leaves a window out until the request that
		// starts it. Told as the panel, its banner was read as the
		// account's error (koohoko5924, a Claude Enterprise account with
		// a five-hour window only, idle)
		text = NoUsageWindow
	}
	s.emit(map[string]any{"type": "result", "subtype": "success", "is_error": false, "session_id": s.sid,
		"local_command": "usage", "result": text})
	return nil
}

// usageDrawn is /usage's panel drawn and loaded: the tabs of the Settings
// it opens in ("Settings  Status  Config  Usage  Stats", Claude Code
// 2.1.316), with nothing still loading.
func usageDrawn(screen string) bool {
	t := strings.Join(strings.Fields(screen), " ")
	return usagePanel.MatchString(t) && !usageLoading.MatchString(t)
}

// /usage's panel once its figures failed to load, as Claude Code 2.1.316
// says it: "Error: Failed to load usage data", and Anthropic turning the
// usage page's requests away for a while ("Error: Claude is temporarily
// limiting requests to the usage page (not your usage limit). Try again
// in a moment.", "Error: Usage endpoint is rate limited until 12:11am."),
// which were read as a panel with no window.
var usageFailed = lazyre.New(`Failed to load usage data|limiting requests to the usage page|Usage endpoint is rate limited`)

// NoUsageWindow is what the helper tells for a /usage panel that loaded
// with none of the account's windows drawn: each is left out until the
// request that starts it, so none has started.
const NoUsageWindow = "No usage window has started"

// usageWindow is one of the account's windows as usageText tells it.
var usageWindow = lazyre.New(`(?m)^Current (?:session|week)\b`)

// usageNoWindow says whether screen is /usage's panel loaded, its figures
// told, with none of the account's windows among them: the Usage tab's
// "Session" and its "Total cost:" (Claude Code 2.1.316 draws them first), nothing loading,
// refreshing or failed, no gateway's "Spend limit" in place of the plan's
// windows, and no "Current session" or "Current week" drawn. What else it
// draws is no window: the plan's credit ("Usage credits", "Claude Code and
// Cowork credit") and what used the account ("What's contributing to your
// usage?").
func usageNoWindow(screen string) bool {
	t := strings.Join(strings.Fields(screen), " ")
	at := usagePanel.FindStringIndex(t)
	if at == nil || !usageDrawn(t) {
		return false
	}
	t = t[at[0]:]
	return usageSession.MatchString(t) && !usageFailed.MatchString(t) && !usageRefreshing.MatchString(t) &&
		!usageStale.MatchString(t) && !strings.Contains(t, "Spend limit") && !usageCurrent.MatchString(t)
}

var (
	usageSession = lazyre.New(`\bSession\b|\bTotal cost:`)
	usageCurrent = lazyre.New(`\bCurrent (?:session|week)\b`)
	// the panel's "Error: …", however many rows it wraps to, up to the
	// keys it draws under it ("r to retry · Esc to cancel")
	usageError = lazyre.New(`\bError: .*?(?: r to retry\b|$)`)
)

// usagePart is the words of /usage's panel in t (its fields joined) that
// can say why it told no window: from its tabs on, not Claude Code's
// banner above them, and without the session's cost the Usage tab draws
// first ("Total cost: $0.0000 … Usage: 0 input, 0 output, 0 cache read, 0
// cache write"), whose counts ("403 lines added") read as an HTTP status.
// t whole when no tabs are drawn.
func usagePart(t string) string {
	at := usagePanel.FindStringIndex(t)
	if at == nil {
		return t
	}
	return strings.Join(strings.Fields(usageCost.ReplaceAllString(t[at[0]:], "")), " ")
}

var usageCost = lazyre.New(`\bTotal cost:.*?\bcache write\b`)

// usageWhy is why /usage's panel told no figures, as it says it: its
// "Error: …" whole, else what it drew from its tabs on, not Claude Code's
// banner above them, which said nothing of why (koohoko5924).
func usageWhy(screen string) string {
	t := usagePart(strings.Join(strings.Fields(screen), " "))
	if m := usageError.FindString(t); m != "" {
		return strings.TrimSuffix(m, " r to retry")
	}
	return t
}

// /usage's panel drawing the figures Claude Code saved on an earlier read
// (cachedUsageUtilization, up to an hour old) while it asks for today's
// ("Refreshing…"), and once it couldn't ("Showing last-known usage as of
// 20m ago (rate limited until 12:11am)", "… (could not refresh)"), as
// Claude Code 2.1.316 draws them. Figures it seeded from this session's
// own replies ("Partial usage data", "Could not refresh usage data") are
// today's, and are told.
var (
	usageRefreshing = lazyre.New(`\bRefreshing(?:…|\.\.\.)`)
	usageStale      = lazyre.New(`Showing last-known usage[^\n]*?\)|Showing last-known usage`)
)

var (
	usageName    = lazyre.New(`^(session|week(?: \([^)]*\))?)`)
	usageUsed    = lazyre.New(`([0-9.]+)%\s+used`)
	usageReset   = lazyre.New(`Resets (.*?\))`)
	usagePanel   = lazyre.New(`\bSettings\b.*\bUsage\b`)
	usageLoading = lazyre.New(`(?i)\bloading\b`)
)

// usageText is the plan's allowance as /usage's panel shows it, each
// window a bar ("Current session ███▌ 99% used", then "Resets 7pm
// (Asia/Shanghai)" below), said as -p's lines say it: "Current session:
// 99% used · resets 7pm (Asia/Shanghai)", a window drawn again told as
// drawn last. Overages are said as /usage says them. A panel with no
// window is told as drawn, for its words to say why.
func usageText(screen string) string {
	t := strings.Join(strings.Fields(screen), " ")
	var names []string
	said := map[string]string{}
	for _, chunk := range strings.Split(t, "Current ")[1:] {
		name, used := usageName.FindString(chunk), usageUsed.FindStringSubmatch(chunk)
		if name == "" || used == nil {
			continue
		}
		line := "Current " + name + ": " + used[1] + "% used"
		if r := usageReset.FindStringSubmatch(chunk[strings.Index(chunk, used[0]):]); r != nil {
			line += " · resets " + r[1]
		}
		if _, ok := said[name]; !ok {
			names = append(names, name)
		}
		said[name] = line
	}
	var lines []string
	for _, n := range names {
		lines = append(lines, said[n])
	}
	if strings.Contains(t, "using your overages") {
		lines = append(lines, "You are currently using your overages to power your Claude Code usage.")
	}
	if len(lines) == 0 {
		return usagePart(t)
	}
	return strings.Join(lines, "\n")
}

// piece is a part of a user message as it is pasted: words, or the path
// of an image file, which Claude Code's prompt takes as that image
// ("[Image #1]") when it is pasted alone.
type piece struct{ text, image string }

// imageTypes are the images Claude Code's prompt takes, by their file's
// extension.
var imageTypes = map[string]string{"image/png": ".png", "image/jpeg": ".jpg", "image/gif": ".gif", "image/webp": ".webp"}

// userPieces is a user message as it is pasted: its text blocks one after
// another, an image block written to a file of its own.
func (s *shim) userPieces(raw json.RawMessage) ([]piece, error) {
	var str string
	if json.Unmarshal(raw, &str) == nil {
		return []piece{{text: str}}, nil
	}
	var blocks []struct {
		Type   string `json:"type"`
		Text   string `json:"text"`
		Source struct {
			Type      string `json:"type"`
			MediaType string `json:"media_type"`
			Data      string `json:"data"`
		} `json:"source"`
	}
	if err := json.Unmarshal(raw, &blocks); err != nil {
		return nil, err
	}
	var out []piece
	var b strings.Builder
	for _, bl := range blocks {
		switch bl.Type {
		case "text":
			if bl.Text == "" {
				continue
			}
			if b.Len() > 0 || len(out) > 0 {
				b.WriteString("\n\n")
			}
			b.WriteString(bl.Text)
		case "image":
			path, err := s.writeImage(bl.Source.Type, bl.Source.MediaType, bl.Source.Data)
			if err != nil {
				return nil, err
			}
			if b.Len() > 0 {
				b.WriteString("\n\n")
				out = append(out, piece{text: b.String()})
				b.Reset()
			}
			out = append(out, piece{image: path})
		default:
			return nil, fmt.Errorf("a %s block", bl.Type)
		}
	}
	if b.Len() > 0 || len(out) == 0 {
		out = append(out, piece{text: b.String()})
	}
	return out, nil
}

// writeImage writes an image block's bytes to a file of its own, named
// for its type, and returns its path.
func (s *shim) writeImage(source, mediaType, data string) (string, error) {
	if source != "base64" {
		return "", fmt.Errorf("an image by %s", source)
	}
	b, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		return "", fmt.Errorf("an image's data: %w", err)
	}
	if mediaType == "" {
		mediaType = http.DetectContentType(b)
	}
	ext, ok := imageTypes[mediaType]
	if !ok {
		return "", fmt.Errorf("a %s image", mediaType)
	}
	if s.images == "" {
		if s.images, err = appdir.MkdirTemp("", imagesPrefix+strconv.Itoa(os.Getpid())+"-"); err != nil {
			return "", err
		}
	}
	s.nimages++
	path := filepath.Join(s.images, fmt.Sprintf("image-%d%s", s.nimages, ext))
	return path, os.WriteFile(path, b, 0o600)
}

// dropImages removes the images pasted: once their message is in the
// transcript, Claude Code has them, and when the helper ends.
func (s *shim) dropImages() {
	if s.images != "" {
		_ = os.RemoveAll(s.images)
		s.images = ""
	}
}

// imagesPrefix names the folders images are written to, the helper's pid
// after it. legacyImagesPrefix is the name older releases wrote, still
// swept by dropLeft.
const (
	imagesPrefix       = "claude-images-"
	legacyImagesPrefix = "magpie-claude-images-"
)

// imagesLeft is how long an image or tap folder is left before another
// helper removes it: one killed, as Windows ends a run, can't remove its
// own. A tap's files are open by then, in a run that goes on longer:
// removed, they are read and written as before.
const imagesLeft = time.Hour

// dropLeft removes the image and tap folders helpers left, made over
// imagesLeft ago.
func dropLeft() {
	var dirs []string
	for _, prefix := range []string{imagesPrefix, legacyImagesPrefix, tapPrefix, legacyTapPrefix} {
		m, _ := filepath.Glob(filepath.Join(os.TempDir(), prefix+"*"))
		dirs = append(dirs, m...)
	}
	for _, d := range dirs {
		if fi, err := os.Stat(d); err == nil && fi.IsDir() && time.Since(fi.ModTime()) > imagesLeft {
			_ = os.RemoveAll(d)
		}
	}
}

// pasteable is text as a paste can carry it: no escape that would end the
// paste early, nor other control characters, its lines ended by \n; and
// not opening with what Claude Code's prompt takes as a command (/) or a
// shell line (!), a memory (#) or a background task (&).
func pasteable(text string) string {
	text = pasteClean(text)
	// A line break before it is no hold: Claude Code trims the message it
	// is given, queued or not, and runs one opening with / as a command
	// even so (2.1.346: "\n/bug" opened its feedback dialog, and the run
	// went to -p after 45s). So it is marked as the user's words, as the
	// bridge marks them after a tool's result, whether or not a turn is
	// going, and so is one of exitWords, which would end the session. What
	// shows as nothing round it is no hold either: the message is read
	// without it, and has it after the mark.
	t := strings.TrimFunc(text, unread)
	if t != "" && strings.ContainsRune("/!#&", rune(t[0])) || slices.Contains(exitWords, asRead(t)) {
		text = userMark + strings.TrimLeft(text, " \t\n")
	}
	return text
}

// Blank reports whether Claude Code trims r from the ends of a message: what
// JavaScript's trim does, so the byte order mark too, and not U+0085.
func Blank(r rune) bool { return r == 0xfeff || r != 0x85 && unicode.IsSpace(r) }

// Unshown is whether r may be taken out of a message before it is read, or
// be left in, or part two words. That is every character but the ones seen
// by themselves (letters, digits, punctuation and symbols), and those of
// these that show as nothing or as a blank: which of them a Claude Code
// takes out is its own to change.
func Unshown(r rune) bool {
	switch {
	case r < 0x7f:
		return r < ' ' && r != '\t' && r != '\n' && r != '\r'
	case unicode.In(r, unicode.Z):
		return false // a space, which Blank has
	case !unicode.In(r, unicode.L, unicode.N, unicode.P, unicode.S):
		return true
	}
	switch r {
	case '\u2800', '\ufffc', '\ufffd', '\U00013441', '\U00013442', '\U0001d159':
		return true // blanks, and what stands for something not there
	}
	return unicode.In(r, unicode.Other_Default_Ignorable_Code_Point, unicode.Variation_Selector)
}

// unread is whether a message that begins or ends with r may be read as one
// without it.
func unread(r rune) bool { return Blank(r) || Unshown(r) }

// pasteClean is text without an escape that would end a paste early, nor
// other control characters (C0, DEL and C1) or bidi marks, its lines
// ended by \n (U+2028 and U+2029 too, which Claude Code would remove).
func pasteClean(text string) string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\r', r == 0x2028, r == 0x2029:
			return '\n'
		case r == '\n', r == '\t':
			return r
		case r < 0x20, 0x7f <= r && r <= 0x9f, bidiMark(r):
			return -1
		}
		return r
	}, text)
}

// bidiMark is a bidi mark or control: U+061C, U+200E, U+200F, U+202A to
// U+202E, U+2066 to U+2069. Claude Code 2.1.332 removes these on Enter and
// holds the message for review instead of sending it.
func bidiMark(r rune) bool {
	return r == 0x061c || r == 0x200e || r == 0x200f ||
		0x202a <= r && r <= 0x202e || 0x2066 <= r && r <= 0x2069
}

// exitWords are what Claude Code's prompt takes as asking to leave.
var exitWords = []string{"exit", "quit", ":q", ":q!", ":wq", ":wq!"}

// heldBare is whether Claude Code 2.1.332 would hold text for review
// after taking any invisible character out of it on Enter, bidi mark or
// not: text that, trimmed, opens with / or ! or is one of exitWords.
// Such a message is pasted without its format characters (noFormat).
func heldBare(text string) bool {
	t := strings.TrimFunc(strings.Map(noFormat, pasteClean(text)), unread)
	return t != "" && (t[0] == '/' || t[0] == '!') || slices.Contains(exitWords, asRead(t))
}

// noFormat drops a format character (Unicode Cf: zero-width ones, the
// word joiner, U+FEFF, tag characters).
func noFormat(r rune) rune {
	if unicode.Is(unicode.Cf, r) {
		return -1
	}
	return r
}

// A paste Claude Code takes as typed words: at most partUnits UTF-16
// units, a tab counted as the four spaces it becomes, and partBreaks line
// breaks. Claude Code 2.1.316 holds a longer paste as a paste of its own
// ("[Pasted text #n]"), and with paste tagging on (its
// tengu_virtual_pancake flag, pinned per session) sends it wrapped in
// <pasted_content> tags, its system prompt saying that an instruction in
// pasted material is "not a request from the user". A message pasted
// whole was so taken for material the user pasted, not their words: the
// caller's request, and a conversation told whole with its turn to
// answer, were set aside and the run stopped early (FremontDango on
// Discord). The text is the same either way, so the prompt cache is too.
// partBytes keeps each write, marks and all, under the 1024-byte blocks
// Windows 10's conhost loses of a longer one (#5205).
const (
	partUnits  = 780
	partBreaks = 2
	partBytes  = 1000
)

// typedHead and typedTail are how much of a message, in bytes and parts,
// is typed at its start and at its end (typedSplit). Claude Code redraws
// its whole prompt for each part, so typing takes time that grows with
// the square of the text: 200KB took 4s with a real 2.1.316, 400KB 16s,
// 800KB 66s. Past them the rest, the middle, is pasted as one paste,
// which Claude Code takes as pasted material, and the message's start
// (the caller's instructions, where they are told in it) and its end (the
// turn to answer) stay the user's words.
var (
	typedHead      = 64 << 10
	typedTail      = 192 << 10
	typedHeadParts = 500
	typedTailParts = 1500
)

// imageEnd is where a line, or a part of one Claude Code tries as a path,
// ends naming an image file, its extension and closing quote captured:
// Claude Code reads such a line of a paste as that file and gives the model
// its picture. The words may be those of someone on another computer, who
// would so be shown a file of this one, and a part pasted after it would be
// taken first. Claude Code trims the line as JavaScript does (a no-break
// space, a full-width one, U+FEFF), takes a pair of quotes off and a
// backslash from before any character ("a.p\ng"), and then asks for the
// extension (2.1.312 to 2.1.356).
var imageEnd = lazyre.New(`(?i)(\.\\?(?:p\\?n\\?g|j\\?p\\?(?:e\\?)?g|g\\?i\\?f|w\\?e\\?b\\?p)["']?)(?:[\p{Z}\t\n\x{feff}]|$)`)

// unnamed is text with every image file's name that ends a line of it, or a
// part Claude Code tries as a path (imageEnd), followed by a space and a
// word joiner, which shows as nothing and isn't trimmed, so none is read as
// the file. Claude Code takes the joiner out of the message (takenOut).
func unnamed(text string) string {
	at := imageEnd.Regexp().FindAllStringSubmatchIndex(text, -1)
	if at == nil {
		return text
	}
	var b strings.Builder
	b.Grow(len(text) + len(at)*len(joiner))
	done := 0
	for _, m := range at {
		if strings.HasPrefix(text[m[3]:], joiner) {
			continue // done already (typeText's old console)
		}
		b.WriteString(text[done:m[3]])
		b.WriteString(joiner)
		done = m[3]
	}
	b.WriteString(text[done:])
	return b.String()
}

const joiner = " \u2060"

// partEnd is where p, words to be pasted as one part, must end earlier for
// Claude Code to take them as words: after the dot of an image file's name
// that ends it (a long name with more letters after it, cut there), and
// before the "I" or "O" of a "[I" or "[O" that ends it. Those are what a
// terminal sends as its window gains or loses the focus: Claude Code takes
// them off a paste's end, and a paste with nothing else in it as one of the
// clipboard's picture, which it adds to the message on macOS and in WSL.
func partEnd(p string) int {
	if strings.HasSuffix(p, "[I") || strings.HasSuffix(p, "[O") {
		return len(p) - 1
	}
	if m := imageEnd.Regexp().FindAllStringSubmatchIndex(p, -1); m != nil && m[len(m)-1][1] == len(p) {
		return m[len(m)-1][0] + 1
	}
	return len(p)
}

// parts is text cut into the parts Claude Code takes as typed words, in
// order: each within partUnits, partBytes and partBreaks, cut after a line
// break, else after a space, else between characters, and never with a
// line that ends naming an image file (imageEnd) or an end Claude Code
// takes for something else than words (partEnd).
func parts(text string) []string {
	cuts := map[int]bool{}
	for _, m := range imageEnd.Regexp().FindAllStringIndex(text, -1) {
		cuts[m[0]+1] = true
	}
	var out []string
	start := 0
	for start < len(text) {
		units, size, breaks := 0, 0, 0
		line, space := -1, -1
		end := len(text)
		for i := start; i < len(text); {
			if i > start && cuts[i] {
				end = i
				break
			}
			r, n := utf8.DecodeRuneInString(text[i:])
			u := utf16Len(r)
			if r == '\t' {
				u = 4
			}
			if r == '\n' && breaks == partBreaks {
				end = i
				break
			}
			if units+u > partUnits || size+n > partBytes {
				switch {
				case line > start:
					end = line
				case space > start:
					end = space
				default:
					end = charEnd(text, start, i)
				}
				break
			}
			units, size = units+u, size+n
			i += n
			switch r {
			case '\n':
				breaks++
				line = i
			case ' ', '\t':
				space = i
			}
		}
		end = start + partEnd(text[start:end])
		out = append(out, text[start:end])
		start = end
	}
	return out
}

// utf16Len is how many UTF-16 units r is, as a JavaScript string counts
// it.
func utf16Len(r rune) int {
	if r >= 0x10000 {
		return 2
	}
	return 1
}

// charEnd is where to cut text between start and i, in the middle of a
// word: before i, stepped back past marks that join what follows to what
// comes before (combining marks, joiners, variation selectors), so a
// character drawn as one isn't cut in two while it can be helped.
func charEnd(text string, start, i int) int {
	end := i
	for end > start {
		r, _ := utf8.DecodeRuneInString(text[end:])
		p, n := utf8.DecodeLastRuneInString(text[:end])
		if !unicode.In(r, unicode.Mn, unicode.Me, unicode.Cf) && !unicode.In(p, unicode.Cf) {
			return end
		}
		end -= n
	}
	return i
}

// typedSplit is a message's parts as they are written: the head and the
// tail typed, part by part, and the middle between them as one paste, ""
// for a message within typedHead and typedTail. No line of the middle
// names an image file either (unnamed).
func typedSplit(ps []string) (head []string, middle string, tail []string) {
	h, n := 0, 0
	for h < len(ps) && h < typedHeadParts && n+len(ps[h]) <= typedHead {
		n += len(ps[h])
		h++
	}
	t, n := len(ps), 0
	for t > h && len(ps)-t < typedTailParts && n+len(ps[t-1]) <= typedTail {
		t--
		n += len(ps[t])
	}
	if t == h {
		return ps, "", nil
	}
	return ps[:h], unnamed(strings.Join(ps[h:t], "")), ps[t:]
}

// typeText pastes text into Claude Code's prompt as the words it takes
// as typed (parts), each part a bracketed paste of its own, and a middle
// past typedHead and typedTail as one paste (typedSplit), and waits for
// the prompt to show its end as shown does. A middle is waited for before
// the tail, as any paste Claude Code may take in late. after is as for
// shown.
func (s *shim) typeText(text string, after int) (int, error) {
	if tuidrive.OldConsole() {
		// it may drop a paste's marks, and Claude Code then takes a read
		// of over 800 characters as a paste, wherever that cuts the text
		text = unnamed(text)
	}
	head, middle, tail := typedSplit(parts(text))
	write := func(ps []string) error {
		for i, p := range ps {
			if i == len(ps)-1 {
				s.ClearScreen()
			}
			if _, err := io.WriteString(s.Term, "\x1b[200~"+p+"\x1b[201~"); err != nil {
				return err
			}
		}
		return nil
	}
	if err := write(head); err != nil {
		return 0, err
	}
	if middle == "" {
		return s.shown(text, after, typedWait(len(text)))
	}
	s.ClearScreen()
	s.keepPaste(middle)
	if _, err := io.WriteString(s.Term, "\x1b[200~"+middle+"\x1b[201~"); err != nil {
		return 0, err
	}
	// the head's typing, then the paste's
	headText := strings.Join(head, "")
	after, err := s.shown(middle, after, typedWait(len(headText))+shownWait(len(middle))-pasteWait)
	if err != nil {
		return 0, err
	}
	if err := write(tail); err != nil {
		return 0, err
	}
	rest := strings.Join(tail, "")
	return s.shown(rest, after, typedWait(len(rest)))
}

// typedWait is how long n bytes typed part by part (typeText) may take to
// show: pasteWait and a second for every 16KB. A real 2.1.316 showed
// 200KB in 4s, which this gives 22s.
func typedWait(n int) time.Duration {
	return pasteWait + time.Duration(n/(16<<10))*time.Second
}

// send pastes a message's pieces into Claude Code's prompt, words typed
// in parts (typeText), each piece once the prompt shows the one before,
// and presses Enter, again while the message
// hasn't reached the transcript: an Enter that lands while the paste is
// still being taken in is part of it. A piece is taken in a moment after
// it is pasted where Claude Code reads a file for it, an image's path
// (words never name one: parts, unnamed). Claude Code takes any paste
// ending as the end of pasting, so a piece pasted meanwhile that is taken
// first lets Enter send the message without the words, and they show in
// the prompt after it (2.1.318).
func (s *shim) send(pieces []piece) error {
	s.rowsMu.Lock()
	before := s.rows
	s.said = []heardRow{} // kept from now on (heard), till send returns
	s.rowsMu.Unlock()
	defer s.heardAll()
	// a row counted (sawRow) while send failed before its check is let out
	defer s.letHeld()
	var pasted strings.Builder // the words pasted, to check them whole
	images := 0
	marker := 0
	bare := false
	for i, p := range pieces {
		var err error
		if p.image != "" {
			images++
			if marker, err = s.pasteImage(s.path(p.image), marker); err != nil {
				return err
			}
			continue
		}
		if i == 0 {
			bare = heldBare(p.text)
		}
		if bare {
			p.text = strings.Map(noFormat, p.text)
		}
		if i == 0 {
			p.text = pasteable(p.text)
		} else {
			p.text = pasteClean(p.text)
		}
		// nothing, or nothing once Claude Code took out of it what it
		// takes out: it has nothing to send then, and no Enter sends it
		if i == 0 && len(pieces) == 1 && strings.TrimFunc(p.text, func(r rune) bool { return unicode.IsSpace(r) || takenOut(r) }) == "" {
			p.text = "."
		}
		pasted.WriteString(p.text)
		pasted.WriteByte('\n')
		if marker, err = s.typeText(p.text, marker); err != nil {
			return err
		}
	}
	time.Sleep(150 * time.Millisecond)
	tries, start := sentTries(pasted.Len()), time.Now()
	for try := 0; try < tries; try++ {
		if _, err := io.WriteString(s.Term, "\r"); err != nil {
			return err
		}
		by := time.After(sentWait)
		for {
			s.rowsMu.Lock()
			sent := s.rows > before
			s.rowsMu.Unlock()
			if sent {
				return s.checkWhole(pasted.String(), images)
			}
			select {
			case <-s.rowsCh:
				continue
			case <-by:
			case <-s.Exited():
				return &messageUntaken{size: pasted.Len(), enters: try + 1, waited: time.Since(start), ended: true, exit: s.Exit()}
			}
			break
		}
	}
	return &messageUntaken{size: pasted.Len(), enters: tries, waited: time.Since(start), status: s.status()}
}

// sentTries is how many Enters send presses, sentWait apart, before a
// message of n bytes is taken as not sent: 15 (45s) and one more for
// every 24KB, a second for every 8KB. An Enter that lands while Claude
// Code still takes a paste in is part of it, and a long one is taken in
// slowly: four Enters, 12s whatever the size, ran out on a 256KB
// whole-conversation paste Claude Code took in 26-30s on Windows, and on
// a 7-line one on a slow ARM64 box (#6126). The reporter measured this
// window let 256KB and 1MB pastes reach the transcript (7-104s); a short
// turn still ends on its first row.
func sentTries(n int) int {
	return 15 + n/(24<<10)
}

// messageUntaken is a message Claude Code's prompt didn't send: no row of
// it reached the transcript in the enters send pressed over waited, or
// Claude Code ended (exit) while it was pasted or sent. The turn is asked
// again as claude -p (Unpastable), which is sent it whole. It says what
// happened, never what the screen shows: the prompt there holds the
// message's own words, which reached the Routing page's error as the
// end of a 502 (alien_jambob on X, a diff's lines).
type messageUntaken struct {
	size   int // the bytes pasted
	image  bool
	enters int
	waited time.Duration
	ended  bool
	exit   error
	status string // the screen's rows under the prompt (status)
}

func (e *messageUntaken) Error() string {
	size := fmt.Sprintf("%d KB", (e.size+1023)/1024)
	if e.ended {
		what := "a " + size + " message"
		if e.image {
			what = "an image"
		}
		return fmt.Sprintf("Claude Code ended (%v) while %s was pasted into its prompt", e.exit, what)
	}
	why := fmt.Sprintf("Claude Code did not take the message: %s pasted, Enter pressed %d times over %s, and no row of it reached the transcript",
		size, e.enters, e.waited.Round(time.Second))
	if e.status != "" {
		why += "; under the prompt: " + e.status
	}
	return why
}

// status is the rows the screen shows under the prompt's box (prompt),
// their words one space apart: Claude Code's mode, effort and hints,
// never the prompt's own words. "" with no box drawn.
func (s *shim) status() string {
	rows := strings.Split(s.Now(), "\n")
	for i := len(rows) - 1; i >= 0; i-- {
		if promptRule.MatchString(rows[i]) {
			return strings.Join(strings.Fields(strings.Join(rows[i+1:], " ")), " ")
		}
	}
	return ""
}

// imageShown is Claude Code's mark of an image it took, as a screen may
// show it wrapped (wrapped).
var imageShown = lazyre.New(wrapped("[Image #") + markDigits + `\n?\]`)

// markDigits is a mark's number (markNumber), a row's end anywhere in it.
const markDigits = `\n?(\d(?:\n?\d)*)`

// markNumber is the number markDigits matched.
func markNumber(m string) int {
	n, _ := strconv.Atoi(strings.ReplaceAll(m, "\n", ""))
	return n
}

// promptRule is a row of the rules Claude Code draws over and under its
// prompt.
var promptRule = lazyre.New(`^\s*─{20,}\s*$`)

// prompt is the prompt as the screen shows it (screenText): the rows
// between the screen's last two rules, a line break between two, "" with
// no such rows. A prompt grown past a row is drawn again only where it
// changed, the cells already right skipped by a move of the cursor: what
// was drawn since a paste (plain) held "3" of the "[Image #33]" it took,
// and "[Pasted t xt #16" of a paste taken before (#5654, Claude Code
// 2.1.319). Its words wrap where the row ends, so words and a mark can
// start on one row and end on the next (wrapped).
func (s *shim) prompt() string {
	rows := strings.Split(s.Now(), "\n")
	end := -1
	for i := len(rows) - 1; i >= 0; i-- {
		if !promptRule.MatchString(rows[i]) {
			continue
		}
		if end < 0 {
			end = i
			continue
		}
		return screenText(strings.Join(rows[i+1:end], "\n"))
	}
	return ""
}

// screenText is text a screen shows with each run of white space made
// one: a line break where the run holds one, a row's end ("\r" too: what
// is drawn goes back to a row's start with it), and a space where it
// doesn't. A row's end and a space are kept apart: words with no space
// for a row's width wrap in the middle (Chinese, Japanese and Korean
// written without spaces, a mark's "[Ima" and "ge #1]"), so a row's end
// says nothing of a space there, while a space inside a row is one
// (#11113).
func screenText(text string) string {
	var b strings.Builder
	b.Grow(len(text))
	white, row := false, false
	for i, r := range text {
		if unicode.IsSpace(r) {
			if !white {
				white, row = true, false
			}
			row = row || r == '\n' || r == '\r'
			continue
		}
		if white && b.Len() > 0 {
			if row {
				b.WriteByte('\n')
			} else {
				b.WriteByte(' ')
			}
		}
		white = false
		_, n := utf8.DecodeRuneInString(text[i:])
		b.WriteString(text[i : i+n])
	}
	return b.String()
}

// wrapped is the pattern of a mark's words as a screen shows them
// (screenText): a row may end between any two of their characters, and a
// space of theirs is a space or a row's end, as a row ending on one
// doesn't draw it.
func wrapped(words string) string {
	var b strings.Builder
	space := true
	for _, r := range words {
		if unicode.IsSpace(r) {
			b.WriteString(`[ \n]`)
			space = true
			continue
		}
		if !space {
			b.WriteString(`\n?`)
		}
		b.WriteString(regexp.QuoteMeta(string(r)))
		space = false
	}
	return b.String()
}

// wordsAt is where words (a space between two) end when text
// (screenText's) shows them from i, -1 where it doesn't: as wrapped
// matches, a row's end in text may come between any two of their
// characters, and stands for a space of theirs.
func wordsAt(text string, i int, words string) int {
	for j := 0; j < len(words); {
		if i >= len(text) {
			return -1
		}
		switch {
		case words[j] == ' ' && (text[i] == ' ' || text[i] == '\n'):
			i, j = i+1, j+1
		case text[i] == '\n' && words[j] != ' ':
			i++
		default:
			r, n := utf8.DecodeRuneInString(words[j:])
			t, m := utf8.DecodeRuneInString(text[i:])
			if r != t || n != m {
				return -1
			}
			i, j = i+m, j+n
		}
	}
	return i
}

// wordsIn says whether text (screenText's) shows words (wordsAt), ending
// it when end is set. No words are nowhere.
func wordsIn(text, words string, end bool) bool {
	if words == "" {
		return false
	}
	first, size := utf8.DecodeRuneInString(words)
	for at := 0; at < len(text); {
		k := strings.IndexRune(text[at:], first)
		if k < 0 {
			return false
		}
		if e := wordsAt(text, at+k, words); e >= 0 && (!end || e == len(text)) {
			return true
		}
		at += k + size
	}
	return false
}

// lastMark is the number of the mark re matches at the end of the prompt
// as the screen shows it (prompt), 0 with none: the paste taken last, as
// a paste goes where the prompt's words end.
func lastMark(re *lazyre.RE, prompt string) int {
	m := re.FindAllStringSubmatchIndex(prompt, -1)
	if len(m) == 0 || m[len(m)-1][1] != len(prompt) {
		return 0
	}
	return markNumber(prompt[m[len(m)-1][2]:m[len(m)-1][3]])
}

// textLast is Claude Code's whole mark of a long paste, as a screen may
// show it wrapped (wrapped).
var textLast = lazyre.New(wrapped("[Pasted text #") + markDigits + `[ \n]\+\n?\d(?:\n?\d)*[ \n]` + wrapped("lines]"))

// path is where Claude Code reads a file of the helper's at path: one in
// WSL under the distro's mount of the drive.
func (s *shim) path(path string) string {
	if s.wsl == nil {
		return path
	}
	return wslrun.Tool{Mount: s.wsl.Mount}.Linux(path)
}

// pasteImage pastes an image file's path, and waits for the prompt to show
// it taken as an image: one numbered past after, the message's paste
// before it (Claude Code numbers images and long pasted text alike), drawn
// since the paste or ending the prompt as the screen shows it (prompt). It
// returns the number shown.
func (s *shim) pasteImage(path string, after int) (int, error) {
	s.ClearScreen()
	if _, err := io.WriteString(s.Term, imagePaste(path, imagePad)); err != nil {
		return 0, err
	}
	by := time.After(pasteWait)
	for {
		if n := s.imageTaken(after); n > 0 {
			return n, nil
		}
		select {
		case <-s.Changed():
		case <-time.After(100 * time.Millisecond):
		case <-by:
			return 0, &imageUnpasted{s.LastScreen()}
		case <-s.Exited():
			return 0, &messageUntaken{image: true, ended: true, exit: s.Exit()}
		}
	}
}

// imagePad is how long an image's pasted path is made with spaces after
// it, sent with no bracketed-paste marks: 0 brackets it. Claude Code takes
// one read of over 800 characters as a paste with or without the marks
// (2.1.281 and 2.1.316), and a path with spaces after it as the image
// alone. On Windows Claude Code reads its console as VT input
// (ENABLE_VIRTUAL_TERMINAL_INPUT, mode 0x208), and Windows 10's conhost
// (10.0.19041) drops the marks on the way in, leaving the path as words
// (ok123now on X, Windows 10 LTSC 21H2; #5061, #5205), so there it is sent
// padded. The same conhost loses 1024-byte blocks of a longer write
// (#5205), so the padded path stays under that.
var imagePad = imagePadOS

// imagePaste is what is written to paste an image's path: bracketed, or
// with spaces after it up to pad characters, one at least.
func imagePaste(path string, pad int) string {
	if pad == 0 {
		return "\x1b[200~" + path + "\x1b[201~"
	}
	return path + strings.Repeat(" ", max(1, pad-utf8.RuneCountInString(path)))
}

// Unpastable begins the error a turn ends in when its message can't be
// pasted into the interactive mode: a block it doesn't take, or an image
// whose path Claude Code didn't take as an image (imageUnpasted). The
// bridge asks such a turn again as claude -p, which is sent the image
// itself (ok123now on X: a 64x64 PNG on Windows 10 LTSC 21H2 was answered
// 502, and the client asked again and again).
const Unpastable = "this message can't be pasted into Claude Code's interactive mode: "

// imageUnpasted is an image's path pasted that the prompt never showed
// taken as an image within pasteWait: left as words, as a console whose
// pasting Claude Code can't tell from typing leaves it.
type imageUnpasted struct{ screen string }

// ImageNotTaken begins imageUnpasted's words: what the bridge keeps, for
// the machine's next turns with images to run as claude -p.
const ImageNotTaken = "Claude Code did not take an image pasted as its path"

func (e *imageUnpasted) Error() string {
	return ImageNotTaken + ": " + e.screen
}

// imageTaken is the number of the image the prompt shows taken, numbered
// past after: drawn since the paste, or ending the prompt as the screen
// shows it (prompt). 0 while it shows none.
func (s *shim) imageTaken(after int) int {
	for _, m := range imageShown.FindAllStringSubmatch(screenText(s.Plain()), -1) {
		if n := markNumber(m[1]); n > after {
			return n
		}
	}
	if n := lastMark(imageShown, s.prompt()); n > after {
		return n
	}
	return 0
}

// shownWait is how long a paste of n bytes may take to show: Claude Code
// takes a long one in at about 100KB a second (a real 3MB paste showed
// "[Pasted text" after 35s), so pasteWait and a second for every 64KB.
func shownWait(n int) time.Duration {
	return pasteWait + time.Duration(n/(64<<10))*time.Second
}

// textShown is the start of Claude Code's mark of a long paste, as a
// screen may show it wrapped (wrapped).
var textShown = lazyre.New(wrapped("[Pasted text #") + markDigits)

// shown waits for the prompt to show pasted text: its last words, or
// Claude Code's "[Pasted text #<n>" for a long one, numbered past after,
// the message's paste before it: the prompt drawn again shows those
// before. They are looked for in what was drawn since the paste, and at
// the end of the prompt as the screen shows it (prompt). It returns the
// number shown, or after where the words show as themselves. Text ""
// waits for nothing, nor do words with nothing to see in them. Words the
// prompt may draw otherwise than they were written (seenTail) are looked
// for as they are seen too: a letter written as two characters is drawn as
// one, and looked for as two it held each message for all of wait.
func (s *shim) shown(text string, after int, wait time.Duration) (int, error) {
	if text == "" {
		return after, nil
	}
	tail := strings.TrimSpace(text)
	if i := strings.LastIndexByte(tail, '\n'); i >= 0 {
		tail = strings.TrimSpace(tail[i+1:])
	}
	if r := []rune(tail); len(r) > 16 {
		tail = string(r[len(r)-16:])
	}
	seen, asWritten := seenTail(text, tail)
	shownBy := time.After(wait)
	for {
		if n, ok := s.textTaken(tail, after); ok {
			return n, nil
		}
		if !asWritten && s.seenTaken(seen) {
			return after, nil
		}
		select {
		case <-s.Changed():
		case <-time.After(100 * time.Millisecond):
		case <-shownBy:
			return after, nil
		case <-s.Exited():
			return 0, &messageUntaken{size: len(text), ended: true, exit: s.Exit()}
		}
	}
}

// textTaken says whether the prompt shows pasted words taken: a "[Pasted
// text #<n>" numbered past after, or the words' last, tail, drawn since
// the paste or ending the prompt as the screen shows it (prompt), a row's
// end anywhere in them (wordsIn). It is the number shown, or after where
// the words show as themselves.
func (s *shim) textTaken(tail string, after int) (int, bool) {
	p := screenText(s.Plain())
	for _, m := range textShown.FindAllStringSubmatch(p, -1) {
		if n := markNumber(m[1]); n > after {
			return n, true
		}
	}
	words := strings.Join(strings.Fields(tail), " ")
	if wordsIn(p, words, false) {
		return after, true
	}
	on := s.prompt()
	if n := lastMark(textLast, on); n > after {
		return n, true
	}
	if wordsIn(on, words, true) {
		return after, true
	}
	return 0, false
}

// seenTail is the last words of text as they are seen (seenForm), 16
// letters at most. asWritten is whether tail, shown's, can only be drawn as
// it is written: seen isn't worked out then.
func seenTail(text, tail string) (seen string, asWritten bool) {
	if !strings.ContainsFunc(tail, Unshown) && norm.NFC.IsNormalString(tail) && norm.NFC.PropertiesString(tail).BoundaryBefore() {
		return "", true
	}
	// composed before its end is trimmed: an accent ending it is a letter's
	if most := 4 << 10; len(text) > most {
		text = strings.TrimRightFunc(text, unicode.IsSpace)
		text = strings.ToValidUTF8(text[max(0, len(text)-most):], "")
	}
	text = strings.TrimRightFunc(composed(text), unread)
	r := []rune(seenForm(text[strings.LastIndexByte(text, '\n')+1:]))
	return string(r[max(0, len(r)-16):]), false
}

// seenForm is what is seen of text whichever way it was written, for
// looking for it on a screen: asRead without white space, which a row's end
// can take the place of.
func seenForm(text string) string {
	return strings.Map(func(r rune) rune {
		if unread(r) || unicode.IsSpace(r) {
			return -1
		}
		return r
	}, composed(text))
}

// asRead is text as Claude Code may read it once it has composed it and
// left out what shows as nothing: its letters composed, and nothing that is
// Unshown. Only for judging and comparing: what Claude Code is given is the
// text as written.
func asRead(text string) string {
	return strings.Map(func(r rune) rune {
		if Unshown(r) {
			return -1
		}
		return r
	}, composed(text))
}

// composed is text without the characters that show as nothing, its letters
// composed: é is one letter however it was typed (NFC). They are left out
// first, as one between a letter and its accent keeps the two apart. Two
// characters that only look alike stay two (NFKC would make them one).
func composed(text string) string {
	return norm.NFC.String(strings.Map(func(r rune) rune {
		if r >= utf8.RuneSelf && unicode.In(r, unicode.Cf, unicode.Other_Default_Ignorable_Code_Point, unicode.Variation_Selector) {
			return -1
		}
		return r
	}, text))
}

// seenTaken is whether the prompt shows words seen as seen (seenTail),
// drawn since the paste or ending the prompt, as textTaken looks for them.
func (s *shim) seenTaken(seen string) bool {
	return strings.Contains(seenForm(s.Plain()), seen) || strings.HasSuffix(seenForm(s.prompt()), seen)
}

// transcript is the session's transcript, "" before Claude Code writes it.
func (s *shim) transcript() string {
	m, _ := filepath.Glob(filepath.Join(s.projects, "*", s.sid+".jsonl"))
	if len(m) == 0 {
		return ""
	}
	return m[0]
}

// userMark is what the bridge marks the user's words with after a tool's
// result (renderParts).
const userMark = "[user message]\n"

// sawRow counts a message's row. While one sent is checked (said isn't
// nil), what comes after the row is held from here, on the transcript's
// own reader: the reply is read right after its message's row, and held
// only once send saw the count, a reply got out before its message was
// checked whole (#6887).
func (s *shim) sawRow() {
	s.rowsMu.Lock()
	s.rows++
	s.busy = true
	checking := s.said != nil
	s.rowsMu.Unlock()
	if checking {
		s.hold()
	}
	select {
	case s.rowsCh <- struct{}{}:
	default:
	}
}

// tail reads the transcript from offset from on, as Claude Code writes it,
// and tells the bridge what it says.
func (s *shim) tail(from int64) {
	var path string
	for path == "" {
		if path = s.transcript(); path == "" {
			select {
			case <-s.Exited():
				return
			case <-time.After(100 * time.Millisecond):
			}
		}
	}
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	if _, err := f.Seek(from, io.SeekStart); err != nil {
		return
	}
	t := newTranslator(s)
	t.tap = s.tap
	rd := bufio.NewReaderSize(f, 1<<20)
	var part []byte
	for {
		line, err := rd.ReadBytes('\n')
		if len(line) > 0 {
			part = append(part, line...)
			if part[len(part)-1] == '\n' {
				t.row(part)
				part = nil
			}
			continue
		}
		if err != nil && err != io.EOF {
			return
		}
		t.quiet()
		s.tap.read()
		if s.tap == nil || !s.tap.on {
			// a tapped reply's stream tells its usage
			s.statusLine.read(s)
		}
		wait := 50 * time.Millisecond
		if s.tap != nil && s.tap.going(false) {
			wait = tapPoll
		}
		select {
		case <-s.Exited():
			// what it wrote last
			s.wslr.settle()
			if line, _ := rd.ReadBytes('\n'); len(line) > 0 {
				t.row(append(part, line...))
			}
			t.flush()
			s.tap.settle()
			return
		case <-time.After(wait):
		}
	}
}

func (s *shim) turnOver() {
	s.rowsMu.Lock()
	s.busy = false
	s.rowsMu.Unlock()
}

// interactiveArgs are `claude -p` arguments made the interactive mode's:
// the same model, tools, MCP servers, settings, effort, system prompt and
// session, without what only -p takes; its permission prompts kept, and
// magpie's MCP tools (and the web search -p was given) allowed without
// one, where -p skipped them all.
func interactiveArgs(pargs []string) []string {
	var out []string
	allowed := []string{"mcp__" + MCPServer}
	for i := 0; i < len(pargs); i++ {
		a := pargs[i]
		switch a {
		case "-p", "--print", "--verbose", "--include-partial-messages", "--dangerously-skip-permissions",
			"--no-session-persistence", "--replay-user-messages":
			continue
		case "--output-format", "--input-format", "--thinking-display", "--json-schema", "--permission-mode":
			i++
			continue
		case "--tools":
			if i+1 < len(pargs) {
				for _, t := range strings.FieldsFunc(pargs[i+1], func(r rune) bool { return r == ',' || r == ' ' }) {
					allowed = append(allowed, t)
				}
			}
		}
		out = append(out, a)
	}
	return append(out, "--permission-mode", "default", "--allowedTools", strings.Join(allowed, ","), "--no-chrome")
}
