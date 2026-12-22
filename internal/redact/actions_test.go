package redact

import (
	"strings"
	"testing"
)

// A kind the user set to warn of goes as written: told, with a
// placeholder no one remembers, and not counted as masked. The rest is
// masked as before (#1977).
func TestActionWarnSendsAsWritten(t *testing.T) {
	const key, mail = "sk-proj-Wn4rT7yQ2mLx9VbK3cZp", "warned.only@kelvarn.io"
	var hits []Hit
	o := Options{Secrets: true, Personal: true, Actions: map[string]string{"EMAIL": Warn},
		Seen: func(h Hit) { hits = append(hits, h) }}
	out, n := Mask("key "+key+" mail "+mail, o)
	if !strings.Contains(out, mail) || strings.Contains(out, key) || n != 1 {
		t.Fatalf("out %q n %d", out, n)
	}
	var warned *Hit
	for i, h := range hits {
		if h.Kind == "EMAIL" {
			warned = &hits[i]
		}
	}
	if len(hits) != 2 || warned == nil || warned.Action != Warn || warned.Head != "w" || warned.Len != len(mail) {
		t.Fatalf("hits %+v", hits)
	}
	if strings.Contains(out, warned.Placeholder) {
		t.Fatalf("a value sent as written is placed: %+v in %q", warned, out)
	}

	// in a JSON body the same
	hits = nil
	b, n := MaskJSON([]byte(`{"messages":[{"role":"user","content":"mail `+mail+`"}]}`), o)
	if !strings.Contains(string(b), mail) || n != 0 || len(hits) != 1 || hits[0].Action != Warn {
		t.Fatalf("json %s n %d hits %+v", b, n, hits)
	}
}

// A value sent as written is told to the Masking page by its record's
// placeholder, so the page can mark where it stood in the request
// (Mahiro on Discord). Nothing else knows it: a reply that writes the
// placeholder gets nothing put back, the value isn't masked later as one
// seen before, and a preview's warned value is told to no one.
func TestWarnedValueToldToThePageAlone(t *testing.T) {
	const mail, other = "told.only@vexmarrow.io", "previewed.only@vexmarrow.io"
	var hits []Hit
	o := Options{Personal: true, Actions: map[string]string{"EMAIL": Warn}, Seen: func(h Hit) { hits = append(hits, h) }}
	if out, n := Mask("mail "+mail, o); out != "mail "+mail || n != 0 || len(hits) != 1 {
		t.Fatalf("out %q n %d hits %+v", out, n, hits)
	}
	p := hits[0].Placeholder
	if v, ok := Value(p); !ok || v != mail {
		t.Fatalf("the page can't tell the warned value: %q %v", v, ok)
	}
	if back := Restore("you wrote "+p, false); back != "you wrote "+p {
		t.Fatalf("a warned placeholder was put back: %q", back)
	}
	if spans := knownSpans("again "+mail, Options{Personal: true}); len(spans) != 0 {
		t.Fatalf("the warned value is known as masked: %v", spans)
	}
	hits = nil
	b, _ := MaskJSON([]byte(`{"messages":[{"role":"user","content":"mail `+mail+`"}]}`), o)
	if !strings.Contains(string(b), mail) || len(hits) != 1 || hits[0].Placeholder != p {
		t.Fatalf("json %s hits %+v", b, hits)
	}
	hits = nil
	Preview("mail "+other, o)
	if len(hits) != 1 || hits[0].Action != Warn {
		t.Fatalf("preview hits %+v", hits)
	}
	if _, ok := Value(hits[0].Placeholder); ok {
		t.Fatal("a preview's warned value is remembered")
	}
}

// A kind the user set to block is masked all the same, and told as
// blocked, so the gateway holds the request back; a request that goes
// anyway goes masked.
func TestActionBlockMasks(t *testing.T) {
	const key = "sk-proj-Bl0cKq8Wm3Rt6YxN2vLp"
	var hits []Hit
	out, n := Mask("key "+key, Options{Secrets: true, Actions: map[string]string{"API_KEY": Block},
		Seen: func(h Hit) { hits = append(hits, h) }})
	if strings.Contains(out, key) || n != 1 || len(hits) != 1 || hits[0].Action != Block || hits[0].Kind != "API_KEY" {
		t.Fatalf("out %q n %d hits %+v", out, n, hits)
	}
	if v, ok := Value(hits[0].Placeholder); !ok || v != key {
		t.Fatalf("a blocked value isn't masked as any other: %q %v", v, ok)
	}
}

