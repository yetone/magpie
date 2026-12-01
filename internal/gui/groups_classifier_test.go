package gui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
)

// #1929 (versun): a group whose classifier couldn't say the last time it
// was asked says why on the Routing page's card, rather than only in each
// request's details while its rules with an intent quietly never match. A
// group whose classifier answered, or that has none, says nothing.
func TestGroupsSayAClassifierThatFailed(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	for _, id := range []string{"a", "b"} {
		if err := provider.Save(provider.Provider{ID: id, Name: id, Key: "k" + id, Chat: "http://127.0.0.1:1/v1", Models: []string{"m"}}); err != nil {
			t.Fatal(err)
		}
	}
	// MLX-Serve's own words, its decision model asked as a chat model
	const why = `b/m: This is a typed-decision model; it cannot serve chat/text requests. Use POST /v1/decisions instead.`
	at := time.Now().Add(-time.Minute).Truncate(time.Second)
	was := classifierFailure
	t.Cleanup(func() { classifierFailure = was })
	classifierFailure = func(group, model string) (string, time.Time, bool) {
		if group == "intent" && model == "b/m" {
			return why, at, true
		}
		return "", time.Time{}, false
	}
	for _, g := range []provider.Group{
		{ID: "intent", Name: "Intent", Members: []string{"a/m", "b/m"}, Classifier: "b/m", Rules: []provider.Rule{{Use: "b/m", Intent: "planning"}}},
		{ID: "fine", Name: "Fine", Members: []string{"a/m", "b/m"}, Classifier: "a/m", Rules: []provider.Rule{{Use: "b/m", Intent: "planning"}}},
		{ID: "plain", Name: "Plain", Members: []string{"a/m", "b/m"}},
	} {
		if err := provider.SaveGroup(g); err != nil {
			t.Fatal(err)
		}
	}
	b, _ := json.Marshal(groupsState())
	var st struct {
		Groups []struct {
			ID               string `json:"id"`
			ClassifierFailed *struct {
				Error string    `json:"error"`
				At    time.Time `json:"at"`
			} `json:"classifierFailed"`
		} `json:"groups"`
	}
	if err := json.Unmarshal(b, &st); err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, g := range st.Groups {
		switch g.ID {
		case "intent":
			seen++
			if g.ClassifierFailed == nil || g.ClassifierFailed.Error != why || !g.ClassifierFailed.At.Equal(at) {
				t.Fatalf("the failing classifier's group: %+v", g.ClassifierFailed)
			}
		case "fine", "plain":
			seen++
			if g.ClassifierFailed != nil {
				t.Fatalf("%s: %+v", g.ID, g.ClassifierFailed)
			}
		}
	}
	if seen != 3 {
		t.Fatalf("groups: %s", b)
	}
	if strings.Count(string(b), `"classifierFailed"`) != 1 {
		t.Fatalf("classifierFailed sent for a group it isn't for: %s", b)
	}
}

