package library

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/tidwall/gjson"
	"github.com/tidwall/jsonc"

	"github.com/yetone/magpie/internal/edit"
)

// An agent whose instructions are a string inside a JSON settings file
// (Target.Field: WorkBuddy's personalization.customPrompt in
// app/app-config.json) is given them there. Everything else in the file is
// the app's and stays as it is, key order and indentation included; what
// is in the field is the user's own text and magpie's part around it, as
// in an instructions file.

// instrRead is what the agent reads at t.Instructions: the file, or for a
// Field target the text at its key path. A file that isn't JSON, or a
// field that holds something other than text, is an error: it is unknown
// what the user has there, and nothing is written over it.
func instrRead(t *Target) ([]byte, error) {
	raw, err := edit.Read(t.Instructions)
	if err == nil && t.Front != "" {
		_, body := cutFront(string(raw))
		return []byte(body), nil
	}
	if err != nil || t.Field == "" {
		return raw, err
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, nil
	}
	stripped := jsonc.ToJSONInPlace(bytes.Clone(raw))
	if !json.Valid(stripped) {
		return nil, fmt.Errorf("%s is not JSON magpie can read", t.Instructions)
	}
	r := gjson.GetBytes(stripped, t.Field)
	switch {
	case !r.Exists() || r.Type == gjson.Null:
		return nil, nil
	case r.Type != gjson.String:
		return nil, fmt.Errorf("%s in %s is not text: left as it is", t.Field, t.Instructions)
	}
	return []byte(r.String()), nil
}

// instrText is instrRead as the page reads it: trimmed, "" when unread.
func instrText(t *Target) string {
	b, _ := instrRead(t)
	return strings.TrimSpace(strings.ReplaceAll(string(b), "\r\n", "\n"))
}

// instrSave writes next as what the agent reads at t.Instructions; "" takes
// it out: the file, or for a Field target the field alone (and the object
// holding it, once that has nothing else, so a file the app never wrote
// into is left as it was).
func instrSave(t *Target, next string) error {
	if t.Field == "" {
		if next == "" {
			return edit.Remove(t.Instructions)
		}
		if t.Front != "" {
			next = frontFor(t) + next
		}
		return edit.WriteAtomic(t.Instructions, []byte(next))
	}
	if next = strings.TrimSpace(next); next != "" {
		return edit.SetJSON(t.Instructions, edit.KV{Path: t.Field, Value: next})
	}
	if err := edit.DelJSON(t.Instructions, t.Field); err != nil {
		return err
	}
	raw, err := edit.Read(t.Instructions)
	if err != nil {
		return err
	}
	if i := strings.LastIndex(t.Field, "."); i > 0 {
		parent := gjson.GetBytes(jsonc.ToJSONInPlace(bytes.Clone(raw)), t.Field[:i])
		if parent.IsObject() && len(parent.Map()) == 0 {
			return edit.DelJSON(t.Instructions, t.Field[:i])
		}
	}
	return nil
}

// instrEmpty empties what the agent reads at t.Instructions without taking
// the file away, as an apply does (#5709): an instructions file stays,
// empty, and a field goes out of its JSON.
func instrEmpty(t *Target) error {
	if t.Field == "" {
		return edit.WriteAtomic(t.Instructions, nil)
	}
	return instrSave(t, "")
}

// cursorFront makes Cursor read magpie's rule file in every conversation,
// as its own User Rules are: alwaysApply, with the description its rules
// have (cursor.com/docs/context/rules: .mdc front matter of description,
// globs and alwaysApply; a .cursor/rules file without it is applied only
// when asked for).
const cursorFront = "---\ndescription: Shared instructions, written by magpie from its Library\nalwaysApply: true\n---\n"

// cutFront is a rule file's front matter, its closing line included, and
// the text after it; no front matter is "" and the whole file.
func cutFront(file string) (front, body string) {
	f := strings.ReplaceAll(file, "\r\n", "\n")
	rest, ok := strings.CutPrefix(f, "---\n")
	if !ok {
		return "", f
	}
	if after, ok := strings.CutPrefix(rest, "---\n"); ok {
		return "---\n---\n", after // empty front matter
	}
	if i := strings.Index(rest, "\n---\n"); i >= 0 {
		return f[:4+i+5], rest[i+5:]
	}
	if rest == "---" || strings.HasSuffix(rest, "\n---") {
		return f + "\n", "" // front matter alone, with no line after it
	}
	return "", f
}

// frontFor is the front matter t's file is written with: what it has
// already, edited there by the user (alwaysApply turned off, globs added),
// else the agent's.
func frontFor(t *Target) string {
	raw, err := edit.Read(t.Instructions)
	if err == nil {
		if front, _ := cutFront(string(raw)); front != "" {
			return front
		}
	}
	return t.Front
}
