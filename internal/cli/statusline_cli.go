package cli

// magpie statusline: one line for Claude Code's status line (#1997,
// kensenzhao). Claude Code runs the statusLine command on every message,
// hands it the session's JSON on stdin and shows what it prints, however
// Claude Code signs in to the gateway; the anthropic-ratelimit-* headers
// (#1257) reach it only while it is signed in to claude.ai itself, and
// tell only the one account that answered. This asks the running gateway
// for what it already holds — the session's latest route and every
// account's windows as last read (/v1/magpie/quotas?kept=1) — and asks no
// vendor itself, so it never waits on one.

import (
	"cmp"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/termsafe"
	fmt "github.com/yetone/magpie/internal/termsafe/termfmt"
)

const statuslineUsage = `usage: magpie statusline [<provider|account>…]
       magpie statusline --codex
  one line for Claude Code's status line: the model the session's latest turn went
  to through magpie, then each subscription and plan magpie has, as last read: its
  windows' use ("5h 62% 7d 41%"), * on the one that answered last. Accounts that
  answered through magpie in the last 30 days are shown, all of them when none has;
  a provider or an account's email, login or name keeps only those.
  Claude Code runs it on every message with the session's JSON on stdin. Turn it on
  with the status line square on Claude Code's row in the Agents page (or
  magpie claude statusline on), which writes ~/.claude/settings.json's statusLine
  unless a status line of your own (claude-hud, a script) is there; or add it yourself:
    "statusLine": {"type": "command", "command": "magpie statusline"}
  It asks the gateway on this computer (the port in Settings' Gateway address, or MAGPIE_ADDR), never
  a vendor, and prints nothing when the gateway isn't running.
  Kimi Code (0.30 on) runs it as tui.toml's [status_line] command, its modes and model
  leading the line: turn it on with the status line square on Kimi Code's row (or
  magpie kimi statusline on).
  --codex is Codex's footer (Codex 0.171 on): an MCP server Codex starts, showing the
  model the thread's latest turn went to and that account's windows or balance. Turn it
  on with the status line square on Codex's row in the Agents page (or
  magpie codex statusline on), which writes ~/.codex/config.toml's [mcp_servers.quota_line],
  [features] tui_extensions_statusline and [tui] status_line_provider.`

// statuslineWait bounds each ask of the gateway: Claude Code shows the line
// only once the command ends.
const statuslineWait = time.Second

// statuslineCmd: magpie statusline [<provider|account>…]
func statuslineCmd(args []string) error {
	if len(args) > 1 && strings.HasPrefix(args[1], "-") {
		if args[1] == "--codex" && len(args) == 2 {
			// Codex's footer: an MCP server Codex starts (statusline_codex.go)
			return newCodexStatus(gateway.ClientURL()).serve(os.Stdin, os.Stdout)
		}
		return fmt.Errorf("magpie statusline takes providers or accounts, or --codex alone, not %q\n%s", args[1], statuslineUsage)
	}
	fmt.Println(statusline(os.Stdin, args[1:], gateway.ClientURL(), time.Now()))
	return nil
}

// statusline is the line: "" when the gateway can't be asked.
func statusline(stdin io.Reader, only []string, base string, now time.Time) string {
	var in struct {
		SessionID string `json:"session_id"`
		// Kimi Code's (tui.toml's [status_line] command, kimi_statusline.go
		// in internal/agent): its session in camelCase, the model it shows
		// by name, and the modes its footer line showed before this line
		// took that line's place
		KimiSession    string          `json:"sessionId"`
		Model          json.RawMessage `json:"model"`
		PermissionMode string          `json:"permissionMode"`
		PlanMode       bool            `json:"planMode"`
	}
	if stdin != nil {
		// Claude Code's JSON is small; a terminal's stdin with nothing
		// piped in isn't waited on (read only when it is a pipe or file)
		if f, ok := stdin.(*os.File); !ok || stdinPiped(f) {
			_ = json.NewDecoder(io.LimitReader(stdin, 1<<20)).Decode(&in)
		}
	}
	client := gateway.SelfClient(statuslineWait)
	var quotas struct {
		Data []provider.Quota `json:"data"`
	}
	if !getJSON(client, base+"/v1/magpie/quotas?kept=1&holds=0", &quotas) {
		return ""
	}
	if in.KimiSession != "" {
		return kimiStatusline(in.PermissionMode, in.PlanMode, in.Model, quotas.Data, only, now)
	}
	model := ""
	if in.SessionID != "" {
		var route struct {
			Route *struct {
				Asked string `json:"asked"`
				Model string `json:"model"`
			} `json:"route"`
		}
		if getJSON(client, base+"/v1/magpie/route?session="+url.QueryEscape(in.SessionID), &route) && route.Route != nil {
			model = cmp.Or(route.Route.Model, route.Route.Asked)
		}
	}
	return provider.StatuslineText(model, quotas.Data, only, now)
}

// kimiModes are Kimi Code's names for its permission modes on its footer
// (PERMISSION_MODE_DISPLAY_NAMES, Kimi Code 2.10); manual shows none.
var kimiModes = map[string]string{"auto": "Never Ask", "yolo": "Ask When Needed"}

// kimiStatusline is Kimi Code's line: its command's first line takes the
// place of the footer's first line (its modes, model, folder and branch;
// the context stays on the second), so the modes and model lead, as
// Kimi showed them, then the accounts. Kimi Code names no session to
// magpie (its id goes only into prompt_cache_key), so the model is
// Kimi's, not the route's.
// With no account to show it prints nothing, and Kimi draws its own line.
func kimiStatusline(mode string, plan bool, model json.RawMessage, qs []provider.Quota, only []string, now time.Time) string {
	cards := provider.StatuslineText("", qs, only, now)
	if cards == "" {
		return ""
	}
	var lead []string
	if m := kimiModes[mode]; m != "" {
		lead = append(lead, m)
	}
	if plan {
		lead = append(lead, "plan")
	}
	var name string
	if json.Unmarshal(model, &name) == nil && strings.TrimSpace(name) != "" {
		lead = append(lead, termsafe.Text(strings.TrimSpace(name)))
	}
	if len(lead) == 0 {
		return cards
	}
	return strings.Join(lead, " ") + " | " + cards
}

// stdinPiped: f is a pipe or a file, not a terminal waiting for typing.
func stdinPiped(f *os.File) bool {
	st, err := f.Stat()
	return err == nil && st.Mode()&os.ModeCharDevice == 0
}

func getJSON(c *http.Client, u string, v any) bool {
	res, err := c.Get(u)
	if err != nil {
		return false
	}
	defer res.Body.Close()
	return res.StatusCode == http.StatusOK && json.NewDecoder(res.Body).Decode(v) == nil
}
