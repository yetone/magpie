package record

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

func TestLogKeepsTheNewest(t *testing.T) {
	var l Log
	if l.Lines() != nil && len(l.Lines()) != 0 {
		t.Fatal("a log with nothing in it has lines")
	}
	for i := range 3 * kept {
		l.Add("line %d", i)
	}
	got := l.Lines()
	if len(got) != kept || got[0].Text != fmt.Sprintf("line %d", 2*kept) || got[kept-1].Text != fmt.Sprintf("line %d", 3*kept-1) {
		t.Errorf("%d lines, from %q to %q", len(got), got[0].Text, got[len(got)-1].Text)
	}
	if n := len(l.lines); n > kept+kept/4 {
		t.Errorf("%d lines are held", n)
	}
	got[0].Text = "changed"
	if l.Lines()[0].Text == "changed" {
		t.Error("what is given is the log's own")
	}
}

func TestWord(t *testing.T) {
	for in, want := range map[string]string{
		"": "", "stale_context": "stale_context", "computer.inspect": "computer.inspect", "sd-fast": "sd-fast",
		"call me at 5": "(not a code)", "密码": "(not a code)", "a@b.c": "(not a code)", strings.Repeat("a", 49): "(not a code)",
	} {
		if got := Word(in); got != want {
			t.Errorf("Word(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestPlain(t *testing.T) {
	home, _ := os.UserHomeDir()
	for _, c := range []struct{ in, want string }{
		{"the connection was lost", "the connection was lost"},
		{"dial udp 192.0.2.7:3478: i/o timeout", "dial udp (address): i/o timeout"},
		{"dial tcp [2001:db8::7]:443: connect: refused", "dial tcp (address): connect: refused"},
		{"dial tcp [fe80::1%en0]:443: refused", "dial tcp (address): refused"},
		{"listen 2001:db8::7: refused", "listen (address): refused"},
		{`Post "https://chatgpt.com/x?y=1": EOF`, `Post (…): EOF`},
		{"see https://help.example.com/a/b?c=d for more", "see (link) for more"},
		{"the account jo.doe+x@example.com is out", "the account (address) is out"},
		{`Invalid value: 'buy milk'. Supported: 'a', 'b'`, `Invalid value: (…). Supported: (…), (…)`},
		{"it said “buy milk” and `rm x`", "it said (…) and (…)"},
		{"it can't be done, and won't be", "it can't be done, and won't be"},
		{"open " + home + "/Library/My Notes/plan.txt: no such file", "open (path): no such file"},
		{"open ~/Desktop/plan.txt: no such file", "open (path): no such file"},
		{"HTTP 429: at 12:30 again, 5/10 used", "HTTP 429: at 12:30 again, 5/10 used"},
		{"session sess_9fK2mQ7xW1zR4tB8 not found, internationalization_error", "session (id) not found, internationalization_error"},
		{"key sk-" + "proj-Ab12Cd34Ef56Gh78Ij90Kl12Mn34Op56Qr78St90 is wrong", ""}, // made up, and in two for GitHub's push protection
		{"DB_PASSWORD=Ab12Cd34ef is wrong", ""},                                    // too short to be an id
		{strings.Repeat("long ", 100), strings.Repeat("long ", 60) + "…"},
		{"two\nlines\t here", "two lines here"},
	} {
		got := Plain(c.in)
		if c.want == "" {
			if strings.Contains(got, "Ab12Cd34") {
				t.Errorf("a key stands in %q", got)
			}
			continue
		}
		if got != c.want {
			t.Errorf("Plain(%q)\n got %q\nwant %q", c.in, got, c.want)
		}
	}
}

// What this computer and its user are called is in no message.
func TestPlainNamesNobody(t *testing.T) {
	was := ownNames
	defer func() { ownNames = was }()
	ownNames = namesOf("Jos-Mac.local", "josefine", "/Users/josefine", "小明")
	for in, want := range map[string]string{
		"lookup jos-mac.local: no such host": "lookup (name): no such host",
		"Josefine isn't allowed":             "(name) isn't allowed",
		"josefines are many":                 "josefines are many",
		"用户小明没有权限":                           "用户(name)没有权限",
	} {
		if got := Plain(in); got != want {
			t.Errorf("Plain(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestBecause(t *testing.T) {
	for _, c := range [][3]string{
		{"", "", ""}, {"stopped", "", ": stopped"}, {"", "it broke", ": (it broke)"},
		{"microphone", "device 'Jo’s AirPods' is gone", ": microphone (device (…) is gone)"}, {"what I typed", "", ": (not a code)"},
	} {
		if got := Because(c[0], c[1]); got != c[2] {
			t.Errorf("Because(%q, %q) = %q, want %q", c[0], c[1], got, c[2])
		}
	}
}
