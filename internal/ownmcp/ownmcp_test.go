package ownmcp

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/browsermcp"
	"github.com/yetone/magpie/internal/localkey"
	"github.com/yetone/magpie/internal/mcprelay"
	"github.com/yetone/magpie/internal/settings"
)

// home is a new home folder's place for magpie's settings, with what is
// given in settings.json and local-key ("" for no such file).
func home(t *testing.T, set, key string) string {
	t.Helper()
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("XDG_CONFIG_HOME", "")
	dir := configDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, s := range map[string]string{"settings.json": set, "local-key": key} {
		if s != "" {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(s), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	return dir
}

// gateway answers as the gateway's MCP servers do, in each way they have,
// and keeps what it was sent.
type gateway struct {
	mu   sync.Mutex
	sent []string
}

// take is what it was sent since the last take.
func (g *gateway) take() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	sent := g.sent
	g.sent = nil
	return sent
}

var madeUp = regexp.MustCompile(`stdio-[0-9a-f]{16}|[0-9a-f]{8}-[0-9a-f-]{27}|[0-9a-f]{32,}`)

func (g *gateway) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	var fields []string
	for k, v := range r.Header {
		if k != "Accept-Encoding" && k != "Connection" {
			fields = append(fields, k+": "+strings.Join(v, ","))
		}
	}
	slices.Sort(fields)
	g.mu.Lock()
	g.sent = append(g.sent, madeUp.ReplaceAllString(fmt.Sprintf("%s %s %q %s", r.Method, r.URL, fields, b), "MADE-UP"))
	g.mu.Unlock()
	is := func(s string) bool { return bytes.Contains(b, []byte(s)) }
	switch {
	case is(`"initialize"`):
		w.Header().Set(mcprelay.SessionHeader, "given")
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":"2025-06-18"}}`)
	case is(`"notifications/`):
		w.WriteHeader(http.StatusAccepted)
	case is(`"refused"`):
		http.Error(w, "not with that key", http.StatusUnauthorized)
	case is(`"broken"`):
		http.Error(w, "it broke", http.StatusInternalServerError)
	case is(`"tools/call"`):
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "event: message\ndata: {\"jsonrpc\":\"2.0\",\"method\":\"notifications/progress\",\"params\":{\"progress\":1}}\n\n")
		w.(http.Flusher).Flush()
		io.WriteString(w, "data: {\"jsonrpc\":\"2.0\",\"id\":3,\"result\":{\"content\":[{\"type\":\"text\",\"text\":\"done\"}]}}\n\n")
	default:
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, "{\"jsonrpc\":\"2.0\",\n \"id\":2, \"result\":{\"tools\":[]}}\n")
	}
}

const talk = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","clientInfo":{"name":"an agent","version":"1"}}}
{"jsonrpc":"2.0","method":"notifications/initialized"}
{"jsonrpc":"2.0","id":2,"method":"tools/list"}

