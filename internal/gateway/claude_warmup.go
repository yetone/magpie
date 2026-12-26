package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/claudetui"
	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/netproxy"
	"github.com/yetone/magpie/internal/proc"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/redact"
	"golang.org/x/text/unicode/norm"
)

// claudeProxy is the proxy a Claude Code run on an account's behalf goes
// through: the one ctx names (the account's own, or its subscription's),
// else the subscription's.
func claudeProxy(ctx context.Context) string {
	if c := netproxy.Choice(ctx); c != "" {
		return c
	}
	return provider.ProxyOf("claude")
}

// warmClaude sends a Claude account one "hi" through Claude Code, as the
// bridge runs it (claudeCLIArgs): none of its tools, settings or MCP
// servers, nothing kept on disk, at Haiku, the least an account's window
// is started by. configDir is a saved account's config directory, "" for
// the one Claude Code is signed in to.
func warmClaude(ctx context.Context, configDir string) error {
	return askClaude(ctx, configDir, "haiku")
}

// askClaude has Claude Code answer one "hi" at model, as warmClaude does;
// it is how a Claude account's model test runs (provider.ProbeClaudeVia),
// so the test asks Anthropic as Claude Code does, through Claude Code.
// A model Anthropic serves to newer Claude Codes only is asked on one, as a
// turn is (claude_newer.go).
func askClaude(ctx context.Context, configDir, model string) error {
	for redo := ""; ; redo = newerCode {
		binary, err := claudeCLI{path: newerClaudeFor(newerAsk{account: configDir, model: model})}, error(nil)
		if binary.path == "" {
			binary, err = claudeToRun()
		}
		if err != nil {
			return err
		}
		err = askClaudeOn(ctx, binary, configDir, model)
		var refused *askedTooOld
		if !errors.As(err, &refused) {
			return err
		}
		version := ""
		if binary.wsl == nil {
			version = claudeCodeVersion(binary.path)
		}
		again, _, said := refused.old.answer(ctx, newerAsk{account: configDir, model: model}, binary, version, refused.said, redo, false)
		if !again {
			return errors.New("Claude Code: " + said)
		}
	}
}

// askedTooOld is askClaudeOn's error for a refusal as made by too old a
// Claude Code.
type askedTooOld struct {
	old  *claudeTooOld
	said string
}

func (e *askedTooOld) Error() string { return "Claude Code: " + e.said }

// failed is the error of a run whose result is one.
func (r *claudeRun) failed() error {
	if old := claudeTooOldIn(r.APIErrorStatus, r.APIErrorCode, r.Result); old != nil && !old.guard {
		return &askedTooOld{old, clip(r.Result)}
	}
	return errors.New("Claude Code: " + clip(r.Result))
}

// askClaudeOn is askClaude's one try, on the Claude Code binary.
func askClaudeOn(ctx context.Context, binary claudeCLI, configDir, model string) error {
	if claudeTUIOn() {
		return askClaudeTUI(ctx, binary, configDir, model)
	}
	tmp, err := appdir.MkdirTemp("", bridgeTempPrefix)
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	cmd := binary.command(ctx, claudeWarmArgs(model)...)
	cmd.Dir = tmp
	cmd.Stdin = strings.NewReader("hi")
	env, err := binary.proxied(ctx, cleanClaudeEnv(os.Environ()))
	if err != nil {
		return err
	}
	cmd.Env = binary.env(env, configDir)
	var out, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &stderr
	runErr := runClaudeTree(ctx, cmd, "a Claude Code test on "+model)
	if res, ok := claudeResult(out.Bytes()); ok && res.IsError {
		return res.failed()
	}
	if runErr != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = strings.TrimSpace(out.String())
		}
		if msg == "" {
			return runErr
		}
		return errors.New("Claude Code: " + clip(msg))
	}
	return nil
}

