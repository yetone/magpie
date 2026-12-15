package claudetui

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

// Claude Code 2.1.339 and later write a message calling a client's tool to
// the transcript only once the call is answered (#9441), and don't load
// the tap (#9445): the bridge tells such a call before anything says what
// its message cost, and the reply went to the client with no usage at
// all, its counts told a reply later as that one's (ZoeCats on Discord).
// Claude Code's status line says them: it runs its statusLine command as
// a message ends, with the message's usage on its standard input
// (context_window.current_usage), before the message is written. The
// helper sets one, StatusCommand, which writes that usage to a file of
// the helper's, and tells it on to the bridge as a StatusSubtype line.
//
// Without the tap, the account's allowance went untold too: the tap read
// it from each reply's anthropic-ratelimit-unified-* headers, and a
// setup-token account, whose /usage can't be read, kept the card of its
// last tapped reply for days (DD on Discord, #5012). The status line says
// it as well (rate_limits: each window's used_percentage and resets_at),
// from the replies Claude Code got in this run only, and the helper tells
// each window that changed on as a StatusSubtype line's rate_limit_info.

// StatusCommand is the hidden subcommand Claude Code's status line runs
// (RunStatus): its argument is the file it writes to.
const StatusCommand = "claude-status-helper"

// StatusSubtype is the subtype of the system line the helper tells the
// bridge Claude Code's status line's usage on: "usage" is the latest
// message's, in the transcript's form, {} before there is one. A line
// with "rate_limit_info" in its place tells the allowance the replies
// said, in a rate_limit_event's form: its unifiedWindows only, each
// window's utilization 0 to 1.
const StatusSubtype = "magpie_status"

// statusMax bounds what the status line is handed: Claude Code's JSON is
// about 2KB.
const statusMax = 1 << 20

// RunStatus is the status line's command: it reads Claude Code's JSON on
// standard input and adds the latest message's usage to the file args[0],
// a line each time, and says nothing, so the status line shows nothing.
// A file gone (the helper ended) is not made again.
func RunStatus(args []string) error {
	if len(args) != 1 {
		return nil
	}
	b, _ := io.ReadAll(io.LimitReader(os.Stdin, statusMax))
	line, ok := statusLine(b)
	if !ok {
		return nil
	}
	f, err := os.OpenFile(args[0], os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		return nil
	}
	defer f.Close()
	_, _ = f.Write(line)
	return nil
}

// statusLine is the line RunStatus writes for Claude Code's status line
// JSON b: the latest message's usage, as its transcript writes it, its
// cache writes told by the cache's time to live (prompt_cache.ttl), as
// the status line has no other word on them. Only counts are kept: none
// of the paths or names the JSON has.
func statusLine(b []byte) ([]byte, bool) {
	var v struct {
		ContextWindow struct {
			CurrentUsage *struct {
				Input      int `json:"input_tokens"`
				Output     int `json:"output_tokens"`
				CacheRead  int `json:"cache_read_input_tokens"`
				CacheWrite int `json:"cache_creation_input_tokens"`
			} `json:"current_usage"`
		} `json:"context_window"`
		PromptCache struct {
			TTL string `json:"ttl"`
		} `json:"prompt_cache"`
		RateLimits map[string]*struct {
			Used     *float64 `json:"used_percentage"`
			ResetsAt int64    `json:"resets_at"`
		} `json:"rate_limits"`
	}
	if json.Unmarshal(b, &v) != nil {
		return nil, false
	}
	usage := map[string]any{}
	if u := v.ContextWindow.CurrentUsage; u != nil {
		usage = map[string]any{"input_tokens": u.Input, "output_tokens": u.Output,
			"cache_read_input_tokens": u.CacheRead, "cache_creation_input_tokens": u.CacheWrite}
		switch v.PromptCache.TTL {
		case "1h":
			usage["cache_creation"] = map[string]int{"ephemeral_5m_input_tokens": 0, "ephemeral_1h_input_tokens": u.CacheWrite}
		case "5m":
			usage["cache_creation"] = map[string]int{"ephemeral_5m_input_tokens": u.CacheWrite, "ephemeral_1h_input_tokens": 0}
		}
	}
	line := map[string]any{"usage": usage}
	// each window the replies told, by its rate-limit name (five_hour,
	// seven_day…), as a rate_limit_event's unifiedWindows has it
	windows := map[string]any{}
	for kind, w := range v.RateLimits {
		if w == nil || w.Used == nil || !limitKind(kind) {
			continue
		}
		windows[kind] = map[string]any{"utilization": min(max(*w.Used, 0), 100) / 100, "resetsAt": w.ResetsAt}
	}
	if len(windows) > 0 {
		line["limits"] = windows
	}
	out, _ := json.Marshal(line)
	return append(out, '\n'), true
}

