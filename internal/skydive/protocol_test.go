package skydive

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/yetone/magpie/internal/skydive/turn"
)

func code(err error) string {
	var ce *CommandError
	if errors.As(err, &ce) {
		return ce.Code
	}
	return ""
}

func TestParseCommands(t *testing.T) {
	e, err := ParseEvent([]byte(`{"type":"computer.commands","batch_seq":7,"updates":[
		{"op":"ready","command_id":"a","input_video_capture_ntp_ms":3975472800123.5,"command":{"type":"computer.click","x":10,"y":{"relative":-4}}},
		{"command_id":"b","command":{"type":"computer.press","key":"return"}},
		{"op":"delta","command_id":"c","command":{"type":"computer.text","text":"hel"}},
		{"op":"someday","command_id":"d","command":{"type":"computer.click"}},
		{"op":"ready","command_id":"e","command":{"type":"computer.click","x":"ten"}},
		{"op":"ready","command_id":"f"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if e.Batch != 7 || len(e.Updates) != 5 {
		t.Fatalf("batch %d, %d updates", e.Batch, len(e.Updates))
	}
	a := e.Updates[0]
	if want := time.UnixMicro(1766484000123500); !a.Seen.Equal(want) {
		t.Errorf("seen %v, want %v", a.Seen.UTC(), want.UTC())
	}
	if a.Command.Kind() != "click" || *a.Command.X != (Coord{Value: 10}) || *a.Command.Y != (Coord{Value: -4, Relative: true}) {
		t.Errorf("click read as %+v", a.Command)
	}
	if b := e.Updates[1]; !b.Seen.IsZero() || b.Preview || b.Err != nil {
		t.Errorf("no op and no time: %+v", b)
	}
	if !e.Updates[2].Preview {
		t.Error("a command still being written isn't a preview")
	}
	// an op this client doesn't know is no go-ahead, and says nothing
	if e.Updates[3].ID != "e" || code(e.Updates[3].Err) != "invalid_command" || e.Updates[3].Command.Type != "computer.click" {
		t.Errorf("a bad field: %+v", e.Updates[3])
	}
	if code(e.Updates[4].Err) != "invalid_command" {
		t.Errorf("no command: %v", e.Updates[4].Err)
	}
}

func TestAmbiguousCommands(t *testing.T) {
	for raw, want := range map[string]string{
		`{"type":"hold","key":"a","button":"left"}`:          "ambiguous_key_change",
		`{"type":"hold","character":"1"}`:                    "", // as ChatGPT's model sends it
		`{"type":"release","character":"1"}`:                 "",
		`{"type":"hold","character":"1","key":"a"}`:          "ambiguous_key_change",
		`{"type":"release","character":"1","button":"left"}`: "ambiguous_key_change",
		`{"type":"press","key":"a","character":"b"}`:         "ambiguous_key_command",
		`{"type":"hotkey","name":"copy","key":"c"}`:          "ambiguous_key_command",
		`{"type":"hotkey"}`:                                  "unsupported_hotkey",
		`{"x":1}`:                                            "invalid_command",
		`{"type":"move","x":{"absolute":1}}`:                 "",
		`{"type":"move","x":{}}`:                             "invalid_command",
		`{"type":"hotkey","keys":["mission_control"]}`:       "",
	} {
		if _, err := ParseCommand(json.RawMessage(raw)); code(err) != want {
			t.Errorf("%s: %v, want %q", raw, err, want)
		}
	}
}

func TestParseOtherEvents(t *testing.T) {
	for raw, check := range map[string]func(Event) bool{
		`{"type":"session.created","session":{"id":"s1"}}`:                       func(e Event) bool { return e.Session == "s1" },
		`{"type":"session.closed","reason":"expired"}`:                           func(e Event) bool { return e.Reason == "expired" },
		`{"type":"error","error":{"code":"rate_limit_exceeded","message":"m"}}`:  func(e Event) bool { return e.Code == "rate_limit_exceeded" && e.Message == "m" },
		`{"type":"error","code":"invalid_event","message":"n"}`:                  func(e Event) bool { return e.Code == "invalid_event" && e.Message == "n" },
		`{"type":"computer.label.updated","label":"Opening Mail"}`:               func(e Event) bool { return e.Label == "Opening Mail" },
		`{"type":"computer.label.updated","label":null}`:                         func(e Event) bool { return e.Label == "" },
		`{"type":"computer.safety.finished","check_id":"k","outcome":"blocked"}`: func(e Event) bool { return e.SafetyID == "k" && e.Outcome == "blocked" },
		`{"type":"computer.safety.finished","outcome":"blocked","explanation":"Action: Permanently delete the whole mailbox.\nReason: This would cause major irreversible destruction."}`: func(e Event) bool {
			return e.Outcome == "blocked" && e.Why == "This would cause major irreversible destruction."
		},
		`{"type":"computer.inspect.started","event_id":"e","input_video_capture_ntp_ms":3975472800123.4}`: func(e Event) bool {
			return e.Seen.Equal(FromNTP(3975472800123.4)) && e.Seen.Year() == 2025
		},
		`{"type":"unheard.of","x":[1]}`: func(e Event) bool { return e.Type == "unheard.of" && strings.Contains(string(e.Raw), "[1]") },
	} {
		if e, err := ParseEvent([]byte(raw)); err != nil || !check(e) {
			t.Errorf("%s: %+v %v", raw, e, err)
		}
	}
}

func TestResults(t *testing.T) {
	at := 1439060483 * time.Microsecond
	b := ResultsEvent([]Result{ResultOf("a", at, nil), ResultOf("b", at, errors.New("x")), ResultOf("c", at, fails("unsupported_key", "k")),
		ResultOf("d", at, errInterrupted), ResultOf("e", at, fails(byReview, "")), ResultOf("f", at, fails(tooOld, "")), ResultOf("g", at, fails(noDetail, ""))}, nil)
	var v struct {
		Type    string
		EventID string `json:"event_id"`
		Results []map[string]any
		Held    []string `json:"held_modifiers"`
	}
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	if v.Type != "computer.command.results" || v.EventID == "" || v.Held == nil || len(v.Results) != 7 {
		t.Fatalf("%s", b)
	}
	if r := v.Results[0]; r["status"] != "succeeded" || r["timestamp"] != 1439.060483 || r["code"] != nil {
		t.Errorf("done: %v", r)
	}
	// a failed result without a code is refused
	if r := v.Results[1]; r["status"] != "failed" || r["code"] != "execution_failed" {
		t.Errorf("failed: %v", r)
	}
	for i, want := range []string{"failed unsupported_key", "interrupted user_input", "interrupted review_cancelled", "skipped stale_context", "skipped no_more_detail"} {
		if r := v.Results[2+i]; fmt.Sprint(r["status"], " ", r["code"]) != want || r["timestamp"] != nil {
			t.Errorf("%s: %v", want, r)
		}
	}
}

func TestCutText(t *testing.T) {
	s := strings.Repeat("屏幕", MaxText)
	got := CutText(s, MaxText)
	if len(got) > MaxText || len(got) < MaxText-3 || !utf8.ValidString(got) {
		t.Errorf("%d bytes, valid %v", len(got), utf8.ValidString(got))
	}
	if CutText("ok", 8) != "ok" {
		t.Error("a short text is cut")
	}
	if ev := TextEvent(s); len(ev) > MaxEvent || !json.Valid(ev) {
		t.Errorf("an event of %d bytes", len(ev))
	}
}

func TestOfferBody(t *testing.T) {
	var v struct {
		Session struct {
			Type, Model, Context string
			Computer             struct {
				Platform string
				Drawing  struct{ Supported []string }
				Keyboard struct {
					Keys []string
					Hot  []string `json:"symbolic_hotkeys"`
				}
			}
		}
		Transport struct{ Type, SDP string }
	}
	b := Offer{SDP: "v=0", Context: strings.Repeat("x", MaxContext+9)}.Body()
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	s := v.Session
	if s.Type != "skydive" || s.Model != ModelDefault || s.Computer.Platform != "macos" || len(s.Context) != MaxContext || v.Transport.SDP != "v=0" || v.Transport.Type != "webrtc" {
		t.Errorf("%.300s", b)
	}
	// the vendor refuses null for a list
	if s.Computer.Drawing.Supported == nil || s.Computer.Keyboard.Keys == nil || s.Computer.Keyboard.Hot == nil {
		t.Errorf("a list left null: %.300s", b)
	}
	for _, on := range []bool{true, false} {
		if b := (Offer{Inspect: on}).Body(); strings.Contains(string(b), `"inspect":true`) != on || strings.Contains(string(b), `"inspect":false`) {
			t.Errorf("shown closer %v: %s", on, b)
		}
	}
	// what the user speaks is for a model that takes words, not ChatGPT's
	speaks := turn.Speech{Known: []string{"zh", "en-US"}}
	for model, want := range map[string]bool{"": false, ModelFastest: false, "plan/m1": true} {
		b := string(Offer{Model: model, Speech: speaks}.Body())
		if strings.Contains(b, `"`+turn.SpeechKey+`":{"known":["zh","en-US"]}`) != want || strings.Contains(b, `"known"`) != want {
			t.Errorf("%q is told what they speak, want %v: %s", model, want, b)
		}
	}
	if b := (Offer{Model: "plan/m1"}).Body(); strings.Contains(string(b), turn.SpeechKey) {
		t.Errorf("told what nobody knows: %s", b)
	}
	if b := (Offer{Model: ModelFastest}).Body(); strings.Contains(string(b), `"context"`) || !strings.Contains(string(b), ModelFastest) {
		t.Errorf("%s", b)
	}
}