// askClaudeTUI is askClaude with the interactive mode on (claudeTUIOn),
// whose model requests are never -p: the "hi" is said in it,
// through its helper as the bridge runs it, and the run ends at its
// result.
func askClaudeTUI(ctx context.Context, binary claudeCLI, configDir, model string) error {
	if _, why := claudeMachineWhy(binary); why != "" {
		return claudeTUIErr(why)
	}
	work, done, err := oneOffDir()
	if err != nil {
		return err
	}
	defer done()
	trustWork(binary, configDir, work)
	cmd, err := binary.tuiCommand(ctx, claudeTUIWarmArgs(model)...)
	if err != nil {
		return err
	}
	cmd.Dir = work
	env, err := binary.proxied(ctx, cleanClaudeEnv(os.Environ()))
	if err != nil {
		return err
	}
	// the folder is magpie's own: asked whether to trust it, say yes
	env = append(env, claudetui.TrustEnv+"=1")
	env = append(env, claudeBypassEnv(true, configDir)...)
	env = append(env, helperDeadline(ctx)...)
	cmd.Env = binary.tuiEnv(binary.env(binary.asRoot(env), configDir), configDir)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	b, _ := json.Marshal(map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": []any{map[string]any{"type": "text", "text": "hi"}}}})
	go func() { _, _ = stdin.Write(append(b, '\n')) }()
	// the run ends once it has its result, its input closed
	out := &resultLines{done: func() { _ = stdin.Close() }}
	var stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = out, &stderr
	runErr := runClaudeTree(ctx, cmd, "a Claude Code test on "+model)
	dropOneOff(binary, configDir, work, out.sid)
	if out.res != nil {
		if out.res.IsError {
			return out.res.failed()
		}
		if out.limits != nil {
			// a warm-up's run: what it said of the account's windows
			// says whether the "hi" started them (provider.ClaudeWarmTold)
			claudeWarmTold(ctx, claudeLimits(out.limits), claudeResets(out.limits))
		}
		return nil
	}
	err = oneOffErr(ctx, stderr.String(), runErr)
	logOneOff("a test on "+model, configDir, stderr.String(), err)
	return err
}

// resultLines reads the helper's stream-json for its first result, and
// calls done once it has it.
type resultLines struct {
	buf  []byte
	res  *claudeRun
	done func()
	// sid is the session the helper said it runs (its init's session_id)
	sid string
	// limits is the rate_limit_info of the last rate_limit_event before
	// the result: the account's windows as Anthropic answered the run
	limits json.RawMessage
}

func (w *resultLines) Write(p []byte) (int, error) {
	if w.res != nil {
		return len(p), nil
	}
	w.buf = append(w.buf, p...)
	for w.res == nil {
		i := bytes.IndexByte(w.buf, '\n')
		if i < 0 {
			break
		}
		var r claudeRun
		if json.Unmarshal(w.buf[:i], &r) == nil {
			if r.SessionID != "" {
				w.sid = r.SessionID
			}
			if r.Type == "rate_limit_event" && len(r.RateLimitInfo) > 0 {
				w.limits = r.RateLimitInfo
			}
			if r.Type == "result" {
				w.res = &r
				w.done()
			}
		}
		w.buf = w.buf[i+1:]
	}
	return len(p), nil
}

func init() {
	provider.ProbeClaudeVia(askClaude)
	// Warm up now sends what the scheduled warm-up sends
	provider.WarmClaudeVia(warmClaude)
	provider.UsageClaudeVia(claudeUsage)
}

// claudeUsage is what Claude Code's /usage prints for the account in
// configDir (empty for its own), run as askClaude runs it, with nothing of
// the user's settings and nothing kept. It always runs as -p, the
// interactive mode on or off (#5582): an interactive Claude Code (2.1.316)
// sends a model request as it starts, before anything is typed
// (probeQuotaStatus: haiku, max_tokens 1, "quota"), unless
// CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC is set, which also keeps
// /usage from loading. That request is counted, so on an account with no
// five-hour window open it started one: magpie's reads, at its start and
// as a window ended, opened the user's window with warm-up off. -p skips
// that request (it is sent only when interactive) and its /usage asks
// only the usage endpoint, and prints the plan's windows for a Claude
// subscription's sign-in (one with the user:profile scope; a setup-token
// account has none, and provider never reads one).
func claudeUsage(ctx context.Context, configDir string) (string, error) {
	binary, err := claudeBinary()
	if err != nil {
		return "", err
	}
	tmp, err := appdir.MkdirTemp("", bridgeTempPrefix)
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)
	cmd := binary.command(ctx, claudeUsageArgs()...)
	cmd.Dir = tmp
	cmd.Stdin = strings.NewReader("")
	env, err := binary.proxied(ctx, claudeUsageEnv())
	if err != nil {
		return "", err
	}
	cmd.Env = binary.env(env, configDir)
	if binary.wsl == nil {
		cmd.Env = usageApart(cmd.Env, filepath.Join(tmp, "config"))
	}
	var out, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &stderr
	runErr := runClaudeTree(ctx, cmd, "a Claude Code /usage read")
	var full *claudeFull
	if errors.As(runErr, &full) {
		return "", runErr
	}
	if res, ok := claudeResult(out.Bytes()); ok {
		if res.IsError {
			return "", errors.New("Claude Code: " + clip(res.Result))
		}
		return res.Result + claudeExtraUsage(out.Bytes(), res.Result), nil
	}
	msg := strings.TrimSpace(stderr.String())
	if msg == "" {
		msg = strings.TrimSpace(out.String())
	}
	if msg == "" && runErr != nil {
		return "", runErr
	}
	return "", errors.New("Claude Code: " + clip(msg))
}

