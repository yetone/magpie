package provider

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

// What a Remote magpie's answer about its usage means (#6211): the key may
// not see it there, the magpie there is too old, the computer isn't
// reached; each its own error, since each has its own way out. The first
// key that may is the one used, and one that may not outweighs one that
// isn't taken there at all.
func TestRemoteUsageAnswers(t *testing.T) {
	const good = `{"computer":"c1","name":"Studio","from":"2026-12-01","to":"2026-12-02","days":[]}`
	type said struct {
		code int
		body string
	}
	off := said{403, `{"error":{"message":"no","code":"` + KeyUsageCode + `"}}`}
	readOnly := said{403, `{"error":{"message":"no","code":"` + KeyReadOnlyCode + `"}}`}
	for name, c := range map[string]struct {
		keys  map[string]said
		want  error
		words string
		asked []string
	}{
		"may":               {map[string]said{"k1": {200, good}}, nil, "", []string{"k1"}},
		"off":               {map[string]said{"k1": off, "k2": off}, ErrRemoteUsageOff, "", []string{"k1", "k2"}},
		"the second may":    {map[string]said{"k1": off, "k2": {200, good}}, nil, "", []string{"k1", "k2"}},
		"read-only":         {map[string]said{"k1": readOnly}, ErrRemoteUsageOff, "", []string{"k1"}},
		"off, then unknown": {map[string]said{"k1": off, "k2": {401, `{}`}}, ErrRemoteUsageOff, "", []string{"k1", "k2"}},
		"unknown, then off": {map[string]said{"k1": {401, `{}`}, "k2": off}, ErrRemoteUsageOff, "", []string{"k1", "k2"}},
		"unknown":           {map[string]said{"k1": {401, `{}`}}, nil, errRemoteKey, []string{"k1"}},
		"older":             {map[string]said{"k1": {404, "404 page not found"}, "k2": {200, good}}, ErrRemoteUsageOld, "", []string{"k1"}},
		"older, by method":  {map[string]said{"k1": {405, ""}}, ErrRemoteUsageOld, "", []string{"k1"}},
		"another page":      {map[string]said{"k1": {200, "<html>hello</html>"}}, ErrRemoteUsageOld, "", []string{"k1"}},
		"another answer":    {map[string]said{"k1": {200, `{"object":"list","data":[]}`}}, ErrRemoteUsageOld, "", []string{"k1"}},
		"not shared":        {map[string]said{"k1": {403, `{"error":{"message":"this magpie isn't shared on the local network"}}`}}, nil, errRemoteNotShared, []string{"k1"}},
		"broken":            {map[string]said{"k1": {502, "bad gateway"}}, nil, "502", []string{"k1"}},
	} {
		t.Run(name, func(t *testing.T) {
			var asked []string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				k := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
				asked = append(asked, k)
				if r.URL.Path != RemoteUsagePath || r.URL.RawQuery != "from=2026-12-01&to=2026-12-02" {
					t.Errorf("asked %s", r.URL)
				}
				w.WriteHeader(c.keys[k].code)
				w.Write([]byte(c.keys[k].body))
			}))
			defer srv.Close()
			p := Provider{ID: "studio", Name: "Studio", Preset: RemoteMagpiePreset, Anthropic: srv.URL, Key: "k1"}
			if len(c.keys) > 1 {
				p.Keys = []KeyAccount{{Key: "k1"}, {Key: "k2"}}
			}
			b, err := RemoteUsage(t.Context(), p, "2026-12-01", "2026-12-02")
			switch {
			case c.want == nil && c.words == "":
				if err != nil || string(b) != good {
					t.Errorf("%s %v", b, err)
				}
			case c.want != nil && !errors.Is(err, c.want), c.words != "" && (err == nil || !strings.Contains(err.Error(), c.words)), b != nil:
				t.Errorf("%s %v, want %v %s", b, err, c.want, c.words)
			}
			if !slices.Equal(asked, c.asked) {
				t.Errorf("asked with %v, want %v", asked, c.asked)
			}
		})
	}
	srv := httptest.NewServer(http.NotFoundHandler())
	srv.Close()
	if _, err := RemoteUsage(t.Context(), Provider{ID: "studio", Name: "Studio", Preset: RemoteMagpiePreset, Anthropic: srv.URL, Key: "k1", Keys: []KeyAccount{{Key: "k2"}}}, "2026-12-01", "2026-12-02"); !errors.Is(err, ErrRemoteUsageAway) {
		t.Errorf("a computer that is off: %v", err)
	}
	if _, err := RemoteUsage(t.Context(), Provider{ID: "x", Name: "X", Anthropic: srv.URL, Key: "k1"}, "2026-12-01", "2026-12-02"); err == nil || errors.Is(err, ErrRemoteUsageAway) {
		t.Errorf("a provider that isn't a magpie was asked: %v", err)
	}
}