not a message
{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"x","arguments":{"path":"a.png"}}}
{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"refused"}}
{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"broken"}}
`

// differ tells of the lines only one of the two has.
func differ(t *testing.T, does string, small, magpie []string) {
	t.Helper()
	for _, l := range small {
		if !slices.Contains(magpie, l) {
			t.Errorf("%s, and magpie doesn't: %s", does, l)
		}
	}
	for _, l := range magpie {
		if !slices.Contains(small, l) {
			t.Errorf("magpie %s, and it doesn't: %s", does, l)
		}
	}
	if len(small) != len(magpie) {
		t.Errorf("%s %d lines, magpie %d", does, len(small), len(magpie))
	}
}

// Each server sends the gateway the same requests, and its agent the same
// answers, whichever of the two programs it runs in.
func TestSameAsInMagpie(t *testing.T) {
	g := &gateway{}
	srv := httptest.NewServer(g)
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	port, _ := strconv.Atoi(u.Port())
	dir := home(t, fmt.Sprintf(`{"port":%d}`, port), "")
	t.Setenv("MAGPIE_GATEWAY", srv.URL)
	wd := t.TempDir()
	for _, name := range mcprelay.Names {
		t.Run(name, func(t *testing.T) {
			lines := func(run func(io.Reader, io.Writer) error) (said, sent []string) {
				g.take()
				in, w := io.Pipe()
				go func() {
					// one at a time: calls are answered in any order
					for _, l := range strings.SplitAfter(talk, "\n") {
						io.WriteString(w, l)
						time.Sleep(30 * time.Millisecond)
					}
					w.Close()
				}()
				var out bytes.Buffer
				if err := run(in, &out); err != nil {
					t.Error(err)
				}
				said, sent = strings.SplitAfter(out.String(), "\n"), g.take()
				slices.Sort(said)
				slices.Sort(sent)
				return said, sent
			}
			said, sent := lines(func(in io.Reader, out io.Writer) error { return browsermcp.Serve(name)(in, out, wd) })
			if len(sent) < 6 || len(said) < 5 {
				t.Fatalf("magpie sent %d and said %d", len(sent), len(said))
			}
			small, smallSent := lines(func(in io.Reader, out io.Writer) error {
				port, _, err := saved(dir)
				if err != nil {
					return err
				}
				ok, err := mcprelay.Serve(name, in, out, wd, with(dir, port))
				if !ok {
					t.Error("no such server")
				}
				return err
			})
			differ(t, "says", small, said)
			differ(t, "sends", smallSent, sent)
		})
	}
}

func TestSettingsAsMagpieReadsThem(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows carries no small program, and keeps the settings in %APPDATA%")
	}
	for _, set := range []string{
		"", "{}", "null", `{"port":4567}`, `{"port":0}`, `{"port":80}`, `{"port":70000}`, `{"port":-1}`, "\xef\xbb\xbf" + `{"port":4568,"localKey":true}`,
		`{"localKey":true,"port":65535,"theme":"dark"}`, `{"Port":4569}`,
	} {
		dir := home(t, set, "")
		port, asks, err := saved(dir)
		if err != nil {
			t.Errorf("%q: %v", set, err)
			continue
		}
		s := settings.Load()
		if want := "127.0.0.1:" + strconv.Itoa(port); settings.SavedAddr() != want || s.LocalKey != asks {
			t.Errorf("%q: %s and %v, magpie has %s and %v", set, want, asks, settings.SavedAddr(), s.LocalKey)
		}
	}
	if dir := home(t, "", ""); dir != settings.Dir() {
		t.Errorf("%s, magpie has %s", dir, settings.Dir())
	}
	home(t, "", "")
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if configDir() != settings.Dir() {
		t.Errorf("%s, magpie has %s", configDir(), settings.Dir())
	}
}

// Settings that can't be read aren't taken for none: magpie has the last
// good ones.
func TestOddSettingsAreLeftToMagpie(t *testing.T) {
	for _, set := range []string{"{", " ", `{"port":"4567"}`, `[]`, strings.Repeat("\x00", 40)} {
		if port, _, err := saved(home(t, set, "")); err == nil {
			t.Errorf("%q read as port %d", set, port)
		}
	}
	dir := home(t, "", "")
	if err := os.Mkdir(filepath.Join(dir, "settings.json"), 0o700); err != nil {
		t.Fatal(err)
	}
	if port, _, err := saved(dir); err == nil {
		t.Errorf("settings it can't read taken for port %d", port)
	}
}

func TestKeySent(t *testing.T) {
	made := localkey.Prefix + strings.Repeat("a", 43)
	for _, c := range []struct{ set, key, want string }{
		{"", "", localkey.Open},
		{"", made, localkey.Open},
		{`{"localKey":false}`, made, localkey.Open},
		{`{"localKey":true}`, made + "\n", made},
		{`{"localKey":true}`, "", localkey.Open},
		{"{", made, made},
		{"{", "", localkey.Open},
	} {
		if got := key(home(t, c.set, c.key)); got != c.want {
			t.Errorf("settings %q, key %q: sends %q, want %q", c.set, c.key, got, c.want)
		}
	}
}

// A gateway that asks for the key all the same, as one that can't read its
// settings does, is asked once more with it.
func TestTurnedAwayAskedAgainWithTheKey(t *testing.T) {
	made := localkey.Prefix + strings.Repeat("b", 43)
	var mu sync.Mutex // guards keys
	var keys []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		k := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		mu.Lock()
		keys = append(keys, k)
		mu.Unlock()
		if k != made {
			http.Error(w, "a key is needed", http.StatusUnauthorized)
			return
		}
		w.Write(b)
	}))
	defer srv.Close()
	for _, c := range []struct {
		key  string
		sent string
		want int
		n    int
	}{{made, localkey.Open, 200, 2}, {"", localkey.Open, 401, 1}, {made, "wrong", 401, 1}} {
		mu.Lock()
		keys = nil
		mu.Unlock()
		dir := home(t, "", c.key)
		header := map[string]string{"Authorization": "Bearer " + c.sent}
		reply, err := with(dir, 1).Ask(10*time.Second)(t.Context(), srv.URL, header, []byte("hello"))
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(reply.Body)
		reply.Body.Close()
		mu.Lock()
		asked := keys
		mu.Unlock()
		if reply.Status != c.want || len(asked) != c.n || c.want == 200 && string(b) != "hello" {
			t.Errorf("key %q, sent %q: %d %q after %q", c.key, c.sent, reply.Status, b, asked)
		}
		if got := header["Authorization"]; got != "Bearer "+c.sent {
			t.Errorf("the header it was given now says %q", got)
		}
	}
}

func TestRunsByNameOnly(t *testing.T) {
	home(t, "", "")
	for _, args := range [][]string{nil, {"image"}, {"memory", "--x"}} {
		if err := Run(args); err == nil {
			t.Errorf("%q ran", args)
		}
	}
}
