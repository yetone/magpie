// Package jsslim writes a script without its comments and its indentation,
// for the page's scripts in a release build (build/assetpack).
//
// WebKit keeps the source of every script a page runs for as long as the
// page lives, comments and all, and a window downloads it, hashes it and
// reads past it on every load. More than a quarter of the page's scripts
// was comments and the spaces at the start of a line.
//
// Every line stays, so a line number in an error is the source's own.
package jsslim

import (
	"bytes"
	"errors"
	"fmt"

	"github.com/MoeForge/moejs/syntax"
)

// ErrChanged is Slim's when what it wrote doesn't read as the same script.
var ErrChanged = errors.New("the script without its comments isn't the same script")

// Slim gives src without comments and without the spaces and tabs at either
// end of a line. Strings, templates and regular expressions stay as they
// are, and so does every line break. What it gives is parsed again and
// compared with src, statement by statement: a script that reads otherwise
// is an error, not a page that breaks.
func Slim(name string, src []byte) ([]byte, error) {
	was, err := parse(name, src)
	if err != nil {
		return nil, err
	}
	out := strip(src, whole(was))
	is, err := parse(name, out)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrChanged, err)
	}
	if syntax.Dump(was) != syntax.Dump(is) {
		return nil, fmt.Errorf("%s: %w", name, ErrChanged)
	}
	return out, nil
}

// parse reads src as a page runs it: a script, or a module when it isn't one.
func parse(name string, src []byte) (syntax.Node, error) {
	s, err := syntax.ParseScript(name, string(src), syntax.Options{})
	if err == nil {
		return s, nil
	}
	m, merr := syntax.ParseModule(name, string(src), syntax.Options{})
	if merr != nil {
		return nil, errors.Join(err, merr)
	}
	return m, nil
}

// whole has, by where it starts, where each regular expression and each text
// of a template ends: the two a reader of bytes can't tell from a division
// and from code.
func whole(n syntax.Node) map[int]int {
	ends := map[int]int{}
	syntax.Inspect(n, func(n syntax.Node) bool {
		switch n := n.(type) {
		case *syntax.RegexLit:
			ends[n.Pos] = n.End
		case *syntax.TemplateLit:
			for _, q := range n.Quasis {
				ends[q.Pos] = q.End
			}
		}
		return true
	})
	return ends
}

func strip(src []byte, whole map[int]int) []byte {
	out := make([]byte, 0, len(src))
	trim := func() { out = bytes.TrimRight(out, " \t") }
	for i := 0; i < len(src); {
		if end := whole[i]; end > i {
			out = append(out, src[i:end]...)
			i = end
			continue
		}
		c := src[i]
		switch {
		case c == '"' || c == '\'':
			end := i + 1
			for end < len(src) && src[end] != c {
				if src[end] == '\\' {
					end++
				}
				end++
			}
			end = min(end+1, len(src))
			out = append(out, src[i:end]...)
			i = end
		case c == '\n':
			trim()
			out = append(out, c)
			i++
		case (c == ' ' || c == '\t') && (len(out) == 0 || out[len(out)-1] == '\n'):
			i++
		case c == '/' && i+1 < len(src) && src[i+1] == '/':
			// Up to the line's end, which is written as any other.
			for i < len(src) && src[i] != '\n' {
				i++
			}
		case c == '/' && i+1 < len(src) && src[i+1] == '*':
			n := bytes.Index(src[i+2:], []byte("*/"))
			if n < 0 {
				return src
			}
			lines := bytes.Count(src[i:i+2+n], []byte("\n"))
			i += n + 4
			if lines == 0 {
				// a/**/b is two words.
				if len(out) > 0 && out[len(out)-1] != ' ' && out[len(out)-1] != '\n' {
					out = append(out, ' ')
				}
				break
			}
			trim()
			for range lines {
				out = append(out, '\n')
			}
		default:
			out = append(out, c)
			i++
		}
	}
	trim()
	return out
}
