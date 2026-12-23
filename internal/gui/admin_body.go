package gui

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
)

// adminBody reads the body of a management API request a guard judges
// (adminMayChangeKey, adminKeepsWhereKeysGo) and puts it back for the
// handler, which must read in it just what the guard did. The app's
// handlers read the first JSON value alone, whatever follows it, and put
// a name given twice together where it is a map or an object ("headers",
// "vertex"), while a guard that unmarshals the whole refuses what follows
// and keeps the last of the two. So a body that isn't one JSON object with
// each name given once is answered with 400 here, and never passed on for
// the handler to read another way.
func adminBody(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	body, err := io.ReadAll(r.Body)
	if err == nil {
		err = oneObject(body)
	}
	if err != nil {
		adminError(w, http.StatusBadRequest, err.Error())
		return nil, false
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	return body, true
}

// oneObject is why body isn't a single JSON object that gives each name
// once, nil when it is. The object's own names are the fields of a struct,
// which encoding/json matches without case, so two that differ by case
// are one; deeper ones may be a map's ("headers"), told apart as written.
func oneObject(body []byte) error {
	if t := bytes.TrimLeft(body, " \t\r\n"); len(t) == 0 || t[0] != '{' || !json.Valid(body) {
		return errors.New("the body must be one JSON object, with nothing after it")
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber() // a number no float64 holds would end the reading here
	type level struct {
		names map[string]bool // nil for an array
		name  bool            // the next token is a name, or the object's end
	}
	var in []level
	for {
		t, err := dec.Token()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if d, ok := t.(json.Delim); ok && (d == '}' || d == ']') {
			in = in[:len(in)-1]
			continue
		}
		if n := len(in); n > 0 && in[n-1].names != nil {
			if in[n-1].name {
				given := t.(string)
				name := given
				if n == 1 {
					name = strings.ToLower(name)
				}
				if in[n-1].names[name] {
					return fmt.Errorf("the field %s is given twice", strconv.Quote(given))
				}
				in[n-1].names[name], in[n-1].name = true, false
				continue
			}
			in[n-1].name = true // t is the value, or starts it
		}
		switch t {
		case json.Delim('{'):
			in = append(in, level{names: map[string]bool{}, name: true})
		case json.Delim('['):
			in = append(in, level{})
		}
	}
}