// usageApart is env for a /usage read of the account Claude Code is
// signed in to by default (no CLAUDE_CONFIG_DIR or
// CLAUDE_SECURESTORAGE_CONFIG_DIR in env), run with dir, empty, as its
// config directory and its sign-in still read where it is kept (an empty
// CLAUDE_SECURESTORAGE_CONFIG_DIR is the default ~/.claude, under the same
// keychain item). Claude Code 2.1.332's -p /usage also draws "What's
// contributing to your usage?" by reading, whole, every session
// transcript under the config directory's projects/ written in the last
// seven days, with no cache: ~30s of CPU and 360MB on a test Mac with 48GB
// of them, every 5 to 15 minutes while Claude Code is used. magpie reads
// only the windows above it (parseClaudeUsage, which that section once
// misread, #4995), and those are the same read apart: the plan's windows
// and usage_report come from the usage endpoint, with the same token. A
// saved account's folder (inClaudeDir) and a directory the user set are
// left as they are: magpie's own keep no transcripts, and Claude Code's
// keychain item for one the user named is keyed by how it resolves it.
func usageApart(env []string, dir string) []string {
	for _, e := range env {
		if k, _, _ := strings.Cut(e, "="); k == "CLAUDE_CONFIG_DIR" || k == "CLAUDE_SECURESTORAGE_CONFIG_DIR" {
			return env
		}
	}
	if os.Mkdir(dir, 0o700) != nil {
		return env
	}
	return append(slices.Clip(env), "CLAUDE_CONFIG_DIR="+dir, "CLAUDE_SECURESTORAGE_CONFIG_DIR=")
}

