package library

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/edit"
)

// codexConfig is a Codex config.toml with n trusted projects and extra
// text after them.
func codexConfig(n int, extra string) []byte {
	var b strings.Builder
	b.WriteString("model = \"m\"\n[plugins.\"a@m\"]\nenabled = false\n[marketplaces.m]\nsource = \"/s\"\n")
	for i := 0; i < n; i++ {
		lvl := "trusted"
		if i%7 == 0 {
			lvl = "untrusted"
		}
		fmt.Fprintf(&b, "\n[projects.\"/w/p-%05d\"]\ntrust_level = %q\n", i, lvl)
		if i%50 == 0 {
			fmt.Fprintf(&b, "[projects.\"/w/p-%05d\".notes]\nx = 1\n", i)
		}
	}
	b.WriteString(extra)
	return []byte(b.String())
}

// TestReadCodexConfAsWhole: a config with many projects, read a batch of
// them at a time, says what decoding it whole says, a broken one too.
func TestReadCodexConfAsWhole(t *testing.T) {
	cases := map[string][]byte{
		"many":            codexConfig(1000, ""),
		"few":             codexConfig(20, ""),
		"plugins after":   codexConfig(400, "\n[plugins.\"b@m\"]\nenabled = true\n"),
		"project twice":   codexConfig(400, "\n[projects.\"/w/p-00003\"]\ntrust_level = \"trusted\"\n"),
		"key twice":       codexConfig(400, "\n[plugins.\"a@m\"]\nenabled = true\n"),
		"bare projects":   codexConfig(400, "\n[projects]\nx = 1\n"),
		"dotted projects": append([]byte("projects.\"/z\".trust_level = \"trusted\"\n"), codexConfig(400, "")...),
		"not toml":        codexConfig(400, "\n[[[\n"),
		"bom":             append([]byte("\xef\xbb\xbf"), codexConfig(400, "")...),
	}
	for name, raw := range cases {
		var want codexConf
		wantOK := edit.UnmarshalTOML(raw, &want) == nil
		if !wantOK {
			want = codexConf{}
		}
		got, ok := readCodexConf(raw)
		if ok != wantOK || !reflect.DeepEqual(got, want) {
			t.Errorf("%s: parsed %v, %d projects; whole: %v, %d projects", name, ok, len(got.Projects), wantOK, len(want.Projects))
		}
	}
	if got, _ := readCodexConf(cases["many"]); len(got.Projects) != 1000 || got.Projects["/w/p-00007"].TrustLevel != "untrusted" || got.Plugins["a@m"].Enabled == nil {
		t.Errorf("many: %d projects, p-00007 %+v, plugins %v", len(got.Projects), got.Projects["/w/p-00007"], got.Plugins)
	}
}
