package gui

import (
	"cmp"
	"fmt"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/mtls"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/skydive/record"
)

// skydiveReport is the page's Diagnostic file, for a person to
// read and then send on: how Skydive is set, and what happened when, by the
// app's own record and the gateway's. What is never in it is package
// record's to hold to; what is said of the settings here is held to it too.
func skydiveReport(now time.Time, p settings.SkydivePrefs, masks bool, logs ...[]record.Line) string {
	yes := func(on bool, a, b string) string {
		if on {
			return a
		}
		return b
	}
	by := "ChatGPT's desktop model" + yes(p.Model == "fastest", ", the fastest", "")
	if p.By != "" {
		by = "another model"
		if bare := p.By[strings.Index(p.By, "/")+1:]; catalog.KnowsAsWritten(bare) { // not one the user named
			by = bare
		}
	}
	var hears [][2]string // ChatGPT's own hears for itself
	if p.By != "" {
		hears = [][2]string{{"Language spoken", cmp.Or(record.Word(p.Language), "as heard")}}
	}
	var b strings.Builder
	b.WriteString("Skydive diagnostics\n\n")
	b.WriteString(diagnostics("app"))
	for _, l := range slices.Concat([][2]string{
		{"Saved", now.Format("2006-01-02 15:04:05 -0700")},
		{"Model", by},
		{"Account", yes(p.Account == "", "whichever magpie picks", "one chosen")},
		{"Speed", cmp.Or(record.Word(p.Speed), "balanced")},
		{"Displays", yes(p.Display == 0, "all", "one chosen")},
		{"Its own window", yes(p.SeeComposer, "in the picture", "left out of the picture")},
		{"Earlier sessions", yes(p.NoMemory, "not remembered", "remembered")},
		{"Instructions", yes(p.Instructions == "", "none", "given")},
		{"Folder", yes(p.Folder == "", "none", "given")},
		{"Masking", yes(masks, "on", "off")},
	}, hears) {
		fmt.Fprintf(&b, "\n%s: %s", l[0], l[1])
	}
	b.WriteString("\n\nThere are no pictures here, nothing that was typed, said or read on the screen, and no names of accounts, apps or files.\n\n")
	all := slices.Concat(logs...)
	slices.SortStableFunc(all, func(a, b record.Line) int { return a.At.Compare(b.At) })
	if len(all) == 0 {
		b.WriteString("Nothing has happened since magpie was started.\n")
	}
	day := ""
	for _, l := range all {
		at := l.At.In(now.Location())
		if d := at.Format("2006-01-02"); d != day {
			day = d
			b.WriteString(d + "\n")
		}
		b.WriteString(at.Format("15:04:05.000") + "  " + l.Text + "\n")
	}
	return b.String()
}

// report saves it to the user's downloads and shows it there.
func (d *skydiveDesk) report(w Windows, now time.Time) (string, error) {
	s := settings.Load()
	text := skydiveReport(now, s.SkydivePrefs, s.Redact, d.session().Record.Lines(), gateway.SkydiveRecord.Lines())
	p := filepath.Join(d.saves(), "skydive-diagnostics-"+now.Format("20060102-150405")+".txt")
	if err := mtls.WriteFile(p, []byte(text), 0o600); err != nil {
		return "", err
	}
	_ = w.OpenFolder(filepath.Dir(p)) // saved either way; the path is in the answer
	return tilde(p), nil
}

func (d *skydiveDesk) reportRoute(mux *http.ServeMux, w Windows) {
	mux.HandleFunc("POST /api/skydive/diagnostics", func(rw http.ResponseWriter, r *http.Request) {
		if d.from(w, r) == nil {
			fail(rw, errSkydiveHere)
			return
		}
		p, err := d.report(w, time.Now())
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, map[string]string{"path": p})
	})
}
