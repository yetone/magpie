package skillscan

import (
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/lazyre"
)

// How a script's own language reads its lines: which are comments, and
// which go on to the next.

// How a language starts a comment.
const (
	hashes  = "#"  // a shell, Python, Ruby, Perl, and any other
	slashes = "//" // JavaScript, Go, Swift, Rust, Java, Kotlin: and /* */
	dashes  = "--" // Lua, AppleScript
	php     = "php"
	batch   = "rem"
)

var (
	languages = map[string]string{
		".js": slashes, ".mjs": slashes, ".cjs": slashes, ".ts": slashes, ".mts": slashes, ".cts": slashes,
		".go": slashes, ".swift": slashes, ".rs": slashes, ".java": slashes, ".kt": slashes,
		".lua": dashes, ".php": php, ".bat": batch, ".cmd": batch,
	}
	// a script known by its #! alone
	slashRuns = lazyre.Gated(`^#!.*\b(?:node|bun|deno|tsx|ts-node|swift|gorun|jbang)\b`)
	dashRuns  = lazyre.Gated(`^#!.*\b(?:lua|luajit|osascript)\b`)
	phpRuns   = lazyre.Gated(`^#!.*\bphp\b`)

	// `rem &` runs what is after it
	batchComment = lazyre.Gated(`(?i)^@?(?:rem(?:\s*$|\s+[^\s&|])|::)`)
	starLine     = lazyre.Gated(`^\*(?:[\s*/]|$)`)
)

// readComments notes which lines are a comment alone, which nothing runs.
// What starts one is the language's own: in a shell `--data "$(env)" \`
// goes on with a curl, a class of JavaScript's has a `#field`, a sum goes
// on with a `* fetch(…)`, and a bundle's one line may start with its
// licence.
func (r *reader) readComments(ext string) {
	lang := languages[ext]
	if lang == "" {
		lang = hashes
		if first := r.at(0); !scriptExts[ext] {
			switch {
			case slashRuns.MatchString(first):
				lang = slashes
			case dashRuns.MatchString(first):
				lang = dashes
			case phpRuns.MatchString(first):
				lang = php
			}
		}
	}
	r.noted = make([]bool, len(r.lines))
	open := false // in a /* whose lines each start with a *
	for i, l := range r.lines {
		t := strings.TrimSpace(l)
		switch lang {
		case batch:
			r.noted[i] = batchComment.MatchString(t)
			continue
		case dashes:
			r.noted[i] = strings.HasPrefix(t, "--")
			continue
		case hashes:
			// PowerShell's #> ends a comment, with code after it
			r.noted[i] = strings.HasPrefix(t, "#") && !strings.HasPrefix(t, "#>")
			continue
		}
		starts := strings.HasPrefix(t, "/*")
		if !starts && !(open && starLine.MatchString(t)) {
			open = false
			r.noted[i] = strings.HasPrefix(t, "//") || lang == php && strings.HasPrefix(t, "#") && !strings.HasPrefix(t, "#[")
			continue
		}
		body := t
		if starts {
			body = t[2:]
		}
		at := strings.Index(body, "*/")
		open = at < 0
		r.noted[i] = open || strings.TrimSpace(body[at+2:]) == ""
	}
}

// comment is whether line i, from 0, is a comment alone.
func (r *reader) comment(i int) bool { return i < len(r.noted) && r.noted[i] }

// goesOnLines is how many lines a shell's command is read over, and
// goesOnBytes how long it gets.
const (
	goesOnLines = 60
	goesOnBytes = 4 << 10
)

// goesOn is l without what makes a shell go on to the next line, and
// whether something does: a `\` (PowerShell's "`", cmd's ^), or a pipe.
func goesOn(l string) (string, bool) {
	t := strings.TrimRight(l, " \t")
	switch {
	case strings.HasSuffix(t, `\`):
		n := len(t) - len(strings.TrimRight(t, `\`))
		return t[:len(t)-1], n%2 == 1
	case strings.HasSuffix(t, " `"), strings.HasSuffix(t, " ^"):
		return t[:len(t)-1], true
	case strings.HasSuffix(t, "|"):
		return t, true
	}
	return l, false
}

// wholeCommands reads each command written over several lines as the one
// it is: the address is on one line and what is sent to it on another. It
// tells what its lines alone didn't, at the command's first line.
func (r *reader) wholeCommands() {
	type place struct {
		kind string
		line int
	}
	at := map[place]*Finding{} // what a command says of each of its lines
	var told []*Finding
	for i := 0; i < len(r.lines); i++ {
		if r.comment(i) {
			continue
		}
		l, j := r.lines[i], i
		for j+1 < len(r.lines) && j-i < goesOnLines && len(l) < goesOnBytes {
			t, on := goesOn(l)
			if !on {
				break
			}
			j++
			l = t + " " + strings.TrimSpace(r.lines[j])
		}
		if j == i {
			continue
		}
		whole := &reader{rel: r.rel, lines: []string{l}, plugin: r.plugin, code: true, shell: true}
		whole.eachLine()
		for _, f := range whole.out {
			f.Line = i + 1
			if at[place{f.Kind, i + 1}] != nil {
				continue
			}
			told = append(told, &f)
			for n := i; n <= j; n++ {
				at[place{f.Kind, n + 1}] = &f
			}
		}
		i = j
	}
	// what a line says by itself stays, unless the command says worse
	r.out = slices.DeleteFunc(r.out, func(had Finding) bool {
		f := at[place{had.Kind, had.Line}]
		if f == nil {
			return false
		}
		if had.Level != Warn && f.Level == Warn {
			return true
		}
		f.Kind = ""
		return false
	})
	for _, f := range told {
		if f.Kind != "" {
			r.out = append(r.out, *f)
		}
	}
}
