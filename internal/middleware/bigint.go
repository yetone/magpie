package middleware

import (
	"bytes"
	"encoding/json"
	"hash/maphash"
	"math"
	"strconv"
	"sync"
)

// JavaScript represents every JSON number as an IEEE-754 float64, so a
// middleware hook that parses and returns a request or response silently
// rounds integers outside Number.MAX_SAFE_INTEGER (±9007199254740991) —
// Snowflake IDs, database primary keys, order numbers — even when the hook
// never touched those fields (ZeroX2017 on X: 9007199254740993 became
// 9007199254740992 in MCP tool_use.input).
//
// scanUnsafeInts extracts integer literals beyond ±9007199254740991 before
// ParseJSON, and restoreUnsafeInts puts back each unmodified literal after
// AppendJSON. Normal payloads with no 16-digit run skip both scans with
// zero allocations.

const (
	maxSafeIntStr = "9007199254740991"
	maxSafeIntF   = 9007199254740991.0
	maxScanDepth  = 512
)

type jsonNum struct {
	start, end int
	raw        string
	f          float64
	exact      uint64 // its path's hash
	wild       uint64 // the same, with any place in an array as good as another
}

type wfKey struct {
	wild uint64
	f    float64
}

// hasLongDigits reports whether b contains at least 16 consecutive ASCII
// digits — a zero-allocation necessary condition for any integer outside
// Number.MAX_SAFE_INTEGER (±9007199254740991).
func hasLongDigits(b []byte) bool {
	run := 0
	for _, c := range b {
		if c >= '0' && c <= '9' {
			run++
			if run >= 16 {
				return true
			}
		} else {
			run = 0
		}
	}
	return false
}

// isBeyondSafeInt reports whether raw is a JSON integer literal (optional
// leading '-', digits only, no decimal point or exponent) whose magnitude
// exceeds 9007199254740991 (2^53 - 1).
func isBeyondSafeInt(raw string) bool {
	s := raw
	if len(s) > 0 && s[0] == '-' {
		s = s[1:]
	}
	if len(s) < 16 {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return len(s) > 16 || s > maxSafeIntStr
}

// losesPrecision reports whether an integer literal raw does not round-trip
// identically through JS Number / IEEE-754 float64 (for example
// 9007199254740993 or >= 1e21 which JS stringifies in scientific notation).
func losesPrecision(raw string, f float64) bool {
	digits := len(raw)
	if digits > 0 && raw[0] == '-' {
		digits--
	}
	return digits >= 21 || strconv.FormatFloat(f, 'f', 0, 64) != raw
}

// scanUnsafeInts returns all integer literals beyond ±9007199254740991 in
// data when at least one of them loses precision through float64; nil
// otherwise.
func scanUnsafeInts(data []byte) []jsonNum {
	if !hasLongDigits(data) {
		return nil
	}
	nums := scanJSONNumbers(data, false)
	hasLoss := false
	for _, n := range nums {
		if losesPrecision(n.raw, n.f) {
			hasLoss = true
			break
		}
	}
	if !hasLoss {
		return nil
	}
	return nums
}

// restoreUnsafeInts puts original raw integer literals from src back into
// out wherever a JSON number at the same field still carries the float64
// value produced by parsing src.
func restoreUnsafeInts(out []byte, src []jsonNum) []byte {
	if len(src) == 0 || len(out) == 0 {
		return out
	}
	dst := scanJSONNumbers(out, true)
	if len(dst) == 0 {
		return out
	}

	srcByWF := map[wfKey][]int{}
	for i, n := range src {
		k := wfKey{wild: n.wild, f: n.f}
		srcByWF[k] = append(srcByWF[k], i)
	}
	dstByWF := map[wfKey][]int{}
	for i, n := range dst {
		k := wfKey{wild: n.wild, f: n.f}
		if _, ok := srcByWF[k]; ok {
			dstByWF[k] = append(dstByWF[k], i)
		}
	}
	if len(dstByWF) == 0 {
		return out
	}

	repl := make([]string, len(dst))
	for k, dstIdxs := range dstByWF {
		srcIdxs := srcByWF[k]
		if len(srcIdxs) == len(dstIdxs) {
			// Same count at this wildcard path and float64 value: pair in
			// order, which handles both unchanged indices and shifted arrays
			// (e.g. a middleware prepending a system message to messages[]).
			for j, di := range dstIdxs {
				if raw := src[srcIdxs[j]].raw; dst[di].raw != raw {
					repl[di] = raw
				}
			}
			continue
		}
		// Count changed (items added/removed): match exact paths first, then
		// fall back only if all remaining sources share one raw value.
		usedSrc := make([]bool, len(srcIdxs))
		matchedDst := make([]bool, len(dstIdxs))
		exactMap := map[uint64]int{}
		for sj, si := range srcIdxs {
			exactMap[src[si].exact] = sj
		}
		for dj, di := range dstIdxs {
			if sj, ok := exactMap[dst[di].exact]; ok && !usedSrc[sj] {
				usedSrc[sj] = true
				matchedDst[dj] = true
				if raw := src[srcIdxs[sj]].raw; dst[di].raw != raw {
					repl[di] = raw
				}
			}
		}
		uniqueRaw := ""
		ambiguous := false
		for sj, si := range srcIdxs {
			if usedSrc[sj] {
				continue
			}
			if uniqueRaw == "" {
				uniqueRaw = src[si].raw
			} else if uniqueRaw != src[si].raw {
				ambiguous = true
				break
			}
		}
		if !ambiguous && uniqueRaw != "" {
			for dj, di := range dstIdxs {
				if !matchedDst[dj] && dst[di].raw != uniqueRaw {
					repl[di] = uniqueRaw
				}
			}
		}
	}

	anyChange := false
	for _, r := range repl {
		if r != "" {
			anyChange = true
			break
		}
	}
	if !anyChange {
		return out
	}

	var buf bytes.Buffer
	buf.Grow(len(out) + 32)
	pos := 0
	for i, n := range dst {
		if repl[i] == "" {
			continue
		}
		buf.Write(out[pos:n.start])
		buf.WriteString(repl[i])
		pos = n.end
	}
	buf.Write(out[pos:])
	return buf.Bytes()
}

// scanJSONNumbers scans valid JSON b and collects numbers beyond
// ±9007199254740991. When allUnsafeRange is false (input scan), only exact
// integer literals beyond ±maxSafeInt are kept. When allUnsafeRange is true
// (output scan), any finite JSON number with |f| > maxSafeInt is kept, so
// scientific notation such as 1e+21 also matches its source integer.
func scanJSONNumbers(b []byte, allUnsafeRange bool) []jsonNum {
	s := jsonScanner{b: b, allUnsafeRange: allUnsafeRange}
	s.skipWS()
	if !s.scanValue(0) {
		return nil
	}
	return s.nums
}

// pathSeg is a step of the path to a value: a member's name, or a place in
// an array.
type pathSeg struct {
	key  string
	idx  int
	isEl bool
	// the hashes of the path down to here, once a number in it asked
	exact, wild uint64
}

// step is what a path's hash is made of: the hash of the path above, and
// the step down from there.
type step struct {
	above uint64
	key   string
	idx   int
	isEl  bool
}

// pathSeed is this process's, so no caller can write two paths that hash
// alike; two that do all the same would only trade literals JavaScript
// reads as one number.
var pathSeed = sync.OnceValue(maphash.MakeSeed)

type jsonScanner struct {
	b              []byte
	pos            int
	allUnsafeRange bool
	path           []pathSeg
	hashed         int // how many of path's steps have their hashes
	nums           []jsonNum
}

func (s *jsonScanner) skipWS() {
	for s.pos < len(s.b) {
		switch s.b[s.pos] {
		case ' ', '\t', '\r', '\n':
			s.pos++
		default:
			return
		}
	}
}

func (s *jsonScanner) scanValue(depth int) bool {
	if depth > maxScanDepth {
		return false
	}
	s.skipWS()
	if s.pos >= len(s.b) {
		return false
	}
	switch s.b[s.pos] {
	case '{':
		return s.scanObject(depth + 1)
	case '[':
		return s.scanArray(depth + 1)
	case '"':
		_, ok := s.scanString()
		return ok
	case 't':
		if s.pos+4 <= len(s.b) && string(s.b[s.pos:s.pos+4]) == "true" {
			s.pos += 4
			return true
		}
		return false
	case 'f':
		if s.pos+5 <= len(s.b) && string(s.b[s.pos:s.pos+5]) == "false" {
			s.pos += 5
			return true
		}
		return false
	case 'n':
		if s.pos+4 <= len(s.b) && string(s.b[s.pos:s.pos+4]) == "null" {
			s.pos += 4
			return true
		}
		return false
	default:
		return s.scanNumber()
	}
}

func (s *jsonScanner) scanObject(depth int) bool {
	s.pos++ // '{'
	s.skipWS()
	if s.pos < len(s.b) && s.b[s.pos] == '}' {
		s.pos++
		return true
	}
	for {
		s.skipWS()
		if s.pos >= len(s.b) || s.b[s.pos] != '"' {
			return false
		}
		key, ok := s.scanString()
		if !ok {
			return false
		}
		s.skipWS()
		if s.pos >= len(s.b) || s.b[s.pos] != ':' {
			return false
		}
		s.pos++
		s.path = append(s.path, pathSeg{key: key})
		ok = s.scanValue(depth)
		s.pop()
		if !ok {
			return false
		}
		s.skipWS()
		if s.pos >= len(s.b) {
			return false
		}
		switch s.b[s.pos] {
		case ',':
			s.pos++
		case '}':
			s.pos++
			return true
		default:
			return false
		}
	}
}

func (s *jsonScanner) scanArray(depth int) bool {
	s.pos++ // '['
	s.skipWS()
	if s.pos < len(s.b) && s.b[s.pos] == ']' {
		s.pos++
		return true
	}
	for idx := 0; ; idx++ {
		s.path = append(s.path, pathSeg{idx: idx, isEl: true})
		ok := s.scanValue(depth)
		s.pop()
		if !ok {
			return false
		}
		s.skipWS()
		if s.pos >= len(s.b) {
			return false
		}
		switch s.b[s.pos] {
		case ',':
			s.pos++
		case ']':
			s.pos++
			return true
		default:
			return false
		}
	}
}

func (s *jsonScanner) scanString() (string, bool) {
	start := s.pos
	s.pos++ // opening '"'
	escaped := false
	for s.pos < len(s.b) {
		c := s.b[s.pos]
		if c == '"' {
			end := s.pos
			s.pos++
			if !escaped {
				return string(s.b[start+1 : end]), true
			}
			var decoded string
			if json.Unmarshal(s.b[start:s.pos], &decoded) != nil {
				return "", false
			}
			return decoded, true
		}
		if c == '\\' {
			escaped = true
			s.pos += 2
			continue
		}
		if c < 0x20 {
			return "", false
		}
		s.pos++
	}
	return "", false
}

func (s *jsonScanner) scanNumber() bool {
	start := s.pos
	if s.pos < len(s.b) && s.b[s.pos] == '-' {
		s.pos++
	}
	if s.pos >= len(s.b) {
		return false
	}
	if s.b[s.pos] == '0' {
		s.pos++
	} else if s.b[s.pos] >= '1' && s.b[s.pos] <= '9' {
		for s.pos < len(s.b) && s.b[s.pos] >= '0' && s.b[s.pos] <= '9' {
			s.pos++
		}
	} else {
		return false
	}
	if s.pos < len(s.b) && s.b[s.pos] == '.' {
		s.pos++
		if s.pos >= len(s.b) || s.b[s.pos] < '0' || s.b[s.pos] > '9' {
			return false
		}
		for s.pos < len(s.b) && s.b[s.pos] >= '0' && s.b[s.pos] <= '9' {
			s.pos++
		}
	}
	if s.pos < len(s.b) && (s.b[s.pos] == 'e' || s.b[s.pos] == 'E') {
		s.pos++
		if s.pos < len(s.b) && (s.b[s.pos] == '+' || s.b[s.pos] == '-') {
			s.pos++
		}
		if s.pos >= len(s.b) || s.b[s.pos] < '0' || s.b[s.pos] > '9' {
			return false
		}
		for s.pos < len(s.b) && s.b[s.pos] >= '0' && s.b[s.pos] <= '9' {
			s.pos++
		}
	}
	end := s.pos
	raw := string(s.b[start:end])
	if !s.allUnsafeRange {
		if !isBeyondSafeInt(raw) {
			return true
		}
	}
	f, err := strconv.ParseFloat(raw, 64)
	if err != nil || math.IsInf(f, 0) || math.IsNaN(f) {
		return true
	}
	if s.allUnsafeRange && math.Abs(f) <= maxSafeIntF {
		return true
	}
	exact, wild := s.paths()
	s.nums = append(s.nums, jsonNum{start: start, end: end, raw: raw, f: f, exact: exact, wild: wild})
	return true
}

func (s *jsonScanner) pop() {
	s.path = s.path[:len(s.path)-1]
	s.hashed = min(s.hashed, len(s.path))
}

// paths is the path to where the scan is, as two hashes. Each step is hashed
// once however many numbers are below it: written out for each number, the
// path to 4,000 of them under one long key took 731 MB of a 144 KB body.
func (s *jsonScanner) paths() (exact, wild uint64) {
	if s.hashed > 0 {
		exact, wild = s.path[s.hashed-1].exact, s.path[s.hashed-1].wild
	}
	for ; s.hashed < len(s.path); s.hashed++ {
		seg := &s.path[s.hashed]
		exact = maphash.Comparable(pathSeed(), step{exact, seg.key, seg.idx, seg.isEl})
		wild = maphash.Comparable(pathSeed(), step{wild, seg.key, 0, seg.isEl})
		seg.exact, seg.wild = exact, wild
	}
	return exact, wild
}