// claudeExtraUsage is what the gateway adds under -p /usage's text from
// the usage_report Claude Code's verbose json carries (Claude Code's own
// read of Anthropic's usage endpoint, so magpie asks Anthropic nothing):
//
//   - the month's extra usage (usage credits), which the text has no
//     figure for (provider.ClaudeExtraLine);
//   - the server's usage rows (limits[]), as /usage's own lines, when the
//     text drew none: the text draws the session and week from the
//     endpoint's five_hour and seven_day, and an account whose meters come
//     only as rows (a Claude Enterprise seat, @andy_chen1997 on X) read as
//     "temporarily unavailable" while the report held its 5 hours;
//   - provider.ClaudeNoLimitsLine when the server reported no meters at
//     all (limits: [], Claude Code's "the server reported no meters"): a
//     plan without 5-hour or weekly limits, never a passing failure. A
//     null limits or rate_limits says nothing: a server that predates the
//     rows, or a fetch that failed.
func claudeExtraUsage(out []byte, text string) string {
	var all []struct {
		Report *struct {
			Limits *struct {
				// as written: a row of another shape costs its rows,
				// never the extra usage beside them
				Rows  json.RawMessage `json:"limits"`
				Extra *struct {
					On       bool     `json:"is_enabled"`
					Limit    *float64 `json:"monthly_limit"`
					Used     *float64 `json:"used_credits"`
					Currency string   `json:"currency"`
				} `json:"extra_usage"`
			} `json:"rate_limits"`
		} `json:"usage_report"`
	}
	if json.Unmarshal(out, &all) != nil {
		return ""
	}
	for _, m := range all {
		if m.Report == nil || m.Report.Limits == nil {
			continue
		}
		var add strings.Builder
		var rows []claudeLimitRow
		if json.Unmarshal(m.Report.Limits.Rows, &rows) == nil && rows != nil && !claudeTextHasWindow(text) {
			for _, row := range rows {
				if line := row.line(); line != "" {
					add.WriteString("\n" + line)
				}
			}
			if len(rows) == 0 {
				add.WriteString("\n" + provider.ClaudeNoLimitsLine)
			}
		}
		if x := m.Report.Limits.Extra; x != nil && x.On && x.Limit != nil && *x.Limit > 0 {
			used := 0.0
			if x.Used != nil {
				used = *x.Used
			}
			add.WriteString("\n" + provider.ClaudeExtraLine(used, *x.Limit, x.Currency))
		}
		return add.String()
	}
	return ""
}

// claudeLimitRow is one of the usage endpoint's limits[] rows as Claude
// Code's usage_report carries them (2.1.328's schema): kind is the
// server's meter ("session", "weekly_all", "weekly_scoped"), percent is
// 0-100 and resets_at ISO 8601.
type claudeLimitRow struct {
	Kind     string   `json:"kind"`
	Percent  *float64 `json:"percent"`
	ResetsAt *string  `json:"resets_at"`
	Scope    *struct {
		Model *struct {
			Name string `json:"display_name"`
		} `json:"model"`
	} `json:"scope"`
}

// line is the row as /usage's text would say it, "" for a row it draws
// none for: a meter of no known kind, one with no reading, or one scoped
// to a surface rather than a model (Claude Code's text leaves those out
// too).
func (r claudeLimitRow) line() string {
	if r.Percent == nil {
		return ""
	}
	var head string
	switch r.Kind {
	case "session":
		head = "Current session"
	case "weekly_all":
		head = "Current week (all models)"
	case "weekly_scoped":
		if r.Scope == nil || r.Scope.Model == nil || strings.TrimSpace(r.Scope.Model.Name) == "" || strings.ContainsAny(r.Scope.Model.Name, "()") {
			return ""
		}
		head = "Current week (" + strings.TrimSpace(r.Scope.Model.Name) + ")"
	default:
		return ""
	}
	line := head + ": " + strconv.FormatFloat(*r.Percent, 'f', -1, 64) + "% used"
	if r.ResetsAt != nil && *r.ResetsAt != "" {
		line += " · resets " + *r.ResetsAt
	}
	return line
}

// claudeTextHasWindow says /usage's text drew a window of its own.
func claudeTextHasWindow(text string) bool {
	for _, line := range strings.Split(text, "\n") {
		if l := strings.TrimSpace(line); strings.HasPrefix(l, "Current session:") || strings.HasPrefix(l, "Current week") {
			return true
		}
	}
	return false
}

// claudeUsageEnv is the environment a /usage read runs Claude Code in:
// CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC makes /usage skip its request
// and show only a reading another run left in the last hour, so it stays
// only when the user set it.
func claudeUsageEnv() []string {
	env := cleanClaudeEnv(os.Environ())
	if os.Getenv("CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC") == "" {
		env = slices.DeleteFunc(env, func(e string) bool {
			return strings.HasPrefix(e, "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=")
		})
	}
	return append(env, "DISABLE_TELEMETRY=1", "DISABLE_ERROR_REPORTING=1", "DISABLE_AUTOUPDATER=1")
}