// A kind the user set to warn of doesn't hide the rules inside it: the
// warned value is told and goes as written, and a key or a rule of the
// user's inside it is masked all the same (#9232).
func TestActionWarnKeepsInnerMasks(t *testing.T) {
	const key = "sk-proj-Qa7mZ2xR9tLp4Vn8Kd3"
	for _, c := range []struct {
		name, in    string
		rules       []Rule
		innerAction string
		want        []string
	}{
		{
			name: "header",
			in:   "Authorization: Bearer " + key,
			want: []string{key},
		},
		{
			name: "assignment",
			in:   "The api_key=" + key + ".",
			want: []string{key},
		},
		{
			name: "query",
			in:   "https://api.example.com?api_key=Abcdefgh1234567890&access_key=Zyxwvuts9876543210",
			rules: []Rule{{Kind: "CREDENTIAL",
				Regex: `(?i)(?:api_key|access_key)=([A-Za-z0-9]{16,})`}},
			want: []string{"Abcdefgh1234567890", "Zyxwvuts9876543210"},
		},
		{
			// the reporter's own lines, as written in #9232
			name: "reporter header",
			in:   "Authorization: Bearer sk-proj-aaaaaaaaaaaaaaaaaaaa1234",
			want: []string{"sk-proj-aaaaaaaaaaaaaaaaaaaa1234"},
		},
		{
			name: "reporter assignment",
			in:   "The api_key=sk-proj-aaaaaaaaaaaaaaaaaaaa1234.",
			want: []string{"sk-proj-aaaaaaaaaaaaaaaaaaaa1234"},
		},
		{
			name: "cookie",
			in:   "Cookie: session=eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJzdWIiOiIxMjM0NTY3ODkwIiwibmFtZSI6IkpvaG4ifQ.SflKxwRJSMeKKF2QT4fwpMeJf36POk6yJV_adQssw5c",
			want: []string{"eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJzdWIiOiIxMjM0NTY3ODkwIiwibmFtZSI6IkpvaG4ifQ.SflKxwRJSMeKKF2QT4fwpMeJf36POk6yJV_adQssw5c"},
		},
		{
			name:        "block",
			in:          "Authorization: Bearer " + key,
			innerAction: Block,
			want:        []string{key},
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			var hits []Hit
			actions := map[string]string{"SECRET": Warn}
			if c.innerAction != "" {
				actions["API_KEY"] = c.innerAction
			}
			o := Options{Secrets: true, Rules: c.rules, Actions: actions,
				Seen: func(h Hit) { hits = append(hits, h) }}
			out, n := Mask(c.in, o)
			for _, w := range c.want {
				if strings.Contains(out, w) {
					t.Errorf("a value inside the warned one went as written: %q", out)
				}
			}
			if n != len(c.want) {
				t.Errorf("%d masked, want %d: %q", n, len(c.want), out)
			}
			var warned int
			for _, h := range hits {
				if h.Action == Warn {
					warned++
				}
			}
			if warned != 1 {
				t.Errorf("%d warned, want 1: %+v", warned, hits)
			}
		})
	}
}

// A value on the allow list goes as written, whole, in any case, and
// isn't told; a value it is only part of is masked.
func TestAllowLetsAValueGo(t *testing.T) {
	const mail, key = "Team.Inbox@kelvarn.io", "sk-proj-Al1oWq8Wm3Rt6YxN2vLp"
	var hits []Hit
	o := Options{Secrets: true, Personal: true, Allow: []string{"  team.inbox@KELVARN.io ", key},
		Seen: func(h Hit) { hits = append(hits, h) }}
	out, n := Mask("write "+mail+" with "+key+" or other.person@kelvarn.io", o)
	if !strings.Contains(out, mail) || !strings.Contains(out, key) || strings.Contains(out, "other.person") || n != 1 || len(hits) != 1 {
		t.Fatalf("out %q n %d hits %+v", out, n, hits)
	}
	out, _ = Mask("cc x"+mail, o)
	if strings.Contains(out, "x"+mail) {
		t.Fatalf("a value the allowed one is part of went as written: %q", out)
	}
}

// The user's Masked words win over Never mask, the safe side of two
// things the user asked for: a value on both lists is masked, and so is a
// word inside a value Never mask lets go. Never mask wins over the
// user's own rules: the value it names is the exception to the pattern.
func TestMaskedWordsWinOverAllow(t *testing.T) {
	const mail = "team.inbox@kelvarn.io"
	o := Options{Secrets: true, Personal: true, Words: []string{"build-01", "kelvarn"},
		Allow: []string{"build-01", mail, "PROJ-0001"},
		Rules: []Rule{{Kind: "TICKET", Regex: `PROJ-\d{4}`}}}
	out, _ := Mask("deploy on build-01, mail "+mail+", tickets PROJ-0001 and PROJ-0002", o)
	if strings.Contains(out, "build-01") {
		t.Errorf("a value on both lists went as written: %q", out)
	}
	if strings.Contains(out, "kelvarn") || !strings.Contains(out, "team.inbox@{{TERM_") {
		t.Errorf("a masked word inside an allowed value: %q", out)
	}
	if !strings.Contains(out, "PROJ-0001") || strings.Contains(out, "PROJ-0002") {
		t.Errorf("Never mask against the user's rule: %q", out)
	}
}

// The preview masks as Mask does and remembers nothing: its placeholders
// stand for nothing afterwards, and its values aren't masked later as
// values seen before.
func TestPreviewRemembersNothing(t *testing.T) {
	// what an earlier test (or -count's run before) masked is known, and
	// a preview of it would rightly reuse its placeholder
	Forget()
	defer Forget()
	const key = "sk-proj-Pr3vIewQ8m3Rt6YxN2vL"
	var hits []Hit
	out := Preview("key "+key, Options{Secrets: true, Seen: func(h Hit) { hits = append(hits, h) }})
	if strings.Contains(out, key) || len(hits) != 1 || !strings.Contains(out, hits[0].Placeholder) {
		t.Fatalf("out %q hits %+v", out, hits)
	}
	if _, ok := Value(hits[0].Placeholder); ok {
		t.Fatal("the preview's placeholder is remembered")
	}
	if spans := knownSpans("again "+key, Options{Secrets: true}); len(spans) != 0 {
		t.Fatalf("the preview's value is known: %v", spans)
	}
	// masked for real, the same value goes as the same placeholder
	if real, _ := Mask("key "+key, Options{Secrets: true}); real != out {
		t.Fatalf("preview %q, sent %q", out, real)
	}
}
