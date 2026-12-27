package proc

import (
	"encoding/base64"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"unicode/utf16"
)

// quoteBreaks are names that end a string in PowerShell's single quotes,
// where the quote in them isn't doubled, and run what follows.
var quoteBreaks = []string{
	`it's`, `a';Write-Output RAN;'`,
	"repo’;Write-Output RAN;‘", "repo‘;Write-Output RAN;’",
	"repo‚;Write-Output RAN;‛", "repo‛;Write-Output RAN;‚",
	"a'’;Write-Output RAN;‘'", "a’’;Write-Output RAN;‘", `“$(Write-Output RAN)”`,
}

func TestPowerShellQuote(t *testing.T) {
	for in, want := range map[string]string{
		"":                   "''",
		`C:\a b\$x;(y)`:      `'C:\a b\$x;(y)'`,
		"it's":               "'it''s'",
		"a‘b’c‚d‛e":          "'a‘‘b’’c‚‚d‛‛e'",
		"’'":                 "'’’'''",
		"“$x”`n":             "'“$x”`n'",
		"中文\xff\xed\xa0\x80": "'中文\xff\xed\xa0\x80'",
	} {
		if got := PowerShellQuote(in); got != want {
			t.Errorf("PowerShellQuote(%q) = %q, want %q", in, got, want)
		}
	}
	// no name leaves the string it is quoted in: PowerShell's reader, by
	// its rule that any of the five ends one and any two are one of them
	for _, in := range quoteBreaks {
		r, got, ends := []rune(PowerShellQuote(in)), "", 0
		for i := 1; i < len(r); i++ {
			if !strings.ContainsRune("'‘’‚‛", r[i]) {
				got += string(r[i])
				continue
			}
			if i+1 < len(r) && strings.ContainsRune("'‘’‚‛", r[i+1]) {
				i++
				got += string(r[i])
				continue
			}
			if ends = i; ends != len(r)-1 {
				t.Errorf("%q ends at %d of %d", in, ends, len(r)-1)
			}
			break
		}
		if ends == 0 || got != in {
			t.Errorf("%q is read back as %q", in, got)
		}
	}
}

// PowerShell itself reads each name back as it is, and runs none of it.
func TestPowerShellQuoteInPowerShell(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows' PowerShell")
	}
	ps := filepath.Join(os.Getenv("SystemRoot"), "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
	script := "[Console]::OutputEncoding=New-Object Text.UTF8Encoding($false)\n"
	for _, in := range quoteBreaks {
		script += "Write-Output (" + PowerShellQuote(in) + ")\n"
	}
	var b []byte
	for _, u := range utf16.Encode([]rune(script)) {
		b = append(b, byte(u), byte(u>>8))
	}
	out, err := exec.Command(ps, "-NoProfile", "-NonInteractive", "-EncodedCommand", base64.StdEncoding.EncodeToString(b)).Output()
	got := strings.TrimSpace(strings.ReplaceAll(string(out), "\r", ""))
	if want := strings.Join(quoteBreaks, "\n"); err != nil || got != want {
		t.Errorf("PowerShell says (%v)\n%s\nwant\n%s", err, got, want)
	}
}

// Every PowerShell line is quoted by PowerShellQuote: a ' doubled by hand
// leaves the curly ones as they are.
func TestPowerShellIsQuotedInOnePlace(t *testing.T) {
	root, _ := filepath.Abs(filepath.Join("..", ".."))
	hand := regexp.MustCompile(`(ReplaceAll\([^\n]*, |NewReplacer\(|\bReplace\([^\n]*, )"'", "''"`)
	n := 0
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != root && (strings.HasPrefix(d.Name(), ".") || d.Name() == "node_modules" || d.Name() == "third_party") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		n++
		rel, _ := filepath.Rel(root, path)
		for i, line := range strings.Split(string(b), "\n") {
			// pluginHookOf reads back what magpie wrote before
			if hand.MatchString(line) && !strings.Contains(line, `{"$env:CLAUDE_PLUGIN_ROOT='"`) {
				t.Errorf("%s:%d doubles a quote by hand; a PowerShell line is quoted with proc.PowerShellQuote: %s", filepath.ToSlash(rel), i+1, strings.TrimSpace(line))
			}
		}
		return nil
	})
	if err != nil || n < 1000 {
		t.Fatalf("%d files read: %v", n, err)
	}
}
