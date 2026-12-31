package edit

import (
	"bytes"
	"errors"

	"github.com/pelletier/go-toml/v2/unstable"
)

// tomlNest is how many arrays and inline tables a TOML file may hold inside
// one another; encoding/json has the same bound.
const tomlNest = 10000

var errTOMLDeep = errors.New("arrays or inline tables are nested too deeply")

// TOMLParser is a parser of raw, or an error for a raw whose arrays and
// inline tables go deeper than tomlNest. unstable.Parser and toml.Unmarshal
// call themselves for each level without a bound of their own, and a Go
// stack that is full ends the whole process: a megabyte of "[" in the
// pyproject.toml of a repository someone pasted the address of ended
// magpie. So nothing makes a parser of its own, and what is decoded is
// asked here first (TestTOMLParsersComeFromTOMLParser).
func TOMLParser(raw []byte) (*unstable.Parser, error) {
	if tomlTooDeep(raw) {
		return nil, errTOMLDeep
	}
	p := new(unstable.Parser)
	p.Reset(raw)
	return p, nil
}

// tomlTooDeep says whether b, as far as it is TOML, goes deeper than
// tomlNest. It follows strings and comments as the parser does, so that a
// bracket in one opens and closes nothing; past the first fault the parser
// stops and what is counted there doesn't matter.
func tomlTooDeep(b []byte) bool {
	if len(b) <= tomlNest || bytes.Count(b, []byte("["))+bytes.Count(b, []byte("{")) <= tomlNest {
		return false
	}
	depth := 0
	for i := 0; i < len(b); i++ {
		switch c := b[i]; c {
		case '[', '{':
			if depth++; depth > tomlNest {
				return true
			}
		case ']', '}':
			depth = max(depth-1, 0) // a header's own are balanced
		case '#':
			n := bytes.IndexByte(b[i:], '\n')
			if n < 0 {
				return false
			}
			i += n
		case '"', '\'':
			i = tomlStringEnd(b, i)
		}
	}
	return false
}

// tomlStringEnd is where the string that opens at b[i] has its last byte.
func tomlStringEnd(b []byte, i int) int {
	q := b[i]
	if !bytes.HasPrefix(b[i:], []byte{q, q, q}) {
		for i++; i < len(b) && b[i] != q && b[i] != '\n'; i++ {
			if q == '"' && b[i] == '\\' {
				i++
			}
		}
		return i
	}
	for i += 3; i < len(b); i++ {
		if q == '"' && b[i] == '\\' {
			i++
		} else if bytes.HasPrefix(b[i:], []byte{q, q, q}) {
			// up to two quotes before the closing three are the string's own
			i += 2
			for n := 0; n < 2 && i+1 < len(b) && b[i+1] == q; n++ {
				i++
			}
			return i
		}
	}
	return i
}
