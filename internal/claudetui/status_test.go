package claudetui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type statusOut struct{ lines []map[string]any }

func (o *statusOut) emit(v any) {
	b, _ := json.Marshal(v)
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	o.lines = append(o.lines, m)
}

// What Claude Code 2.1.339 hands its status line as a message calling a
// tool ends, before the message is written (captured against a stand-in
// Anthropic, paths cut): its usage is told on, and nothing else of it.
const statusJSON = `{"session_id":"7ea54068-34e6-430b-bb80-ba58be94897f","transcript_path":"/x/7ea54068.jsonl","cwd":"/x","prompt_id":"983a0ac3","effort":{"level":"high"},"model":{"id":"claude-sonnet-5","display_name":"Sonnet 5"},"workspace":{"current_dir":"/x","project_dir":"/x","added_dirs":[]},"version":"2.1.339","output_style":{"name":"default"},"cost":{"total_cost_usd":0.008759415000000001,"total_duration_ms":7366,"total_api_duration_ms":928,"total_lines_added":0,"total_lines_removed":0},"context_window":{"total_input_tokens":23666,"total_output_tokens":77,"context_window_size":1000000,"current_usage":{"input_tokens":1111,"output_tokens":77,"cache_creation_input_tokens":333,"cache_read_input_tokens":22222},"used_percentage":6,"remaining_percentage":94},"exceeds_200k_tokens":false,"prompt_cache":{"warm":true,"caching_observed":true,"ttl":"1h","requests":1,"misses":0},"fast_mode":false,"thinking":{"enabled":true}}`

func TestStatusLineUsage(t *testing.T) {
	line, ok := statusLine([]byte(statusJSON))
	if !ok {
		t.Fatal("not read")
	}
	var got struct {
		Usage map[string]any `json:"usage"`
	}
	if err := json.Unmarshal(line, &got); err != nil {
		t.Fatal(err)
	}
	u := got.Usage
	if u["input_tokens"] != 1111.0 || u["cache_read_input_tokens"] != 22222.0 || u["cache_creation_input_tokens"] != 333.0 || u["output_tokens"] != 77.0 {
		t.Fatalf("usage %s", line)
	}
	if c, _ := u["cache_creation"].(map[string]any); c["ephemeral_1h_input_tokens"] != 333.0 {
		t.Fatalf("a 1h cache's writes: %s", line)
	}
	for _, private := range []string{"/x", "7ea54068", "Sonnet", "983a0ac3"} {
		if strings.Contains(string(line), private) {
			t.Fatalf("%q kept: %s", private, line)
		}
	}
	// as Claude Code starts, with no message yet
	line, ok = statusLine([]byte(`{"context_window":{"current_usage":null}}`))
	if !ok || strings.TrimSpace(string(line)) != `{"usage":{}}` {
		t.Fatalf("no message yet: %q", line)
	}
	if _, ok := statusLine([]byte("not json")); ok {
		t.Fatal("not JSON read")
	}
}

// The helper gives Claude Code's --settings a status line that runs the
// helper's StatusCommand on its file, and keeps what the settings said;
// its writes are told the bridge once each, the first even with no
// message yet.
func TestStatusSettingsAndRead(t *testing.T) {
	dir := t.TempDir()
	args := []string{"--model", "x", "--setting-sources", "", "--settings", `{"disableDeepLinkRegistration":"disable"}`, "--session-id", "s"}
	st, out := newStatus(dir, "/opt/magpie/magpie", args)
	if st == nil {
		t.Fatal("no status line")
	}
	defer st.drop()
	var settings struct {
		Deep       string `json:"disableDeepLinkRegistration"`
		StatusLine struct {
			Type    string `json:"type"`
			Command string `json:"command"`
		} `json:"statusLine"`
	}
	if err := json.Unmarshal([]byte(out[5]), &settings); err != nil || settings.Deep != "disable" || settings.StatusLine.Type != "command" {
		t.Fatalf("settings %q: %v", out[5], err)
	}
	want := `"/opt/magpie/magpie" ` + StatusCommand + ` "` + filepath.Join(dir, "status.jsonl") + `"`
	if filepath.Separator == '/' && settings.StatusLine.Command != want {
		t.Fatalf("command %q, want %q", settings.StatusLine.Command, want)
	}
	if args[5] != `{"disableDeepLinkRegistration":"disable"}` {
		t.Fatal("the caller's arguments changed")
	}

	// RunStatus, as Claude Code runs it, each time it draws the line
	write := func(js string) {
		t.Helper()
		in, err := os.CreateTemp(dir, "in")
		if err != nil {
			t.Fatal(err)
		}
		in.WriteString(js)
		in.Seek(0, 0)
		was := os.Stdin
		os.Stdin = in
		defer func() { os.Stdin = was; in.Close() }()
		if err := RunStatus([]string{st.path}); err != nil {
			t.Fatal(err)
		}
	}
	o := &statusOut{}
	write(`{"context_window":{"current_usage":null}}`)
	st.read(o)
	write(statusJSON)
	write(statusJSON) // drawn again, the same
	st.read(o)
	if len(o.lines) != 2 || o.lines[0]["subtype"] != StatusSubtype || len(o.lines[0]["usage"].(map[string]any)) != 0 {
		t.Fatalf("told %v", o.lines)
	}
	if u := o.lines[1]["usage"].(map[string]any); u["input_tokens"] != 1111.0 {
		t.Fatalf("told %v", o.lines)
	}

	// no status line where it can't be set: no --settings, a file of
	// settings, one with a status line of its own, a path quotes don't
	// keep
	for _, a := range [][]string{
		{"--model", "x"},
		{"--settings", "/etc/claude.json"},
		{"--settings", `{"statusLine":{"type":"command","command":"mine"}}`},
	} {
		if st, out := newStatus(t.TempDir(), "/opt/magpie/magpie", a); st != nil || strings.Join(out, " ") != strings.Join(a, " ") {
			t.Fatalf("%q: status line set: %q", a, out)
		}
	}
	if st, _ := newStatus(t.TempDir(), "/opt/$HOME/magpie", args); st != nil {
		t.Fatal("a path with $ in it was put in a shell line")
	}
}

// A status line run after the helper ended makes no file again.
func TestRunStatusNoFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "gone", "status.jsonl")
	in, err := os.CreateTemp(dir, "in")
	if err != nil {
		t.Fatal(err)
	}
	in.WriteString(statusJSON)
	in.Seek(0, 0)
	was := os.Stdin
	os.Stdin = in
	defer func() { os.Stdin = was; in.Close() }()
	if err := RunStatus([]string{path}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err == nil {
		t.Fatal("made the file")
	}
}
