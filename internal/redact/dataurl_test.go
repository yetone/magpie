package redact

import (
	"strings"
	"testing"
)

// Any string that started with "data:" went to the vendor as written, as
// if it were a file's encoded data: a tool's output of a stream's events,
// or a line the user wrote, kept its email, phone number and key. Only a
// base64 data: URL is kept now.
func TestDataPrefixIsNotAnExemption(t *testing.T) {
	const (
		mail = "zoe.lin@kelvarn.io"
		key  = "sk-proj-Da7aPr3f1xQm9Wt4Ry2Lk8Vn"
	)
	o := Options{Secrets: true, Personal: true}
	img := "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAA+k5zM7Md7tM9ehxd51xF/isvM9=="
	body := `{"messages":[` +
		`{"role":"user","content":"data: mail ` + mail + `"},` +
		`{"role":"assistant","content":[{"type":"tool_use","id":"toolu_1","name":"Bash","input":{"command":"curl -N https://api.example.com/stream"}}]},` +
		`{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_1","content":"data: {\"email\":\"` + mail + `\",\"key\":\"` + key + `\"}\n\ndata: [DONE]"},` +
		`{"type":"image","source":{"type":"url","url":"` + img + `"}}]}]}`
	out, _ := MaskJSON([]byte(body), o)
	for _, v := range []string{mail, key} {
		if strings.Contains(string(out), v) {
			t.Errorf("%q went out as written:\n%s", v, out)
		}
	}
	if !strings.Contains(string(out), img) {
		t.Errorf("a base64 data: URL was changed:\n%s", out)
	}

	// the archive's scrub the same
	scrubbed := ScrubJSON([]byte(`{"out":"data: {\"key\":\"` + key + `\"}","img":"` + img + `"}`))
	if strings.Contains(string(scrubbed), key) || !strings.Contains(string(scrubbed), img) {
		t.Errorf("scrub: %s", scrubbed)
	}
}

func TestDataURL(t *testing.T) {
	for s, want := range map[string]bool{
		"data:image/png;base64,iVBORw0KGgo=":      true,
		"data:image/jpeg;base64,/9j/4AAQSkZJRg-_": true,
		"data:;base64,":                          true,
		"data: {\"email\":\"a@b.co\"}":           false,
		"data:image/png;base64,iVBOR w0":         false,
		"data:text/plain,13800138000":            false,
		"data:image/png;base64,abc\nmail a@b.co": false,
		"data:image/png;base64":                  false,
		"xdata:image/png;base64,iVBORw0KGgo=":    false,
		"data:image/svg+xml;utf8,<svg></svg>":    false,
	} {
		if dataURL(s) != want || dataURL([]byte(s)) != want {
			t.Errorf("dataURL(%q) = %v, want %v", s, !want, want)
		}
	}
}