// limitKind says whether k is a window's name as Claude Code says one:
// lower-case words and digits, joined by underscores.
func limitKind(k string) bool {
	if k == "" || len(k) > 40 {
		return false
	}
	for _, r := range k {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '_' {
			return false
		}
	}
	return true
}

// status reads what RunStatus writes.
type status struct {
	path string
	f    *os.File
	rd   *bufio.Reader
	part []byte
	// last is the usage last told the bridge
	last []byte
	told bool
	// limits is each window last told the bridge, as it was told
	limits map[string]string
}

// newStatus makes the file the status line writes to, in dir, and returns
// args with Claude Code's --settings given a status line that runs exe:
// nil and args as they are where that can't be done, as for a Claude Code
// in WSL (the helper's file isn't the distro's), a --settings that is no
// JSON object here, or one with a status line of its own.
func newStatus(dir, exe string, args []string) (*status, []string) {
	if dir == "" || exe == "" {
		return nil, args
	}
	at := -1
	for i, a := range args {
		if a == "--settings" && i+1 < len(args) {
			at = i + 1
		}
	}
	if at < 0 {
		return nil, args
	}
	var settings map[string]any
	if json.Unmarshal([]byte(args[at]), &settings) != nil || settings == nil || settings["statusLine"] != nil {
		return nil, args
	}
	path := filepath.Join(dir, "status.jsonl")
	command, ok := statusCommand(exe, path)
	if !ok || os.WriteFile(path, nil, 0o600) != nil {
		return nil, args
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, args
	}
	settings["statusLine"] = map[string]any{"type": "command", "command": command, "padding": 0}
	b, err := json.Marshal(settings)
	if err != nil {
		_ = f.Close()
		return nil, args
	}
	out := append([]string(nil), args...)
	out[at] = string(b)
	return &status{path: path, f: f, rd: bufio.NewReader(f)}, out
}

// statusCommand is the shell line that runs exe's StatusCommand on path:
// each in double quotes, which Claude Code's shells (sh, Git Bash, cmd)
// all take, and so none with a character those quotes don't keep as it
// is. Windows' paths take forward slashes, which every one of them reads.
func statusCommand(exe, path string) (string, bool) {
	q := func(p string) (string, bool) {
		if runtime.GOOS == "windows" {
			p = filepath.ToSlash(p)
		}
		if p == "" || strings.ContainsAny(p, "\"$`\\%!\r\n") {
			return "", false
		}
		return strconv.Quote(p), true
	}
	e, ok := q(exe)
	p, ok2 := q(path)
	if !ok || !ok2 {
		return "", false
	}
	return e + " " + StatusCommand + " " + p, true
}

// read tells out what the status line wrote since it was last read: each
// usage that differs from the one before, and the first, even with no
// message yet, which tells the bridge the status line runs; and, on a
// line of their own, the allowance's windows that differ from those told
// before. The line is drawn again and again with the same windows, which
// change only as a reply tells them: a window told again as it was would
// be an old reading told as new. One whose reset has passed leaves the
// line (Claude Code drops it), and the others are not told again for it.
func (s *status) read(out interface{ emit(v any) }) {
	if s == nil {
		return
	}
	for {
		line, err := s.rd.ReadBytes('\n')
		s.part = append(s.part, line...)
		if err != nil {
			return
		}
		var l struct {
			Usage  json.RawMessage            `json:"usage"`
			Limits map[string]json.RawMessage `json:"limits"`
		}
		if json.Unmarshal(s.part, &l) == nil {
			if len(l.Usage) > 0 && (!s.told || !bytes.Equal(l.Usage, s.last)) {
				s.told, s.last = true, append([]byte(nil), l.Usage...)
				out.emit(map[string]any{"type": "system", "subtype": StatusSubtype, "usage": l.Usage})
			}
			changed := map[string]json.RawMessage{}
			for kind, w := range l.Limits {
				if s.limits[kind] != string(w) {
					changed[kind] = w
				}
			}
			if len(changed) > 0 {
				if s.limits == nil {
					s.limits = map[string]string{}
				}
				for kind, w := range changed {
					s.limits[kind] = string(w)
				}
				out.emit(map[string]any{"type": "system", "subtype": StatusSubtype, "rate_limit_info": map[string]any{"unifiedWindows": changed}})
			}
		}
		s.part = nil
	}
}

func (s *status) drop() {
	if s != nil {
		_ = s.f.Close()
	}
}