// oneOffDir is the folder a one-off interactive run (a test, a warm-up)
// works in: magpie's own, the one the bridge's runs work in
// (claudeWorkDir). Claude Code asks whether to trust a folder once for
// each of its state files, and keeps the answer there: a folder of each
// run's own was asked again every time, and left one more trusted
// project in the state file each time (#4830, mydosu: 67 of them). done
// removes a folder of the run's own, made only when magpie's can't be
// used.
func oneOffDir() (dir string, done func(), err error) {
	if dir, err := claudeWorkDir(); err == nil {
		return dir, func() {}, nil
	}
	tmp, err := appdir.MkdirTemp("", bridgeTempPrefix)
	if err != nil {
		return "", nil, err
	}
	return tmp, func() { _ = os.RemoveAll(tmp) }, nil
}

// trustWork records, in a saved account's config directory (configDir,
// "" for the account Claude Code is signed in to, whose ~/.claude.json
// magpie never writes), that Claude Code may work in magpie's own folder
// work, before a run there: asked whether to trust it, a run of that
// account waited out its caller's time on the question (#4830, mydosu).
// A folder of the run's own (oneOffDir's fallback) is not recorded, so
// entries don't pile up.
func trustWork(binary claudeCLI, configDir, work string) {
	if configDir == "" {
		return
	}
	if filepath.Clean(work) != filepath.Join(os.TempDir(), claudeWorkName()) {
		return
	}
	if err := provider.ClaudeTrustFolder(configDir, claudeTrustKeys(binary, work)...); err != nil {
		log.Printf("claude: magpie's work folder not recorded as trusted for %s: %v", configDir, err)
	}
}

// trustCaller records, in a saved account's config directory (configDir,
// "" for the account Claude Code is signed in to, whose ~/.claude.json
// magpie never writes), that Claude Code may work in the caller's folder
// work, before a run there. The shim answers the trust question yes in a
// saved account all the same (claudetui.TrustEnv), and Claude Code then
// records just this, so the entry is the one the answer leaves: recorded
// first, the run isn't asked at all. @ahz2ygnhjmIJ0E0 (X, Claude Code
// 2.1.329) had folders their own ~/.claude.json trusts, while the saved
// accounts' files had them only here and there; each run of an account
// that didn't was asked, and a question the shim didn't read (2.1.329's
// "Quick safety check") waited out 45s on every account in turn.
func trustCaller(binary claudeCLI, configDir, work string) {
	if configDir == "" || work == "" {
		return
	}
	if err := provider.ClaudeTrustFolder(configDir, claudeTrustKeys(binary, work)...); err != nil {
		log.Printf("claude: the caller's folder not recorded as trusted for %s: %v", configDir, err)
	}
}

// trustGOOS is the system claudeTrustKeys keys for; a var for tests.
var trustGOOS = runtime.GOOS

// claudeTrustKeys are the projects keys Claude Code looks a trusted folder
// up by when it runs in work (2.1.316, its trust check): the folder's path
// in NFC, on Windows with forward slashes ("C:/Users/<me>/AppData/Local/
// Temp/magpie-claude-work"), and the path its links lead to, which is the
// one a Mac's getcwd says (/private/var/… for /var/…). One in WSL runs in
// the distro's mount of it.
func claudeTrustKeys(binary claudeCLI, work string) []string {
	if binary.wsl != nil {
		return []string{binary.file(work)}
	}
	var keys []string
	for _, w := range []string{work, evalSymlinks(work)} {
		if k := claudeTrustKey(w); !slices.Contains(keys, k) {
			keys = append(keys, k)
		}
	}
	return keys
}

