package kirocrew

import (
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestSessionID(t *testing.T) {
	if id, ok := SessionID("dashboard_member-a.b-17.jsonl"); !ok || id != "dashboard_member-a.b-17" {
		t.Fatalf("id %q, valid %t", id, ok)
	}
	for _, name := range []string{"", ".jsonl", ".draft.jsonl", "temp!.jsonl", "a.jsonl.lock", "a.jsonl.bak", "a:b.jsonl", "../x.jsonl", `sub\x.jsonl`} {
		if _, ok := SessionID(name); ok {
			t.Errorf("accepted %q", name)
		}
	}
}

func TestCrewHome(t *testing.T) {
	home := t.TempDir()
	root := func(d string) string {
		return Home(home, func(k string) string {
			if k == "KIROCREW_HOME" {
				return d
			}
			return ""
		}, runtime.GOOS)
	}
	want := filepath.Join(home, ".kiro", "crew")
	if root("") != want || root(filepath.VolumeName(home)+string(filepath.Separator)) != want {
		t.Fatal("missing or unsafe override did not fall back to the Crew home")
	}
	if got := root("~/team"); got != filepath.Join(home, "team") {
		t.Fatalf("home %q", got)
	}
}

func TestCrewMessages(t *testing.T) {
	var dialogue Dialogue
	h, ok := ParseHeader([]byte(`{"_type": "metadata", "project": "/work", "title": "A", "created_at": "2026-12-10T10:20:15.123456+08:00"}`))
	if !ok || h.Project != "/work" || h.Title != "A" || h.Created.Time().UTC().Hour() != 2 {
		t.Fatalf("header %+v", h)
	}
	if old, ok := ParseHeader([]byte(`{"_type":"metadata","created_at":"2026-02-10T13:10:09.004"}`)); !ok || old.Created.Time().Hour() != 13 || old.Created.Time().Location() != time.Local {
		t.Errorf("old local time %+v", old)
	}
	if _, ok := ParseHeader([]byte(`{"role":"user","content":"no header"}`)); ok {
		t.Error("accepted unrelated JSONL")
	}
	for _, row := range []string{
		`{"role": "user", "content": "\u767b\u5f55", "meta": {"human": true}}`,
		`{"role": "user", "content": "登录"}`,
	} {
		if m, ok := dialogue.ParseMessage([]byte(row)); !ok || m.Text != "登录" || m.Role != "user" {
			t.Errorf("prompt %+v", m)
		}
	}
	reply, ok := dialogue.ParseMessage([]byte(`{"role":"assistant","content":"Ready","ts":"2026-12-10T10:20:16.123456+08:00","meta":{"turn_stats":{"model":"m1","credits":1.25}}}`))
	if !ok || reply.Model != "m1" || reply.Text != "Ready" || reply.At.Sub(h.Created.Time()) != time.Second {
		t.Errorf("reply %+v", reply)
	}
	for _, row := range []string{
		`{"role": "tool", "content": "file contents"}`,
		`{"role":"system","content":"rule"}`,
		`{"role":"inject","content":"rule"}`,
		`{"role":"user","content":"background job","meta":{"human":false}}`,
		`{"role":"assistant","content":"summary","meta":{"kind":"compaction"}}`,
		`{"role":"assistant","content":"moved","meta":{"kind":"session_switch"}}`,
		`{"role":"assistant","content":"  "}`,
		`{"role":"assistant","content":`,
	} {
		if _, ok := dialogue.ParseMessage([]byte(row)); ok {
			t.Errorf("unexpected message from %s", row)
		}
	}
}

func TestCrewMemoryMode(t *testing.T) {
	for mode, want := range map[string]bool{
		`null`: true, `"persistent"`: true, `" Persistent "`: true,
		`"incognito"`: false, `" Temporary "`: false, `"future"`: false,
		`""`: false, `123`: false, `{}`: false,
		// Python's lower() leaves these apart from "persistent"
		`"PERSİSTENT"`: false, `"perſistent"`: false, `"PERSISTENT"`: true,
		`"\u00a0persistent\u2003"`: true,
	} {
		if _, ok := ParseHeader([]byte(`{"_type":"metadata","memory_mode":` + mode + `}`)); ok != want {
			t.Errorf("mode %s accepted = %t, want %t", mode, ok, want)
		}
	}
	// a first line past Crew's 64 KiB is unknown to Crew, whatever it says
	pad := func(n int) []byte {
		head := `{"_type":"metadata","title":"`
		return []byte(head + strings.Repeat("a", n-len(head)-2) + `"}`)
	}
	if _, ok := ParseHeader(pad(HeaderMax)); !ok {
		t.Error("a header of exactly 64 KiB is refused")
	}
	if _, ok := ParseHeader(pad(HeaderMax + 1)); ok {
		t.Error("a header past 64 KiB is read")
	}
}
