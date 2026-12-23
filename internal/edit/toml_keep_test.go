package edit

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A table written back from its own keys is the table it was, however its
// values and names are written.
func TestTOMLTableKeys(t *testing.T) {
	const in = "# mine\ndefault = \"magpie/a/b\"\n\n" +
		"[model.\"magpie/a/b\"]\nname = \"A B\" # as I call it\n\"base_url\" = 'http://127.0.0.1:3425/v1'\n" +
		"tags = [\"x\", \"y\"]\nlimits = { rpm = 3, \"to do\" = true }\ncost.input = 1.50\n\"odd key\".\"a.b\" = 0x1F\n" +
		"long = [\n  1, # one\n  2,\n]\ntext = \"\"\"\ntwo\nlines\"\"\"\n\n" +
		"[other]\nx = 1\n"
	for name, body := range map[string]string{"LF": in, "CRLF": strings.ReplaceAll(in, "\n", "\r\n")} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.toml")
			if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
			kvs, err := TOMLTableKeys(path, `model."magpie/a/b"`)
			if err != nil {
				t.Fatal(err)
			}
			if len(kvs) != 8 || kvs[1].Path != "base_url" || kvs[1].Value != Raw("'http://127.0.0.1:3425/v1'") {
				t.Fatalf("keys: %q", kvs)
			}
			if err := SetTOMLTables(path, []string{"model."}, []Table{{Name: `model."magpie/a/b"`, KVs: kvs}}); err != nil {
				t.Fatal(err)
			}
			got, _ := os.ReadFile(path)
			// base_url alone loses the quotes it didn't need
			want := strings.Replace(body, `"base_url"`, "base_url", 1)
			if string(got) != want && string(got) != body {
				t.Errorf("written back:\n%q\nwas:\n%q", got, want)
			}
			if err := SetTOMLTables(path, []string{"model."}, []Table{{Name: `model."magpie/a/b"`, KVs: kvs}}); err != nil {
				t.Fatal(err)
			}
			if again, _ := os.ReadFile(path); string(again) != string(got) {
				t.Errorf("a second write:\n%q\nwas:\n%q", again, got)
			}
		})
	}
	path := filepath.Join(t.TempDir(), "config.toml")
	if kvs, err := TOMLTableKeys(path, "model"); err != nil || kvs != nil {
		t.Errorf("no file: %v, %v", kvs, err)
	}
	if err := os.WriteFile(path, []byte("[[model]]\nx = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if kvs, err := TOMLTableKeys(path, "none"); err != nil || kvs != nil {
		t.Errorf("no such table: %v, %v", kvs, err)
	}
	if _, err := TOMLTableKeys(path, "model"); err == nil {
		t.Error("an array table read as one table")
	}
}

// An entry of an array table comes with the tables under it, and written
// back leaves the file as it was.
func TestTOMLArrayEntry(t *testing.T) {
	const mine = "[[models]]\nprovider = \"mine\"\nmodel_id = \"a/b\"\n\n"
	const kept = "[[models]]\nprovider = \"magpie\"\nmodel_id = \"a/b\" # the one I use\nextra = [1, 2]\n\n[models.headers]\nX-Mine = \"1\"\n"
	const last = "\n[[models]]\nprovider = \"magpie\"\nmodel_id = \"a/c\"\n"
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte(mine+kept+last), 0o644); err != nil {
		t.Fatal(err)
	}
	of := func(id string) string {
		t.Helper()
		s, err := TOMLArrayEntry(path, "models", KV{Path: "provider", Value: "magpie"}, KV{Path: "model_id", Value: id})
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	if got := of("a/b"); got != kept {
		t.Fatalf("entry:\n%s\nwant:\n%s", got, kept)
	}
	if got := of("a/d"); got != "" {
		t.Errorf("an entry that isn't there: %q", got)
	}
	if err := SetTOMLArrayTables(path, "models", "provider", "magpie", []string{of("a/b"), of("a/c")}); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(path); string(got) != mine+kept+last {
		t.Errorf("written back:\n%s\nwas:\n%s", got, mine+kept+last)
	}
	if s, err := TOMLArrayEntry(filepath.Join(t.TempDir(), "none.toml"), "models", KV{Path: "provider", Value: "magpie"}); err != nil || s != "" {
		t.Errorf("no file: %q, %v", s, err)
	}
}