// A group with a classifier says how long it kept the week's turns
// waiting, read from the gateway's file of them (gateway.GroupDeciding);
// one never asked in the week, or with no classifier, says nothing.
func TestGroupsSayHowLongDeciding(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	for _, id := range []string{"a", "b"} {
		if err := provider.Save(provider.Provider{ID: id, Name: id, Key: "k" + id, Chat: "http://127.0.0.1:1/v1", Models: []string{"m"}}); err != nil {
			t.Fatal(err)
		}
	}
	for _, g := range []provider.Group{
		{ID: "smart", Name: "Smart", Members: []string{"a/m", "b/m"}, Classifier: "b/m", Rules: []provider.Rule{{Use: "b/m", Intent: "planning"}}},
		{ID: "idle", Name: "Idle", Members: []string{"a/m", "b/m"}, Classifier: "a/m", Rules: []provider.Rule{{Use: "b/m", Intent: "planning"}}},
		{ID: "plain", Name: "Plain", Members: []string{"a/m", "b/m"}},
	} {
		if err := provider.SaveGroup(g); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now().Unix()
	// smart's three turns, and idle's one of two weeks ago; plain's, from
	// when it had a classifier, isn't said with none
	file := `{"smart":[{"t":` + itoa(now-60) + `,"ms":300},{"t":` + itoa(now-30) + `,"ms":500},{"t":` + itoa(now) + `,"ms":2400}],` +
		`"idle":[{"t":` + itoa(now-14*86400) + `,"ms":900}],"plain":[{"t":` + itoa(now) + `,"ms":700}]}`
	if err := os.MkdirAll(gateway.HistoryDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(gateway.HistoryDir(), "deciding.json"), []byte(file), 0o600); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(groupsState())
	var st struct {
		Groups []struct {
			ID       string            `json:"id"`
			Deciding *gateway.Deciding `json:"deciding"`
		} `json:"groups"`
	}
	if err := json.Unmarshal(b, &st); err != nil {
		t.Fatal(err)
	}
	for _, g := range st.Groups {
		want := (*gateway.Deciding)(nil)
		if g.ID == "smart" {
			want = &gateway.Deciding{Turns: 3, Median: 500, P95: 2400}
		}
		if (g.Deciding == nil) != (want == nil) || want != nil && *g.Deciding != *want {
			t.Fatalf("%s: %+v, want %+v (%s)", g.ID, g.Deciding, want, b)
		}
	}
}

// A routed group's card says how often each member's answers were
// corrected over the week, the most answered first; a group that doesn't
// route by rules, and turns before the week, say nothing.
func TestGroupsSayHowOftenCorrected(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	for _, id := range []string{"a", "b"} {
		if err := provider.Save(provider.Provider{ID: id, Name: id, Key: "k" + id, Chat: "http://127.0.0.1:1/v1", Models: []string{"m"}}); err != nil {
			t.Fatal(err)
		}
	}
	for _, g := range []provider.Group{
		{ID: "ruled", Name: "Ruled", Members: []string{"a/m", "b/m"}, Rules: []provider.Rule{{Use: "b/m", Tokens: 50_000}}},
		{ID: "old", Name: "Old", Members: []string{"a/m", "b/m"}, Rules: []provider.Rule{{Use: "b/m", Tokens: 50_000}}},
		{ID: "plain", Name: "Plain", Members: []string{"a/m", "b/m"}},
	} {
		if err := provider.SaveGroup(g); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now().Unix()
	file := `{"ruled":[{"t":` + itoa(now-90) + `,"m":"b/m"},{"t":` + itoa(now-60) + `,"m":"a/m","c":true},{"t":` + itoa(now-30) + `,"m":"a/m"},{"t":` + itoa(now) + `,"m":"a/m","c":true}],` +
		`"old":[{"t":` + itoa(now-14*86400) + `,"m":"a/m","c":true}],"plain":[{"t":` + itoa(now) + `,"m":"a/m"}]}`
	if err := os.MkdirAll(gateway.HistoryDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(gateway.HistoryDir(), "corrections.json"), []byte(file), 0o600); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(groupsState())
	var st struct {
		Groups []struct {
			ID          string              `json:"id"`
			Corrections []gateway.Corrected `json:"corrections"`
		} `json:"groups"`
	}
	if err := json.Unmarshal(b, &st); err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, g := range st.Groups {
		var want []gateway.Corrected
		if g.ID == "ruled" {
			want = []gateway.Corrected{{Member: "a/m", Turns: 3, Corrected: 2}, {Member: "b/m", Turns: 1}}
		}
		if !slices.Equal(g.Corrections, want) {
			t.Fatalf("%s: %+v, want %+v (%s)", g.ID, g.Corrections, want, b)
		}
		seen++
	}
	if seen < 3 {
		t.Fatalf("%d groups: %s", seen, b)
	}
}

// A routed group's card says how its turns moved within them over the
// week; a group whose turns never moved, and one that doesn't route by
// rules, say nothing.
func TestGroupsSayHowTurnsMoved(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	for _, id := range []string{"a", "b"} {
		if err := provider.Save(provider.Provider{ID: id, Name: id, Key: "k" + id, Chat: "http://127.0.0.1:1/v1", Models: []string{"m"}}); err != nil {
			t.Fatal(err)
		}
	}
	for _, g := range []provider.Group{
		{ID: "ruled", Name: "Ruled", Members: []string{"a/m", "b/m"}, Rules: []provider.Rule{{Use: "b/m", Tokens: 50_000}}},
		{ID: "still", Name: "Still", Members: []string{"a/m", "b/m"}, Rules: []provider.Rule{{Use: "b/m", Tokens: 50_000}}},
		{ID: "plain", Name: "Plain", Members: []string{"a/m", "b/m"}},
	} {
		if err := provider.SaveGroup(g); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now().Unix()
	file := `{"ruled":[{"t":` + itoa(now-90) + `,"n":4},{"t":` + itoa(now-60) + `,"n":8,"u":2,"d":5},{"t":` + itoa(now) + `,"n":6,"u":3}],` +
		`"still":[{"t":` + itoa(now) + `,"n":3}],"plain":[{"t":` + itoa(now) + `,"n":3,"u":1}]}`
	if err := os.MkdirAll(gateway.HistoryDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(gateway.HistoryDir(), "moves.json"), []byte(file), 0o600); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(groupsState())
	var st struct {
		Groups []struct {
			ID    string         `json:"id"`
			Moves *gateway.Moves `json:"moves"`
		} `json:"groups"`
	}
	if err := json.Unmarshal(b, &st); err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, g := range st.Groups {
		var want *gateway.Moves
		if g.ID == "ruled" {
			want = &gateway.Moves{Turns: 3, Up: 2, Down: 1, UpFor: 3, UpP95: 4, Back: 1}
		}
		if (g.Moves == nil) != (want == nil) || g.Moves != nil && *g.Moves != *want {
			t.Fatalf("%s: %+v, want %+v (%s)", g.ID, g.Moves, want, b)
		}
		seen++
	}
	if seen < 3 {
		t.Fatalf("%d groups: %s", seen, b)
	}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }
