package agent

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// almaSettingsBody is settings shaped as a real Alma's answer: 12 KB, 37
// sections of ~350 members five deep, chat's default model among them.
func almaSettingsBody(model string) string {
	var b strings.Builder
	b.WriteString(`{"chat":{"defaultModel":` + model)
	for i := range 21 {
		fmt.Fprintf(&b, `,"opt%d":{"on":true,"n":%d,"name":"chat option %d"}`, i, i, i)
	}
	b.WriteString(`}`)
	for s := range 36 {
		fmt.Fprintf(&b, `,"section%d":{"enabled":true,"items":[`, s)
		for i := range 3 {
			if i > 0 {
				b.WriteString(",")
			}
			fmt.Fprintf(&b, `{"id":"item-%d-%d","label":"An item of section %d","tags":["a","b"],"deep":{"x":{"y":%d}}}`, s, i, s, i)
		}
		b.WriteString(`],"note":"` + strings.Repeat("settings text ", 6) + `"}`)
	}
	b.WriteString(`}`)
	return b.String()
}

// The default model is read from settings as almaDefault reads it from
// their whole decode, for every shape Alma could answer.
func TestAlmaDefaultOfAsDecoded(t *testing.T) {
	for _, body := range []string{
		``, ` `, `null`, `{}`, `{"chat":null}`, `{"chat":"x"}`, `{"chat":[]}`, `{"chat":{}}`,
		`{"chat":{"defaultModel":null}}`, `{"chat":{"defaultModel":3}}`, `{"chat":{"defaultModel":"mg:gpt-5.5"}}`,
		`{"Chat":{"defaultModel":"case"}}`, `{"chat":{"DefaultModel":"case"}}`,
		`{"chat":{"defaultModel":"a"},"chat":{"defaultModel":"b"}}`, `{"chat":{"defaultModel":"é\n"}}`,
		`[]`, `"s"`, `{"chat":`, `{"chat":{"defaultModel":"x"}} trailing`,
		almaSettingsBody(`"mg:claude-opus-5"`),
	} {
		var want string
		var s map[string]any
		wantErr := false
		if strings.TrimSpace(body) != "" {
			wantErr = json.Unmarshal([]byte(body), &s) != nil
		}
		if !wantErr {
			want = almaDefault(s)
		}
		got, err := almaDefaultOf([]byte(body))
		if (err != nil) != wantErr || got != want {
			t.Errorf("%.60s: %q %v, want %q (error %v)", body, got, err, want, wantErr)
		}
	}
}

// What Drift asks of Alma's model on every poll reads Alma's settings
// once while their answer stays the same, a new answer again; a look at
// the answer kept allocates next to nothing where decoding it whole made
// ~1,000 allocations.
func TestAlmaDefaultSeenDecodeOnce(t *testing.T) {
	var mu sync.Mutex
	model := `"mg:gpt-5.4"`
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		mu.Lock()
		m := model
		mu.Unlock()
		rw.Write([]byte(almaSettingsBody(m)))
	}))
	t.Cleanup(srv.Close)
	oldAPI, oldFor := almaAPI, almaReadFor
	almaAPI, almaReadFor = srv.URL, time.Minute
	t.Cleanup(func() { almaAPI, almaReadFor = oldAPI, oldFor })
	almaRead.Lock()
	almaRead.at, almaRead.body = nil, nil
	almaRead.Unlock()

	if v, err := almaDefaultSeen(); err != nil || v != "mg:gpt-5.4" {
		t.Fatal(v, err)
	}
	if n := leastAllocs(20, func() {
		if v, err := almaDefaultSeen(); err != nil || v != "mg:gpt-5.4" {
			t.Fatal(v, err)
		}
	}); n > 2 {
		t.Errorf("a look at the answer kept allocates %v times", n)
	}
	// asked again past the time an answer is kept: the same bytes are
	// not read again, and a change is
	almaReadFor = 0
	if v, err := almaDefaultSeen(); err != nil || v != "mg:gpt-5.4" {
		t.Fatal(v, err)
	}
	mu.Lock()
	model = `"mg:gpt-5.5"`
	mu.Unlock()
	if v, err := almaDefaultSeen(); err != nil || v != "mg:gpt-5.5" {
		t.Fatalf("after a change: %q %v", v, err)
	}
}

// BenchmarkAlmaDefault is a Drift poll's read of Alma's model from the
// settings answer kept: all of them decoded (before) or the one member
// read once (now).
func BenchmarkAlmaDefault(b *testing.B) {
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		rw.Write([]byte(almaSettingsBody(`"mg:gpt-5.5"`)))
	}))
	b.Cleanup(srv.Close)
	oldAPI, oldFor := almaAPI, almaReadFor
	almaAPI, almaReadFor = srv.URL, time.Hour
	b.Cleanup(func() { almaAPI, almaReadFor = oldAPI, oldFor })
	b.Run("whole", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			s, err := almaSettingsSeen()
			if err != nil || almaDefault(s) != "mg:gpt-5.5" {
				b.Fatal(err)
			}
		}
	})
	b.Run("seen", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if v, err := almaDefaultSeen(); err != nil || v != "mg:gpt-5.5" {
				b.Fatal(v, err)
			}
		}
	})
}