// claudeTrustKey is the projects key Claude Code (2.1.316) gives folder
// dir: its path in NFC, on Windows with forward slashes.
func claudeTrustKey(dir string) string {
	k := norm.NFC.String(filepath.Clean(dir))
	if trustGOOS == "windows" {
		k = strings.ReplaceAll(k, `\`, "/")
	}
	return k
}

// dropOneOff removes the session a one-off interactive run left in
// magpie's folder, by its id (sid, "" when it told none): a test's "hi"
// keeps its transcript there. A folder of the run's own goes whole.
func dropOneOff(binary claudeCLI, configDir, work, sid string) {
	if binary.wsl != nil || sid == "" {
		return
	}
	removeSession(claudeSessions(configDir, work), sid)
}

// oneOffMargin is how long before its caller's deadline a one-off
// interactive run's helper ends on its own (claudetui.DeadlineEnv), for
// what it says to be read before the run is killed.
const oneOffMargin = 3 * time.Second

// helperDeadline tells the helper when ctx ends, oneOffMargin early (a
// quarter of what is left, when that is less), nothing when it doesn't.
func helperDeadline(ctx context.Context) []string {
	dl, ok := ctx.Deadline()
	if !ok {
		return nil
	}
	margin := min(oneOffMargin, time.Until(dl)/4)
	return []string{claudetui.DeadlineEnv + "=" + strconv.FormatInt(dl.Add(-margin).UnixMilli(), 10)}
}

// oneOffErr is why a one-off interactive run ended with no result: what
// its helper said, else that its caller stopped waiting, never only the
// exit status its kill left (on Windows "exit status 1", #4830).
func oneOffErr(ctx context.Context, stderr string, runErr error) error {
	if msg := strings.TrimSpace(stderr); msg != "" {
		return errors.New("Claude Code: " + clip(msg))
	}
	if ctx.Err() != nil {
		return fmt.Errorf("Claude Code's interactive mode said nothing before magpie stopped waiting for it (%v)", ctx.Err())
	}
	if runErr != nil {
		return runErr
	}
	return errors.New("Claude Code ended with no answer")
}

// logOneOff writes to app.log why a one-off interactive run (what) of
// the account in configDir failed (err): the reason the helper gave on
// stderr and the end of Claude Code's last screen, which err, the card's
// text, clips to its first 300 bytes. mydosu (#4830) found nothing in
// app.log to say why every read of a saved account failed. Secrets and
// the user's folders are taken out (logSafe).
func logOneOff(what, configDir, stderr string, err error) {
	if err == nil {
		return
	}
	why := strings.TrimSpace(stderr)
	if why == "" {
		why = err.Error()
	}
	who := "the account Claude Code is signed in to"
	if configDir != "" {
		who = "saved account " + filepath.Base(configDir)
	}
	log.Printf("claude: %s of %s failed: %s", what, who, logSafe(why))
}

// homePath is a user's home folder in a path, on Windows, a Mac or
// Linux, with either slash: what follows it is kept, the user's name not.
var homePath = lazyre.New(`(?i)(?:\b[a-z]:)?[\\/]+(?:users|home)[\\/]+[^\\/\s"'│:]+`)

// logSafe is s for app.log: secrets out (redact.Scrub), this user's home
// folder and any other home folder in it written ~, its spaces
// collapsed, and only its start and end kept when it is long.
func logSafe(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	s = homeSafe(s)
	s = redact.Scrub(s)
	const head, tail = 300, 500
	if len(s) > head+tail {
		i := head
		for i > 0 && !utf8.RuneStart(s[i]) {
			i--
		}
		s = s[:i] + " " + clipTail(s, tail)
	}
	return s
}

// runClaudeTree runs a one-off Claude Code (a test, a /usage) and ends,
// with it, whatever it started: its context ending kills only the
// process magpie started, and on Windows that is cmd.exe running npm's
// claude.cmd, whose node went on running with nobody waiting for it
// (#1894). In a tree, a job on Windows and a session elsewhere, what is
// left once the head is gone is ended with it, and on Windows when magpie
// exits mid-run.
func runClaudeTree(ctx context.Context, cmd *exec.Cmd, what string) error {
	room, err := claudeRoom.take(ctx, what)
	if err != nil {
		return err
	}
	defer room(false)
	t, err := proc.StartTree(cmd)
	if err != nil {
		return err
	}
	return t.Wait()
}

// claudeRun is the result Claude Code prints for a -p run with
// --output-format json.
type claudeRun struct {
	Type    string `json:"type"`
	IsError bool   `json:"is_error"`
	Result  string `json:"result"`
	// a refusal's status, and Anthropic's own code for it when it has one
	APIErrorStatus int    `json:"api_error_status"`
	APIErrorCode   string `json:"api_error_code"`
	// SessionID is the session the run said it is (stream-json's lines)
	SessionID string `json:"session_id"`
	// RateLimitInfo is a rate_limit_event line's allowance
	RateLimitInfo json.RawMessage `json:"rate_limit_info"`
}

// claudeWarmTold is where askClaudeTUI tells what its run's
// rate_limit_event said: the warm-up the run is for, if it is for one.
var claudeWarmTold = provider.ClaudeWarmTold

// claudeResets is when each window a rate_limit_event's info names
// renews, by Claude Code's kind (five_hour), in Unix seconds: each of its
// unifiedWindows, and the one it is about (rateLimitType), which -p's
// event (Claude Code 2.1.3xx) tells as "allowed" with its resetsAt and no
// share used, so claudeLimits has nothing of it. A window Anthropic gives
// a reset is one that runs.
func claudeResets(raw json.RawMessage) map[string]int64 {
	var info struct {
		RateLimitType  string `json:"rateLimitType"`
		ResetsAt       int64  `json:"resetsAt"`
		UnifiedWindows map[string]struct {
			ResetsAt int64 `json:"resetsAt"`
		} `json:"unifiedWindows"`
	}
	if json.Unmarshal(raw, &info) != nil {
		return nil
	}
	out := map[string]int64{}
	for kind, w := range info.UnifiedWindows {
		if w.ResetsAt > 0 {
			out[kind] = w.ResetsAt
		}
	}
	if info.RateLimitType != "" && info.ResetsAt > 0 {
		if _, ok := out[info.RateLimitType]; !ok {
			out[info.RateLimitType] = info.ResetsAt
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// claudeResult reads the result from what claude -p --output-format json
// printed: one object, or, when the user turned on Claude Code's verbose
// output (its own config, which --setting-sources leaves on), an array of
// every message, the result last.
func claudeResult(b []byte) (claudeRun, bool) {
	var res claudeRun
	if json.Unmarshal(b, &res) == nil {
		return res, true
	}
	var all []claudeRun
	if json.Unmarshal(b, &all) != nil {
		return claudeRun{}, false
	}
	for i := len(all) - 1; i >= 0; i-- {
		if all[i].Type == "result" {
			return all[i], true
		}
	}
	return claudeRun{}, false
}

// disableDeepLinkSettings keeps every spawned Claude Code from registering
// the claude-cli:// OS URL handler (#4928): --setting-sources "" keeps the
// user's own disableDeepLinkRegistration from loading, and a headless run
// has no use for the handler. --settings is not one of the sources
// --setting-sources controls, so this applies however the user's settings
// read.
var disableDeepLinkSettings = withAnthropicModels(`{"disableDeepLinkRegistration":"disable"}`)

// claudeModelEnv are the variables Claude Code picks a model by: the main
// one, each tier's (what its alias, haiku in the warm-up, resolves to) and
// what /model says of it, the small fast model, the subagents' and the auto
// mode classifier's. Where magpie wires Claude Code to itself they hold
// magpie's routing names (claude/claude-haiku-5-5, group/opus-5-5[1m]),
// while a run on an account goes to Anthropic, which knows none of them.
// One in magpie's environment, or in ~/.claude.json's env, which Claude
// Code reads whatever --setting-sources says (2.1.327), sent the warm-up's
// haiku as claude/claude-haiku-5-5: Anthropic answered "There's an issue
// with the selected model" and the 5-hour window never opened
// (@ahz2ygnhjmIJ0E0 on X).
var claudeModelEnv = func() []string {
	out := []string{"ANTHROPIC_MODEL", "ANTHROPIC_DEFAULT_MODEL", "ANTHROPIC_SMALL_FAST_MODEL",
		"CLAUDE_CODE_SUBAGENT_MODEL", "CLAUDE_CODE_AUTO_MODE_MODEL"}
	for _, tier := range []string{"OPUS", "SONNET", "HAIKU", "FABLE"} {
		for _, s := range []string{"", "_NAME", "_DESCRIPTION", "_SUPPORTED_CAPABILITIES"} {
			out = append(out, "ANTHROPIC_DEFAULT_"+tier+"_MODEL"+s)
		}
	}
	return out
}()

// withAnthropicModels is the --settings JSON object settings with each of
// claudeModelEnv set empty in its env: --settings outranks both the
// environment and ~/.claude.json, and an empty one is Claude Code's own
// default, so an alias is Anthropic's model and an id stays as given.
func withAnthropicModels(settings string) string {
	var m map[string]any
	if err := json.Unmarshal([]byte(settings), &m); err != nil {
		panic(err)
	}
	env := map[string]string{}
	for _, k := range claudeModelEnv {
		env[k] = ""
	}
	m["env"] = env
	b, err := json.Marshal(m)
	if err != nil {
		panic(err)
	}
	return string(b)
}

// claudeRunSettings is a run's settings: no deep link, and the thinking
// shown as a summary. -p has --thinking-display, but the interactive mode
// (interactiveArgs drops that flag) shows none unless showThinkingSummaries
// is on, so a client saw no thinking at all (DIYgod on X, #5379). It costs
// no quota. The "ultracode" keyword is off: with it on, the interactive mode
// adds a line to a user's message that has the word, and the message here is
// the caller's.
var claudeRunSettings = withAnthropicModels(`{"disableDeepLinkRegistration":"disable","showThinkingSummaries":true,"workflowKeywordTriggerEnabled":false}`)

// claudeFastRunSettings are claudeRunSettings for a run in Claude Code's
// fast mode: its fastMode setting, which -p takes from --settings as the
// interactive mode does (code.claude.com/docs/en/fast-mode). Claude Code
// then sends its model requests with speed "fast" and the
// fast-mode-2026-02-01 beta itself, on the models it has fast mode on
// (2.1.355: Opus 5, Opus 5.5 and Fable 5.2).
var claudeFastRunSettings = withAnthropicModels(`{"disableDeepLinkRegistration":"disable","showThinkingSummaries":true,"workflowKeywordTriggerEnabled":false,"fastMode":true}`)

func claudeUsageArgs() []string {
	return []string{"-p", "/usage", "--output-format", "json",
		// verbose: the array of every message, whose usage_report holds
		// the extra usage (claudeExtraUsage); claudeResult reads it
		"--verbose",
		"--tools", "", "--strict-mcp-config", "--setting-sources", "", "--settings", disableDeepLinkSettings, "--no-session-persistence"}
}

func claudeWarmArgs(model string) []string {
	return []string{"-p", "--output-format", "json", "--model", model,
		"--tools", "", "--strict-mcp-config", "--setting-sources", "", "--settings", disableDeepLinkSettings, "--no-session-persistence"}
}

// claudeTUIWarmArgs are claudeWarmArgs for the interactive mode's
// helper, which takes the bridge's stream-json.
func claudeTUIWarmArgs(model string) []string {
	return []string{"-p", "--output-format", "stream-json", "--input-format", "stream-json", "--verbose", "--model", model,
		"--tools", "", "--strict-mcp-config", "--setting-sources", "", "--settings", disableDeepLinkSettings}
}

func clip(s string) string {
	if len(s) > 300 {
		return s[:300] + "…"
	}
	return s
}

// claudeBypassEnv lets the shim accept Claude Code's Bypass Permissions
// disclaimer (#5042) only in an account folder of magpie's: Claude Code
// records the acceptance in that folder's settings.json for good, and in
// the account it is signed in to (configDir "", the user's own config
// folder) that is the user's to give.
func claudeBypassEnv(tui bool, configDir string) []string {
	if !tui || configDir == "" {
		return nil
	}
	return []string{claudetui.BypassEnv + "=1"}
}
