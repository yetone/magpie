package sessions

import (
	"bytes"
	"encoding/json"
	"math"
	"strconv"
	"unicode/utf8"
)

// ccUsageFields is a Claude Code message's usage object, as json.Unmarshal
// reads it.
type ccUsageFields struct {
	Input      int              `json:"input_tokens"`
	Output     int              `json:"output_tokens"`
	CacheRead  int              `json:"cache_read_input_tokens"`
	CacheWrite int              `json:"cache_creation_input_tokens"`
	Creation   *ccCacheCreation `json:"cache_creation"`
}

// ccDecodeUsage is json.Unmarshal(b, u) for a reply's usage object, read
// in place: json.Unmarshal made a decoder of its own for each reply's
// few numbers (160 MB of a first start's read of a real history). What
// it can't be sure of reading as json.Unmarshal does (a key spelt in
// another case, a number that isn't a plain integer, a value of another
// type, a repeated cache_creation) is left to json.Unmarshal.
func ccDecodeUsage(b []byte, u *ccUsageFields) error {
	if v, ok := ccUsageInPlace(b); ok {
		*u = v
		return nil
	}
	return json.Unmarshal(b, u)
}

func ccUsageInPlace(b []byte) (ccUsageFields, bool) {
	u, _, ok := ccUsageParse(b, false)
	return u, ok
}

func eqFoldASCIIStr(b []byte, lit string) bool {
	if len(b) != len(lit) {
		return false
	}
	for i := range len(b) {
		c, d := b[i], lit[i]
		if c == d {
			continue
		}
		if 'A' <= c && c <= 'Z' {
			c += 'a' - 'A'
		}
		if 'A' <= d && d <= 'Z' {
			d += 'a' - 'A'
		}
		if c != d {
			return false
		}
	}
	return true
}

func scanPlainJSONKey(b []byte, i int) (key []byte, next int, ok bool) {
	if i >= len(b) || b[i] != '"' {
		return nil, i, false
	}
	start := i + 1
	end := bytes.IndexByte(b[start:], '"')
	if end < 0 {
		return nil, i, false
	}
	key = b[start : start+end]
	for _, c := range key {
		if c == '\\' || c < ' ' {
			return nil, i, false
		}
	}
	return key, start + end + 1, true
}

func skipStrictJSONString(b []byte, i int) (int, bool) {
	if i >= len(b) || b[i] != '"' {
		return i, false
	}
	j := i + 1
	for j < len(b) {
		k := bytes.IndexByte(b[j:], '"')
		if k < 0 {
			return i, false
		}
		q := j + k
		bs := 0
		for p := q - 1; p > i && b[p] == '\\'; p-- {
			bs++
		}
		if bs%2 == 0 {
			for p := i + 1; p < q; p++ {
				c := b[p]
				if c < ' ' {
					return i, false
				}
				if c == '\\' {
					p++
					if p >= q {
						return i, false
					}
					switch b[p] {
					case '"', '\\', '/', 'b', 'f', 'n', 'r', 't':
					case 'u':
						if p+4 >= q {
							return i, false
						}
						for _, h := range b[p+1 : p+5] {
							if !('0' <= h && h <= '9' || 'a' <= h && h <= 'f' || 'A' <= h && h <= 'F') {
								return i, false
							}
						}
						p += 4
					default:
						return i, false
					}
				}
			}
			return q + 1, true
		}
		j = q + 1
	}
	return i, false
}

func skipStrictJSONNumber(b []byte, i int) (int, bool) {
	if i < len(b) && b[i] == '-' {
		i++
	}
	if i >= len(b) {
		return i, false
	}
	if b[i] == '0' {
		i++
	} else if '1' <= b[i] && b[i] <= '9' {
		i++
		for i < len(b) && '0' <= b[i] && b[i] <= '9' {
			i++
		}
	} else {
		return i, false
	}
	if i < len(b) && b[i] == '.' {
		i++
		if i >= len(b) || b[i] < '0' || b[i] > '9' {
			return i, false
		}
		for i < len(b) && '0' <= b[i] && b[i] <= '9' {
			i++
		}
	}
	if i < len(b) && (b[i] == 'e' || b[i] == 'E') {
		i++
		if i < len(b) && (b[i] == '+' || b[i] == '-') {
			i++
		}
		if i >= len(b) || b[i] < '0' || b[i] > '9' {
			return i, false
		}
		for i < len(b) && '0' <= b[i] && b[i] <= '9' {
			i++
		}
	}
	return i, true
}

func skipStrictJSONVal(b []byte, i, depth int) (int, bool) {
	if i >= len(b) || depth > 256 {
		return i, false
	}
	switch b[i] {
	case '"':
		return skipStrictJSONString(b, i)
	case '{':
		i = skipCCSpace(b, i+1)
		if i < len(b) && b[i] == '}' {
			return i + 1, true
		}
		for {
			var ok bool
			i, ok = skipStrictJSONString(b, i)
			if !ok {
				return i, false
			}
			i = skipCCSpace(b, i)
			if i >= len(b) || b[i] != ':' {
				return i, false
			}
			i, ok = skipStrictJSONVal(b, skipCCSpace(b, i+1), depth+1)
			if !ok {
				return i, false
			}
			i = skipCCSpace(b, i)
			if i >= len(b) {
				return i, false
			}
			if b[i] == ',' {
				i = skipCCSpace(b, i+1)
				continue
			}
			if b[i] == '}' {
				return i + 1, true
			}
			return i, false
		}
	case '[':
		i = skipCCSpace(b, i+1)
		if i < len(b) && b[i] == ']' {
			return i + 1, true
		}
		for {
			var ok bool
			i, ok = skipStrictJSONVal(b, i, depth+1)
			if !ok {
				return i, false
			}
			i = skipCCSpace(b, i)
			if i >= len(b) {
				return i, false
			}
			if b[i] == ',' {
				i = skipCCSpace(b, i+1)
				continue
			}
			if b[i] == ']' {
				return i + 1, true
			}
			return i, false
		}
	case 't':
		if i+4 <= len(b) && string(b[i:i+4]) == "true" {
			return i + 4, true
		}
		return i, false
	case 'f':
		if i+5 <= len(b) && string(b[i:i+5]) == "false" {
			return i + 5, true
		}
		return i, false
	case 'n':
		if i+4 <= len(b) && string(b[i:i+4]) == "null" {
			return i + 4, true
		}
		return i, false
	default:
		return skipStrictJSONNumber(b, i)
	}
}

func parseJSONPlainInt(b []byte, i int, dst *int) (int, bool) {
	if i >= len(b) {
		return i, false
	}
	if b[i] == 'n' {
		if i+4 <= len(b) && string(b[i:i+4]) == "null" {
			return i + 4, true
		}
		return i, false
	}
	neg := false
	if b[i] == '-' {
		neg = true
		i++
		if i >= len(b) {
			return i, false
		}
	}
	if b[i] == '0' {
		i++
		if i < len(b) && (b[i] >= '0' && b[i] <= '9' || b[i] == '.' || b[i] == 'e' || b[i] == 'E') {
			return i, false
		}
		*dst = 0
		return i, true
	}
	if b[i] < '1' || b[i] > '9' {
		return i, false
	}
	var acc uint64
	limit := uint64(math.MaxInt)
	if neg {
		limit++
	}
	for i < len(b) && b[i] >= '0' && b[i] <= '9' {
		d := uint64(b[i] - '0')
		if acc > (limit-d)/10 {
			return i, false
		}
		acc = acc*10 + d
		i++
	}
	if i < len(b) && (b[i] == '.' || b[i] == 'e' || b[i] == 'E') {
		return i, false
	}
	if neg {
		*dst = -int(acc)
	} else {
		*dst = int(acc)
	}
	return i, true
}

func ccUsageParse(b []byte, allowCredits bool) (ccUsageFields, ccNum, bool) {
	var u ccUsageFields
	var credits ccNum
	if len(b) == 0 || b[0] != '{' {
		return u, credits, false
	}
	i := skipCCSpace(b, 1)
	if i < len(b) && b[i] == '}' {
		return u, credits, skipCCSpace(b, i+1) == len(b)
	}
	creations := 0
	var creation ccCacheCreation
	for {
		key, next, ok := scanPlainJSONKey(b, i)
		if !ok {
			return u, credits, false
		}
		i = skipCCSpace(b, next)
		if i >= len(b) || b[i] != ':' {
			return u, credits, false
		}
		i = skipCCSpace(b, i+1)
		var dst *int
		switch string(key) {
		case "input_tokens":
			dst = &u.Input
		case "output_tokens":
			dst = &u.Output
		case "cache_read_input_tokens":
			dst = &u.CacheRead
		case "cache_creation_input_tokens":
			dst = &u.CacheWrite
		case "cache_creation":
			if creations++; creations > 1 || i >= len(b) {
				return u, credits, false
			}
			if b[i] == 'n' {
				if i+4 > len(b) || string(b[i:i+4]) != "null" {
					return u, credits, false
				}
				i += 4
			} else if b[i] == '{' {
				i = skipCCSpace(b, i+1)
				if i < len(b) && b[i] == '}' {
					i++
				} else {
					for {
						ck, cn, cok := scanPlainJSONKey(b, i)
						if !cok {
							return u, credits, false
						}
						i = skipCCSpace(b, cn)
						if i >= len(b) || b[i] != ':' {
							return u, credits, false
						}
						i = skipCCSpace(b, i+1)
						switch string(ck) {
						case "ephemeral_5m_input_tokens":
							i, cok = parseJSONPlainInt(b, i, &creation.Ephemeral5m)
						case "ephemeral_1h_input_tokens":
							i, cok = parseJSONPlainInt(b, i, &creation.Ephemeral1h)
						default:
							if eqFoldASCIIStr(ck, "ephemeral_5m_input_tokens") || eqFoldASCIIStr(ck, "ephemeral_1h_input_tokens") {
								return u, credits, false
							}
							i, cok = skipStrictJSONVal(b, i, 2)
						}
						if !cok {
							return u, credits, false
						}
						i = skipCCSpace(b, i)
						if i >= len(b) {
							return u, credits, false
						}
						if b[i] == ',' {
							i = skipCCSpace(b, i+1)
							continue
						}
						if b[i] == '}' {
							i++
							break
						}
						return u, credits, false
					}
				}
				u.Creation = &creation
			} else {
				return u, credits, false
			}
		case "credits":
			if !allowCredits {
				i, ok = skipStrictJSONVal(b, i, 1)
				if !ok {
					return u, credits, false
				}
				break
			}
			if i+4 <= len(b) && string(b[i:i+4]) == "null" {
				i += 4
				break
			}
			end, nok := skipStrictJSONNumber(b, i)
			if !nok {
				return u, credits, false
			}
			v, err := strconv.ParseFloat(string(b[i:end]), 64)
			if err != nil {
				return u, credits, false
			}
			credits = ccNum{V: v, Set: true}
			i = end
		default:
			if eqFoldASCIIStr(key, "input_tokens") ||
				eqFoldASCIIStr(key, "output_tokens") ||
				eqFoldASCIIStr(key, "cache_read_input_tokens") ||
				eqFoldASCIIStr(key, "cache_creation_input_tokens") ||
				eqFoldASCIIStr(key, "cache_creation") ||
				(allowCredits && eqFoldASCIIStr(key, "credits")) {
				return u, credits, false
			}
			i, ok = skipStrictJSONVal(b, i, 1)
			if !ok {
				return u, credits, false
			}
		}
		if dst != nil {
			i, ok = parseJSONPlainInt(b, i, dst)
			if !ok {
				return u, credits, false
			}
		}
		i = skipCCSpace(b, i)
		if i >= len(b) {
			return u, credits, false
		}
		if b[i] == ',' {
			i = skipCCSpace(b, i+1)
			continue
		}
		if b[i] == '}' {
			return u, credits, skipCCSpace(b, i+1) == len(b)
		}
		return u, credits, false
	}
}

func parseStrictJSONString(b []byte, i int, isCCStr bool, dst *string) (int, bool) {
	if i >= len(b) {
		return i, false
	}
	if b[i] == 'n' {
		if i+4 <= len(b) && string(b[i:i+4]) == "null" {
			if isCCStr {
				*dst = ""
			}
			return i + 4, true
		}
		return i, false
	}
	if b[i] != '"' {
		return i, false
	}
	start := i + 1
	end := bytes.IndexByte(b[start:], '"')
	if end >= 0 {
		inner := b[start : start+end]
		if bytes.IndexByte(inner, '\\') < 0 {
			for _, c := range inner {
				if c < ' ' {
					return i, false
				}
			}
			if !utf8.Valid(inner) {
				return i, false
			}
			*dst = string(inner)
			return start + end + 1, true
		}
	}
	qEnd, ok := skipStrictJSONString(b, i)
	if !ok {
		return i, false
	}
	var s string
	if json.Unmarshal(b[i:qEnd], &s) != nil {
		return i, false
	}
	*dst = s
	return qEnd, true
}
