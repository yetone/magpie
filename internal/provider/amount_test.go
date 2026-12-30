package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

// A number told as text is one a card can hold: strconv.ParseFloat takes
// "NaN" and "Infinity" too, which encoding/json refuses to write, with
// everything they stand among.
func TestAmountsAreNumbers(t *testing.T) {
	readers := map[string]func(any) (float64, bool){
		"number": number, "volcNum": volcNum, "zcodeNum": zcodeNum,
		"wbNum": func(v any) (float64, bool) {
			b, _ := json.Marshal(v)
			var n wbNum
			err := json.Unmarshal(b, &n)
			return float64(n), err == nil
		},
		"quota group's limit": func(v any) (float64, bool) {
			n, _, _, unlimited, err := readQuotaLimit([]byte(`{}`), fmt.Sprint(v))
			return n, err == nil && !unlimited
		},
	}
	for name, read := range readers {
		for _, v := range []any{"NaN", "nan", "Inf", "+Inf", "-Infinity", "infinity", "1e303", 1e303} {
			if n, ok := read(v); ok {
				t.Errorf("%s read %v as the amount %v", name, v, n)
			}
		}
		for v, want := range map[any]float64{"12.5": 12.5, 12.5: 12.5, "3300": 3300, 1e12: 1e12} {
			if n, ok := read(v); !ok || n != want {
				t.Errorf("%s(%v) = %v, %v; want %v", name, v, n, ok, want)
			}
		}
	}
}

// One provider's reply holding a number that can't be right leaves the
// others' cards on the page, and their balances in the history: each was
// written as one JSON value, which a NaN, an infinity or a year past 9999
// anywhere in it failed whole.
func TestOneReplysNumberIsItsOwn(t *testing.T) {
	group := QuotaGroup{Name: "Month", Used: "used", Limit: "limit"}
	reset := group
	reset.Reset = "reset"
	for _, c := range []struct {
		name, reply string
		group       *QuotaGroup
		want        string // what its own card tells: an error, or its window
	}{
		{"a balance of 1e303", `{"left":1e303}`, nil, "error"},
		{"a balance that is the word NaN", `{"left":"NaN"}`, nil, ""}, // told as the text it is
		{"used NaN", `{"left":3,"used":"NaN","limit":100}`, &group, "error"},
		{"a limit without end", `{"left":3,"used":5,"limit":"Infinity"}`, &group, "error"},
		{"a reset in microseconds", `{"left":3,"used":5,"limit":100,"reset":1900000000000000}`, &reset, "window"},
	} {
		t.Run(c.name, func(t *testing.T) {
			isolate(t)
			ForgetBalances()
			t.Cleanup(ForgetBalances)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.HasPrefix(r.URL.Path, "/bad/") {
					w.Write([]byte(c.reply))
					return
				}
				w.Write([]byte(`{"left":7.5}`))
			}))
			t.Cleanup(srv.Close)
			for _, id := range []string{"good", "bad"} {
				p := Provider{ID: id, Name: id, Chat: srv.URL + "/" + id + "/v1", Key: "sk-" + id, BalanceURL: srv.URL + "/" + id + "/balance", BalancePath: "$left"}
				if id == "bad" && c.group != nil {
					p.QuotaGroups = []QuotaGroup{*c.group}
				}
				if err := Save(p); err != nil {
					t.Fatal(err)
				}
			}
			cards := KeyBalances(context.Background())
			if len(cards) != 2 {
				t.Fatalf("%d cards, want 2: %+v", len(cards), cards)
			}
			if _, err := json.Marshal(cards); err != nil {
				t.Errorf("the page's cards can't be written: %v", err)
			}
			for _, q := range cards {
				switch {
				case q.Provider == "good" && q.Balance != "$7.50":
					t.Errorf("the other provider's card: %+v", q)
				case q.Provider == "bad" && c.want == "window" && (len(q.Windows) != 1 || q.Windows[0].Used != 5 || q.Windows[0].ResetsAt != nil):
					t.Errorf("the window with no time to say: %q %+v", q.Error, q.Windows)
				case q.Provider == "bad" && c.want == "error" && q.Error == "":
					t.Errorf("nothing said of the number: %+v", q)
				}
			}
			if b, _ := os.ReadFile(balanceHistPath()); !strings.Contains(string(b), `"good`) {
				t.Errorf("the other provider's balance isn't in the history: %.200s", b)
			}
		})
	}
}

// Points kept by an older magpie may hold any float64: their trend is
// written with the page's other cards all the same.
func TestTrendOfHugeBalances(t *testing.T) {
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	for _, top := range []float64{1e303, 1e305, math.MaxFloat64} {
		var pts []BalancePoint
		for i := range 40 {
			pts = append(pts, BalancePoint{At: now.Add(time.Duration(i-40) * 2 * time.Hour), Amount: top * (1 - float64(i)/100)})
		}
		tr := balanceTrend(pts, now)
		if tr == nil || len(tr.Points) != len(pts) {
			t.Fatalf("%g: no trend", top)
		}
		if _, err := json.Marshal(tr); err != nil {
			t.Errorf("%g: %v", top, err)
		}
	}
	// a line all but level meets zero past what a Duration holds
	var pts []BalancePoint
	for i := range 40 {
		pts = append(pts, BalancePoint{At: now.Add(time.Duration(i-40) * 2 * time.Hour), Amount: 1e9 - float64(i)/100})
	}
	if tr := balanceTrend(pts, now); tr == nil || tr.RunsOut != nil {
		t.Errorf("a balance that lasts for ages runs out: %+v", tr)
	}
}

// What a reply told of an account's windows goes onto the same cards: a
// reset past the year 9999 is one with no time to say there too.
func TestHeardLimitsCanBeWritten(t *testing.T) {
	isolate(t)
	const far = 1_800_000_000_000_000 // seconds, told in microseconds
	defer func() { claudeUsage.Lock(); claudeUsage.m = nil; claudeUsage.Unlock() }()
	NoteClaudeLimits("kev@example.com", []ClaudeLimit{{Kind: "five_hour", Used: 0.42, ResetsAt: far}, {Kind: "seven_day", Used: 1e307}})
	claudeUsage.Lock()
	ws := claudeUsage.m["kev@example.com"].ws
	claudeUsage.Unlock()
	if len(ws) != 1 || ws[0].Used != 42 || ws[0].ResetsAt != nil {
		t.Errorf("claude: %+v", ws)
	}
	if _, err := json.Marshal(ws); err != nil {
		t.Errorf("claude: %v", err)
	}

	ws = heardWindows([]QuotaWindow{{Name: "5 hours", Used: 5, Span: 5 * time.Hour}}, []CodexLimit{{Used: 7, Span: 5 * time.Hour, Resets: time.Unix(far, 0)}}, time.Now())
	if len(ws) != 1 || ws[0].Used != 7 || ws[0].ResetsAt != nil {
		t.Errorf("codex: %+v", ws)
	}
	if _, err := json.Marshal(ws); err != nil {
		t.Errorf("codex: %v", err)
	}
}
