package skydive

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

func (d *duo) record() string {
	var b strings.Builder
	for _, l := range d.Record.Lines() {
		b.WriteString(l.Text + "\n")
	}
	return b.String()
}

func (d *duo) recorded(want ...string) {
	d.Helper()
	for _, w := range want {
		for end := time.Now().Add(10 * time.Second); !strings.Contains(d.record(), w); time.Sleep(time.Millisecond) {
			if time.Now().After(end) {
				d.Fatalf("%q isn't in the record:\n%s", w, d.record())
			}
		}
	}
}

// said is what is typed, said, read, named or drawn in a session of the
// tests below, each of which has zq in it: none may be in the record.
func said(what string) string { return "zq" + what }

func (d *duo) clean() {
	d.Helper()
	for l := range strings.Lines(d.record()) {
		if strings.Contains(strings.ToLower(l), "zq") || strings.Contains(l, "4321") {
			d.Errorf("the record gives away %q", l)
		}
	}
}

// The record says what happened, and nothing of what it was about: not what
// was asked, said or written, where on the screen or with which keys, nor
// what anything is called.
func TestRecordGivesNothingAway(t *testing.T) {
	d := newDuo(t)
	d.box.arranged = []Display{{ID: 1, Name: said("Desk"), Main: true, Rect: Rect{0, 0, 1920, 1080}, Pixels: 2}, {ID: 43210, Name: said("Wall"), Rect: Rect{1920, 0, 1280, 720}}}
	d.order(Order{Do: "status"})
	d.recorded("displays: 1920×1080 (main) 1280×720")
	d.order(Order{Do: "start", Config: &Config{Model: ModelDefault, Instructions: said("instructions"), Folder: "/" + said("folder")}})
	d.until("the answer", d.wire.answered)
	in := func(format string, a ...any) { d.wire.on.Message(fmt.Appendf(nil, format, a...)) }
	in(`{"type":"session.created","session":{"id":"%s"}}`, said("session"))
	d.recorded("asked to start", "asks the gateway for a session", "the gateway answered HTTP 201", "connected", "now ready", "it is shown display 1 of 2, 1920×1080 at 2×, as ")
	d.order(Order{Do: "text", Text: said("asked")})
	in(`{"type":"computer.label.updated","label":%q}`, said("label"))
	for _, k := range []string{"response.output_text.delta", "response.output_audio_transcript.delta", "conversation.item.input_audio_transcription.delta", said(" not a type")} {
		in(`{"type":%q,"delta":%q,"text":%q,"transcript":%q}`, k, said("words"), said("words"), said("words"))
	}
	for i, c := range []string{
		`{"type":"computer.type","text":"zqtyped"}`,
		`{"type":"computer.click","x":0.4321,"y":0.4321}`,
		`{"type":"computer.press","key":"zqkey"}`,
		`{"type":"computer.zqnothing here","x":4321}`,
		`{"type":"computer.open","path":"/zq/file","app":"zqApp"}`,
	} {
		in(`{"type":"computer.commands","updates":[{"op":"ready","command_id":"zqid%d","command":%s}]}`, i, c)
	}
	d.recorded("asked for something", "the first whole picture was sent", "\ntype: done", "\nclick: done", "\npress: not done, unsupported_key; ", "\n(not a code): not done, unsupported_command; ")
	in(`{"type":"error","error":{"code":"invalid_value","message":"No such display: zqwall of zq@example.com"}}`)
	in(`{"type":"error","error":{"code":"zq is a code with words","message":"x"}}`)
	d.recorded("an error: invalid_value\n", "an error: (not a code)\n")
	in(`{"type":"computer.safety.finished","outcome":"zq all of this","explanation":"zqwhy"}`)
	d.box.micErr = errors.New("the microphone “zqAirPods” is gone")
	d.order(Order{Do: "voice", On: true})
	d.recorded("asked for the voice on", "microphone (the microphone (…) is gone)")
	d.order(Order{Do: "stop"})
	d.recorded("asked to stop")
	in(`{"type":"session.closed","reason":"zq was asked for too long"}`)
	d.recorded("now ended: closed ((not a code))", " session.created ×1", "pictures sent")
	d.clean()
}

// A refusal's words may name the account that refused, so only its code is
// recorded; what broke here is recorded in words.
func TestRecordOfASessionThatIsNone(t *testing.T) {
	d := newDuo(t)
	d.reply = Reply{Status: 429, Body: `{"error":{"message":"zq Work's plan is used up (tried first: zq@example.com: HTTP 401)"}}`}
	d.order(Order{Do: "start", Config: &Config{}})
	d.state(Ended, "refused")
	d.recorded("the gateway answered HTTP 429", "now ended: refused (HTTP 429)")
	d.clean()

	d = newDuo(t)
	d.up()
	d.wire.on.Down("no packet came for 15 s from 192.0.2.43")
	d.state(Ended, "connection")
	d.recorded("now ended: connection (no packet came for 15 s from (address))")

	d = newDuo(t)
	spawn := d.Spawn
	home, _ := os.UserHomeDir()
	d.Spawn = func() (Process, error) { return Process{}, fmt.Errorf("fork/exec %s/Apps/magpie: no such file", home) }
	if d.Do(Order{Do: "status"}) == nil {
		t.Error("it started")
	}
	d.recorded("the engine didn't start: (fork/exec (path): no such file)")
	d.Spawn = spawn
}

// An engine that hangs is seen by what it no longer tells, for which what
// its clock has it record doesn't count.
func TestRecordIsNoAnswer(t *testing.T) {
	d := newDuo(t)
	d.up()
	c := d.Client
	c.mu.Lock()
	was, p := c.heard, c.proc
	c.mu.Unlock()
	c.note(p, Note{Note: "fact", Body: "in 10 s: nothing"})
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.heard != was {
		t.Error("a line of the record counts as the engine's answer")
	}
	if l := c.Record.Lines(); l[len(l)-1].Text != "in 10 s: nothing" {
		t.Errorf("recorded %+v", l[len(l)-1])
	}
}

func TestTally(t *testing.T) {
	var c tally
	at := time.Unix(1_800_000_000, 0)
	c.again(at)
	if s := c.line(at.Add(10*time.Second), 0); s != "" {
		t.Errorf("nothing happened, and it says %q", s)
	}
	c.picture(3<<10, true, true, 50*time.Millisecond)
	c.picture(1<<10, false, true, 10*time.Millisecond)
	c.picture(9<<10, false, false, time.Second)
	c.event("a.b")
	c.event("c")
	c.event("c")
	c.quality(0.02, 80*time.Millisecond)
	c.quality(0.01, 90*time.Millisecond)
	want := "in 10 s: 2 pictures sent, 1 of them whole, 4 KB, 30 ms old on average and 50 ms at most; 1 pictures not sent, as there was no connection; " +
		"2.0% of packets lost, 90 ms there and back at worst, 2500 kbit/s aimed at; came c ×2, a.b ×1"
	if s := c.line(at.Add(20*time.Second), 2_500_000); s != want {
		t.Errorf("got  %s\nwant %s", s, want)
	}
	if s := c.line(at.Add(30*time.Second), 2_500_000); s != "" {
		t.Errorf("told twice: %q", s)
	}
}

// What the engine is asked and what it tells is recorded once, though the
// page has it told again and again.
func TestRecordOfTheSameIsOne(t *testing.T) {
	d := newDuo(t)
	for range 5 {
		d.order(Order{Do: "status"})
	}
	d.up()
	d.Client.mu.Lock()
	p := d.Client.proc
	d.Client.mu.Unlock()
	for i := range 5 { // told again for each thing it says it is doing
		d.Client.note(p, Note{Note: "state", State: Working, Label: said(fmt.Sprint(" step ", i))})
	}
	d.order(Order{Do: "end"})
	d.state(Ended, "")
	d.recorded("now ended")
	for _, l := range []string{"screen recording", "now working"} {
		if n := strings.Count(d.record(), l); n != 1 {
			t.Errorf("%q is recorded %d times:\n%s", l, n, d.record())
		}
	}
	d.clean()
}
