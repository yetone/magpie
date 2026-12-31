package edit

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
	"unique"

	"github.com/pelletier/go-toml/v2"
	"github.com/pelletier/go-toml/v2/unstable"
)

// Whole TOML tables are treated as units: magpie owns the tables it writes
// (for example a model provider) and replaces them verbatim, while every
// other line of the file stays untouched.

// TOMLTables lists explicit ordinary table headers in file order, excluding
// array-table headers. A name is the header's key path: a quoted part keeps its
// quotes, and whitespace around the dots is not part of it, so `[ a . b ]` is
// the name `a.b`. Missing files return (nil, nil); errors include the path.
// The list is made once each time the file is read and shared by every
// caller, so read only (an append makes a copy): a Codex config.toml with a
// table for each of 11,000 projects had it made again for each look, 46 MB
// of what twenty window polls allocated.
//
// The list is kept beside the file's other answers, so a poll that only
// lists tables doesn't hold the whole parse: the Codex agent's drift
// listed its config's tables on every look, and over a Codex config.toml
// of ~11k projects that kept its 3 to 5 MB parse for as long as a page
// was open.
func TOMLTables(path string) ([]string, error) {
	a := tomlAnswersOf(path)
	if a != nil {
		if names, ok := a.getNames(); ok {
			return names, nil
		}
	}
	doc, err := tomlFileOf(path)
	if err != nil {
		return nil, err
	}
	if a != nil {
		a.setNames(doc.names)
	}
	return doc.names, nil
}

// TOMLTable is one ordinary table of a file EachTOMLTable read, shared
// with the file's kept parse, so read only.
type TOMLTable struct{ span *tomlTableSpan }

// Name is the table's name as TOMLTables lists it.
func (t TOMLTable) Name() string { return t.span.name }

// Scalar is the value of one scalar key as GetTOMLTable has it, "" when
// the table has none: the last of a key written twice, as the map holds.
func (t TOMLTable) Scalar(key string) string {
	for i := len(t.span.keys) - 1; i >= 0; i-- {
		if kv := &t.span.keys[i]; kv.scalar && kv.name == key {
			return kv.value
		}
	}
	return ""
}

// EachTOMLTable calls fn with each ordinary table, in the order
// TOMLTables lists them, from one look at the file and nothing built: an
// agent listing its config's tables asked GetTOMLTable for each, a stat
// and a map a table on every look.
func EachTOMLTable(path string, fn func(TOMLTable)) error {
	tables, err := tomlTablesOf(path)
	if err != nil {
		return err
	}
	for i := range tables {
		if !tables[i].array {
			fn(TOMLTable{&tables[i]})
		}
	}
	return nil
}

// GetTOMLTable returns the scalar keys of one table, or (nil, nil) when
// the file or table is absent. Read and parse errors are returned with the path.
// Strings are decoded; other scalars (booleans, numbers, dates, and times)
// retain their literal text. Arrays and inline tables are omitted.
// An array table with the requested name is a type error, not an absent table.
func GetTOMLTable(path, name string) (map[string]string, error) {
	a := tomlAnswersOf(path)
	if a != nil {
		if t, ok := a.getTable(name); ok {
			return t, nil
		}
	}
	tables, err := tomlTablesOf(path)
	if err != nil {
		return nil, err
	}
	table, ok := tomlTableNamed(tables, name)
	if !ok {
		if a != nil {
			a.setTable(name, nil)
		}
		return nil, nil
	}
	if table.array {
		return nil, fmt.Errorf("%s: line %d, column %d: %q is an array table, expected an ordinary table", path, table.from+1, table.column, name)
	}
	out := map[string]string{}
	for _, kv := range table.keys {
		if kv.scalar {
			out[kv.name] = kv.value
		}
	}
	if a != nil {
		a.setTable(name, out)
	}
	return out, nil
}

// TOMLTableKeys are the keys of one table as they are written, each with
// its value's own text (Raw) and the comment after it, arrays and inline
// tables too: what a writer puts back to leave a table as it is. None when
// the file or table is absent; an array table with the name is an error.
func TOMLTableKeys(path, name string) ([]KV, error) {
	tables, err := tomlTablesOf(path)
	if err != nil {
		return nil, err
	}
	table, ok := tomlTableNamed(tables, name)
	if !ok {
		return nil, nil
	}
	if table.array {
		return nil, fmt.Errorf("%s: line %d, column %d: %q is an array table, expected an ordinary table", path, table.from+1, table.column, name)
	}
	var out []KV
	for _, kv := range table.keys {
		key := kv.name
		if !tomlBare.MatchString(key) {
			// dotted, or with a part in quotes: as the file spells it
			key = strings.TrimSpace(strings.TrimSuffix(strings.TrimRight(kv.prefix, " \t"), "="))
		}
		out = append(out, KV{Path: key, Value: Raw(kv.text + strings.TrimRight(kv.suffix, " \t\r"))})
	}
	return out, nil
}

// SetTOMLTable replaces table `name` with the given keys where it is, the
// comments after its last key kept, or adds it at the end of the file, but
// before a block a comment leads into there (tomlTail). An existing array
// table with that name is rejected.
//
// A key whose value is an Inline table is merged into the spelling the file
// already has for it, rather than written inline beside it, which would
// define the key twice: when the file holds it as its own table
// ([name.key], which a replacement of [name] leaves where it is), each entry
// is set in that table, its other keys and comments kept; when the table
// holds it as dotted keys (key."x" = …), those lines are kept as written and
// each entry is set among them. Otherwise it is written inline.
func SetTOMLTable(path, name string, kvs ...KV) error {
	raw, err := Read(path)
	if err != nil {
		return err
	}
	lines := splitLines(string(raw))
	tables, err := parseTOMLTables(lines)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	table, err := parseTOMLTable(lines, name)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	type subtable struct {
		name    string
		entries Inline
	}
	var subs []subtable
	block := []string{"[" + name + "]"}
	for _, kv := range kvs {
		if in, ok := kv.Value.(Inline); ok {
			if _, ok := tomlTableNamed(tables, name+"."+kv.Path); ok {
				subs = append(subs, subtable{name + "." + kv.Path, in})
				continue
			}
			if dotted := tomlDotted(lines, table, kv.Path, in); dotted != nil {
				block = append(block, dotted...)
				continue
			}
		}
		block = append(block, kv.Path+" = "+tomlLiteral(kv.Value))
	}
	// the comments after the table's last key lead into the next header,
	// and stay where they are
	from, to := table.from, table.to
	if from >= 0 {
		to = tomlLead(lines, table)
	}
	var out []string
	if from < 0 {
		// new: at the end, but never after a block a comment leads into
		doc, err := parseTOMLFile(lines)
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		out = tomlInsert(lines, tomlTail(lines, doc, nil), block)
	} else {
		out = append(out, lines[:from]...)
		out = append(out, block...)
		if to < len(lines) && strings.TrimSpace(lines[to]) != "" {
			out = append(out, "")
		}
		out = append(out, lines[to:]...)
	}
	for _, sub := range subs {
		for _, e := range sub.entries {
			if out, err = setTOMLKeyLines(out, sub.name, e.Path, tomlString(e.Path), e.Value); err != nil {
				return fmt.Errorf("%s: %w", path, err)
			}
		}
	}
	return writeTOML(path, out)
}

// tomlDotted is the lines of table's dotted keys under key (key."x" = …),
// each as written, with in's entries set among them: one already there
// replaced in place, the rest added after them. Nil when there are none.
func tomlDotted(lines []string, table tomlTableSpan, key string, in Inline) []string {
	var kept [][]string // each dotted key's lines
	at := map[string]int{}
	for _, kv := range table.keys {
		if strings.HasPrefix(kv.name, key+".") {
			at[kv.name] = len(kept)
			kept = append(kept, lines[kv.from:kv.to])
		}
	}
	if kept == nil {
		return nil
	}
	for _, e := range in {
		if i, ok := at[key+"."+e.Path]; ok {
			kv := tomlKeyNamed(table, key+"."+e.Path)
			kept[i] = []string{kv.prefix + tomlLiteral(e.Value) + kv.suffix}
			continue
		}
		kept = append(kept, []string{key + "." + tomlString(e.Path) + " = " + tomlLiteral(e.Value)})
	}
	var out []string
	for _, k := range kept {
		out = append(out, k...)
	}
	return out
}

func tomlKeyNamed(table tomlTableSpan, name string) tomlKeySpan {
	for _, kv := range table.keys {
		if kv.name == name {
			return kv
		}
	}
	return tomlKeySpan{}
}

// SetTOMLKey sets one key of table `name` and leaves the table's other
// lines as they are. Replacing a value preserves its surrounding whitespace
// and trailing comment. New keys go after the last complete value; a missing
// table is added as SetTOMLTable adds one, while an array table with the
// same name is rejected.
func SetTOMLKey(path, name, key string, value any) error {
	raw, err := Read(path)
	if err != nil {
		return err
	}
	out, err := setTOMLKeyLines(splitLines(string(raw)), name, key, key, value)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return writeTOML(path, out)
}

// setTOMLKeyLines is SetTOMLKey on lines: the key named `key` (as the parser
// names it, quotes taken off) is set, and a new one is written as `spelled`.
func setTOMLKeyLines(lines []string, name, key, spelled string, value any) ([]string, error) {
	line := spelled + " = " + tomlLiteral(value)
	doc, err := parseTOMLFile(lines)
	if err != nil {
		return nil, err
	}
	table, err := tomlOrdinaryTable(doc.tables, name)
	if err != nil {
		return nil, err
	}
	if table.from < 0 {
		// new: at the end, but never after a block a comment leads into
		return tomlInsert(lines, tomlTail(lines, doc, nil), []string{"[" + name + "]", line}), nil
	}
	from, to := table.from+1, table.from+1
	for _, kv := range table.keys {
		if kv.name == key {
			from, to = kv.from, kv.to
			line = kv.prefix + tomlLiteral(value) + kv.suffix
			break
		}
		from, to = kv.to, kv.to
	}
	return append(append(append([]string{}, lines[:from]...), line), lines[to:]...), nil
}

// DelTOMLKey removes one key of table `name`, and the table with it when
// nothing else is left in it.
func DelTOMLKey(path, name, key string) error {
	raw, err := Read(path)
	if err != nil || raw == nil {
		return err
	}
	lines := splitLines(string(raw))
	table, err := parseTOMLTable(lines, name)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if table.from < 0 {
		return nil
	}
	out := append([]string{}, lines[:table.from+1]...)
	at := table.from + 1
	for _, kv := range table.keys {
		if kv.name == key {
			out = append(out, lines[at:kv.from]...)
			at = kv.to
		}
	}
	// the comments after the table's last key lead into the next header:
	// they are not what keeps the table, and stay as they are
	// (at is never past it: the key taken out is the last one at most)
	lead := tomlLead(lines, table)
	out = append(out, lines[at:lead]...)
	for _, line := range out[table.from+1:] {
		if strings.TrimSpace(line) != "" && !IsNote(line) {
			out = append(out, lines[lead:]...)
			return writeTOML(path, out)
		}
	}
	return DelTOMLTable(path, name)
}

// DelTOMLTable removes table `name` (header and body) if present.
// Child table and array-table blocks are outside that range and remain, and
// so do the comments after its last key, which lead into the next header.
func DelTOMLTable(path, name string) error {
	raw, err := Read(path)
	if err != nil || raw == nil {
		return err
	}
	lines := splitLines(string(raw))
	table, err := parseTOMLTable(lines, name)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	from := table.from
	if from < 0 {
		return nil
	}
	// the comments after its last key lead into the next header, and stay
	to := tomlLead(lines, table)
	// Take the blank lines before the header with it so no gap is left.
	for from > 0 && strings.TrimSpace(lines[from-1]) == "" {
		from--
	}
	out := append([]string{}, lines[:from]...)
	if to < len(lines) && len(out) > 0 && strings.TrimSpace(lines[to]) != "" {
		out = append(out, "")
	}
	out = append(out, lines[to:]...)
	return writeTOML(path, out)
}

// GetTOMLTop reads a top-level (pre-table) key from a TOML file. A string is
// decoded; any other value is its text as written, without a trailing
// comment, an array or inline table over several lines included. A file
// TOML's parser refuses is read line by line, as well as that goes.
func GetTOMLTop(path, key string) (string, bool) {
	a := tomlAnswersOf(path)
	if a != nil {
		if v, ok := a.getTop(key); ok {
			return v.v, v.ok
		}
	}
	doc, err := tomlFileOf(path)
	if err != nil {
		return getTOMLTopLines(path, key)
	}
	v := tomlTop{}
	for _, kv := range doc.root.keys {
		if kv.name == key {
			v = tomlTop{kv.text, true}
			if kv.scalar {
				v.v = kv.value
			}
			break
		}
	}
	if a != nil {
		a.setTop(key, v)
	}
	return v.v, v.ok
}

// getTOMLTopLines is GetTOMLTop for a file that isn't valid TOML: the first
// line that looks like `key = value` before one that looks like a header.
func getTOMLTopLines(path, key string) (string, bool) {
	raw, err := readHeld(path)
	if err != nil || raw == nil {
		return "", false
	}
	for _, line := range splitLines(string(raw)) {
		if tomlTable.MatchString(line) {
			break
		}
		if m := tomlKV.FindStringSubmatch(line); m != nil && strings.Trim(m[1], `"`) == key {
			return tomlValue(m[2]), true
		}
	}
	return "", false
}

// SetTOMLTop sets top-level keys in a TOML file, as strings. An existing key
// is replaced as a whole, its value's every line with it; new keys go right
// after the last existing top-level key's value, or first in the file when
// there is none. Every key is located in the file as it was read, so the
// edit is one write that either happens entirely or not at all.
func SetTOMLTop(path string, kvs ...KV) error {
	return setTOMLTop(path, false, kvs...)
}

// SetTOMLTopPreserving is SetTOMLTop with an existing key's spacing and trailing
// comment kept. New keys use the same spelling as SetTOMLTop.
func SetTOMLTopPreserving(path string, kvs ...KV) error {
	return setTOMLTop(path, true, kvs...)
}

func setTOMLTop(path string, preserve bool, kvs ...KV) error {
	raw, err := Read(path)
	if err != nil {
		return err
	}
	lines := splitLines(string(raw))
	doc, err := parseTOMLFile(lines)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	type span struct {
		to   int
		line string
	}
	replace := map[int]span{}
	var added []string
	addedAt := map[string]int{}
	at := 0
	if n := len(doc.root.keys); n > 0 {
		at = doc.root.keys[n-1].to
	}
	for _, kv := range kvs {
		line := kv.Path + " = " + tomlLiteral(kv.Value)
		found := false
		for _, k := range doc.root.keys {
			if k.name == kv.Path {
				if preserve {
					line = k.prefix + tomlLiteral(kv.Value) + k.suffix
				}
				replace[k.from] = span{k.to, line}
				found = true
				break
			}
		}
		switch i, ok := addedAt[kv.Path]; {
		case found:
		case ok:
			added[i] = line
		default:
			addedAt[kv.Path] = len(added)
			added = append(added, line)
		}
	}
	out := make([]string, 0, len(lines)+len(added))
	for i := 0; i < len(lines); {
		if i == at {
			out = append(out, added...)
			added = nil
		}
		if r, ok := replace[i]; ok {
			out = append(out, r.line)
			i = r.to
			continue
		}
		out = append(out, lines[i])
		i++
	}
	out = append(out, added...)
	return writeTOML(path, out)
}

// DelTOMLTop removes top-level (pre-table) keys, each with every line of its
// value.
func DelTOMLTop(path string, keys ...string) error {
	raw, err := Read(path)
	if err != nil || raw == nil {
		return err
	}
	lines := splitLines(string(raw))
	doc, err := parseTOMLFile(lines)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	drop := map[string]bool{}
	for _, k := range keys {
		drop[k] = true
	}
	var out []string
	at := 0
	for _, kv := range doc.root.keys {
		if drop[kv.name] {
			out = append(out, lines[at:kv.from]...)
			at = kv.to
		}
	}
	out = append(out, lines[at:]...)
	return writeTOML(path, out)
}

type tomlTableSpan struct {
	from, to int
	column   int // 1-based start of the table name.
	name     string
	array    bool
	keys     []tomlKeySpan
}

type tomlKeySpan struct {
	from, to       int // to is -1 until the next expression or EOF bounds the value.
	column         int // 1-based start of the key.
	name, value    string
	text           string // The value as written, from prefix to suffix.
	prefix, suffix string // Original text before and after the complete value.
	comment        int    // Column of a trailing comment, or -1 when absent.
	scalar         bool
}

// parseTOMLTable locates a table and its complete key/value expressions in
// the original lines. Ranges are [from, to); the table's from is -1 when absent.
// A child array table is a separate block, outside the target table's range;
// keeping it can implicitly recreate the parent after the parent is deleted.
func parseTOMLTable(lines []string, name string) (tomlTableSpan, error) {
	tables, err := parseTOMLTables(lines)
	if err != nil {
		return tomlTableSpan{}, err
	}
	return tomlOrdinaryTable(tables, name)
}

// tomlOrdinaryTable is parseTOMLTable of tables already parsed.
func tomlOrdinaryTable(tables []tomlTableSpan, name string) (tomlTableSpan, error) {
	if table, ok := tomlTableNamed(tables, name); ok {
		if table.array {
			return tomlTableSpan{}, fmt.Errorf("line %d, column %d: %q is an array table, expected an ordinary table", table.from+1, table.column, name)
		}
		return table, nil
	}
	return tomlTableSpan{from: -1, to: -1}, nil
}

func tomlTableNamed(tables []tomlTableSpan, name string) (tomlTableSpan, bool) {
	for _, table := range tables {
		if table.name == name {
			return table, true
		}
	}
	return tomlTableSpan{}, false
}

// tomlTablesOf is parseTOMLTables of a file, parsed again only once it
// changes: an agent's config can be large (Codex's lists every project it
// was trusted in) and is read field by field. Missing files are (nil, nil).
func tomlTablesOf(path string) ([]tomlTableSpan, error) {
	doc, err := tomlFileOf(path)
	return doc.tables, err
}

// tomlFileOf is parseTOMLFile of a file, kept as tomlTablesOf says. A missing
// file is an empty document and no error.
func tomlFileOf(path string) (tomlFile, error) {
	doc, err := readKept("toml file", path, func(b []byte) (tomlFile, error) {
		tomlParses.Add(1)
		// the parser reads the file's own bytes: joining the lines back
		// together and converting that to bytes copied the whole file
		// twice more on every parse
		src := TrimBOM(b)
		doc, err := parseTOMLSource(src, splitLines(string(src)))
		if err != nil {
			return tomlFile{}, fmt.Errorf("%s: %w", path, err)
		}
		// what is kept holds no slack and no piece of the file's text: a
		// key's prefix, suffix and text were slices of it, which kept the
		// whole file (1.5 MB of Codex's config, with its ~11k projects)
		// alive beside them, and the tables and names grew by append (#2278)
		doc.root.keys = keptKeys(doc.root.keys)
		tables := make([]tomlTableSpan, len(doc.tables))
		copy(tables, doc.tables)
		doc.tables = tables
		n := 0
		for i := range doc.tables {
			doc.tables[i].keys = keptKeys(doc.tables[i].keys)
			if !doc.tables[i].array {
				n++
			}
		}
		if n > 0 {
			doc.names = make([]string, 0, n)
		}
		for _, table := range doc.tables {
			if !table.array {
				doc.names = append(doc.names, table.name)
			}
		}
		return doc, nil
	})
	if errors.Is(err, fs.ErrNotExist) {
		return tomlFile{}, nil
	}
	tomlUsed()
	return doc, err
}

// keptKeys is keys to keep: each one's text, prefix and suffix copied out
// of the file's text, and no room past the last.
func keptKeys(keys []tomlKeySpan) []tomlKeySpan {
	keys = slices.Clip(keys)
	for i := range keys {
		k := &keys[i]
		k.text, k.prefix, k.suffix = strings.Clone(k.text), keptPiece(k.prefix), keptPiece(k.suffix)
	}
	return keys
}

// keptPiece is s copied, but the same few prefixes and suffixes (`key = `,
// "") a config repeats on every line are one string each.
func keptPiece(s string) string {
	if s == "" {
		return ""
	}
	return unique.Make(s).Value()
}

// parseTOMLTables finds both ordinary and array-table blocks in one parser pass.
// Only top-level expressions delimit edits, so lines inside multiline values
// cannot be mistaken for keys, comments, or table headers.
func parseTOMLTables(lines []string) ([]tomlTableSpan, error) {
	doc, err := parseTOMLFile(lines)
	return doc.tables, err
}

// tomlFile is a file's top-level (pre-table) keys, as the unnamed table root
// spanning [0, first header), and its table blocks in file order.
type tomlFile struct {
	root   tomlTableSpan
	tables []tomlTableSpan
	names  []string // TOMLTables
}

// parseTOMLFile is parseTOMLTables with the top-level keys too, located the
// same way: a key's range covers its whole value, however many lines it takes.
func parseTOMLFile(lines []string) (tomlFile, error) {
	return parseTOMLSource([]byte(strings.Join(lines, "\n")), lines)
}

// parseTOMLSource is parseTOMLFile of src, whose lines (split at "\n") are
// lines: the caller that already holds the text passes it, not a copy.
func parseTOMLSource(src []byte, lines []string) (tomlFile, error) {
	p, err := TOMLParser(src)
	if err != nil {
		return tomlFile{}, err
	}
	p.KeepComments = true
	shapeOf := tomlShaper(lines)
	root := tomlTableSpan{to: len(lines)}
	var tables []tomlTableSpan
	current := func() *tomlTableSpan {
		if len(tables) == 0 {
			return &root
		}
		return &tables[len(tables)-1]
	}
	finishKey := func(to int) error {
		table := current()
		if len(table.keys) == 0 {
			return nil
		}
		kv := &table.keys[len(table.keys)-1]
		if kv.to != -1 {
			return nil
		}
		// Array nodes have no complete Raw range. The next expression (including
		// standalone comments) bounds the value; only trailing blank lines remain.
		kv.to = to
		for kv.to > kv.from+1 && strings.TrimSpace(lines[kv.to-1]) == "" {
			kv.to--
		}
		if kv.to <= kv.from {
			return fmt.Errorf("line %d, column %d: cannot locate the end of the TOML value", kv.from+1, kv.column)
		}
		last := lines[kv.to-1]
		end := len(last)
		if kv.comment >= 0 {
			end = kv.comment
		}
		// Comments come from parser nodes, so '#' inside a string is part of
		// the value. Keep all whitespace between the closing value and comment.
		end = len(strings.TrimRight(last[:end], " \t\r"))
		kv.suffix = last[end:]
		text := strings.Join(lines[kv.from:kv.to], "\n")
		kv.text = text[len(kv.prefix) : len(text)-len(kv.suffix)]
		return nil
	}
	// a key's dotted name, and a table's, built in one buffer each that
	// every expression reuses: a part each, joined after, was three
	// allocations a key over Codex's ~11k projects
	var name, rawName []byte
	for p.NextExpression() {
		expr := p.Expression()
		keyRange := expr.Raw
		name, rawName = name[:0], rawName[:0]
		if expr.Kind != unstable.Comment {
			first := true
			for keys := expr.Key(); keys.Next(); {
				key := keys.Node()
				if first {
					keyRange = key.Raw
				} else {
					name, rawName = append(name, '.'), append(rawName, '.')
				}
				first = false
				name = append(name, key.Data...)
				// A table's name is the parser's own key text, so a quoted part keeps
				// its quotes, while the whitespace a header may put around its dots,
				// as in `[ a . b ]`, is not part of the name.
				rawName = append(rawName, p.Raw(key.Raw)...)
				keyRange.Length = key.Raw.Offset + key.Raw.Length - keyRange.Offset
			}
		}
		shape := shapeOf(keyRange)
		i := shape.Start.Line - 1
		if err := finishKey(i); err != nil {
			return tomlFile{}, err
		}
		switch expr.Kind {
		case unstable.Table, unstable.ArrayTable:
			current().to = i
			tables = append(tables, tomlTableSpan{
				from: i, to: len(lines), name: string(rawName),
				column: shape.Start.Column,
				array:  expr.Kind == unstable.ArrayTable,
			})
		case unstable.KeyValue:
			table := current()
			value := expr.Value()
			// Start after the parsed key, which may itself contain '='.
			_, valueText, _ := strings.Cut(lines[i][shape.End.Column-1:], "=")
			start := len(lines[i]) - len(strings.TrimLeft(valueText, " \t"))
			kv := tomlKeySpan{
				from: i, to: -1, name: string(name),
				column: shape.Start.Column,
				prefix: lines[i][:start], comment: -1,
				value: string(value.Data), scalar: value.Kind != unstable.Array && value.Kind != unstable.InlineTable,
			}
			if comment := expr.Next(); comment != nil && comment.Kind == unstable.Comment {
				kv.comment = shapeOf(comment.Raw).Start.Column - 1
			}
			table.keys = append(table.keys, kv)
		}
	}
	if err := p.Error(); err != nil {
		return tomlFile{}, tomlParseError(p, err)
	}
	if err := finishKey(len(lines)); err != nil {
		return tomlFile{}, err
	}
	return tomlFile{root: root, tables: tables}, nil
}

// tomlShaper is the parser's Shape for the document of lines, found from
// where each line starts rather than by counting the newlines before each
// range, as Shape does: that is a pass over the file for each key, which
// took a third of a second on a 1.5 MB config.toml of Codex's.
func tomlShaper(lines []string) func(unstable.Range) unstable.Shape {
	starts := make([]int, len(lines))
	for i, off := 1, 0; i < len(lines); i++ {
		off += len(lines[i-1]) + 1
		starts[i] = off
	}
	at := func(off int) unstable.Position {
		i := sort.Search(len(starts), func(i int) bool { return starts[i] > off }) - 1
		return unstable.Position{Offset: off, Line: i + 1, Column: off - starts[i] + 1}
	}
	return func(r unstable.Range) unstable.Shape {
		return unstable.Shape{Start: at(int(r.Offset)), End: at(int(r.Offset + r.Length))}
	}
}

func tomlParseError(p *unstable.Parser, err error) error {
	pe, ok := err.(*unstable.ParserError)
	if !ok {
		return err
	}
	data := p.Data()
	// Empty highlights are used for EOF errors. Do not pass them to Range:
	// the parser's slice-offset calculation can panic on a nil highlight.
	pos := unstable.Position{
		Offset: len(data), Line: bytes.Count(data, []byte{'\n'}) + 1,
		Column: len(data) - bytes.LastIndexByte(data, '\n'),
	}
	if len(pe.Highlight) > 0 {
		pos = p.Shape(p.Range(pe.Highlight)).Start
	}
	return fmt.Errorf("line %d, column %d: %w", pos.Line, pos.Column, err)
}

// writeTOML validates the exact bytes before any filesystem changes. Decoding
// also checks duplicate keys and conflicting definitions; it never rewrites
// the document, so comments and formatting survive validation unchanged.
//
// The file ends as it did: the blank lines after its last line that isn't
// blank are its own, and an edit keeps them (tomlEnding). Another tool can
// check them: moshi-hook writes its Kimi Code block ending in a blank line
// and compares the file's whole tail with it, so a trailing "\n\n" trimmed
// to "\n" reads "hooks out of date" (@CNSA0422 on X).
func writeTOML(path string, lines []string) error {
	orig, _ := Read(path)
	return writeTOMLFrom(path, lines, string(orig), splitLines(string(orig)))
}

// writeTOMLFrom is writeTOML for lines edited from base, which is the file
// as it was read (orig) unless the edit moved things first (tomlLift): the
// ending kept is base's.
func writeTOMLFrom(path string, lines []string, orig string, base []string) error {
	lines = tomlEnding(markTOML(lines, orig), base)
	data := []byte(joinLinesLike(lines, orig))
	if err := validateTOML(data); err != nil {
		return fmt.Errorf("%s: edited TOML is invalid: %w", path, err)
	}
	return WriteAtomic(path, data)
}

// WriteTOMLFile writes lines back as a TOML file, validating the result first
// so an edit that would leave the document invalid is refused rather than
// saved. Line endings follow the file's existing ones (joinLinesLike).
func WriteTOMLFile(path string, lines []string) error {
	return writeTOML(path, lines)
}

// SplitLines splits file text into lines the way the TOML editors here do,
// keeping a trailing newline as an empty final element.
func SplitLines(s string) []string { return splitLines(s) }

func validateTOML(data []byte) error {
	// Check syntax first so EOF errors use the same nil-highlight-safe
	// diagnostics as reads, before the decoder checks TOML definitions.
	p, err := TOMLParser(data)
	if err != nil {
		return err
	}
	for p.NextExpression() {
	}
	if err := p.Error(); err != nil {
		return tomlParseError(p, err)
	}
	if err := validateTOMLDefinitions(data); err != nil {
		if de, ok := err.(*toml.DecodeError); ok {
			line, column := de.Position()
			return fmt.Errorf("line %d, column %d: %w", line, column, err)
		}
		return err
	}
	return nil
}

// tomlLead is where the comments after block's body start: the first line
// past its last key (past its header, when it has none) that isn't blank,
// or block.to when only blank lines are left there. Those comments lead
// into the next header, as another tool's comment-delimited block in Kimi
// Code's config.toml does (# moshi-hook: managed Kimi hook - do not edit,
// kimi-plugin-cc's # === BEGIN ... ===), so a table taken out or written
// again ends here and they stay (#5614).
func tomlLead(lines []string, block tomlTableSpan) int {
	from := block.from + 1
	if n := len(block.keys); n > 0 && block.keys[n-1].to > from {
		from = block.keys[n-1].to
	}
	for from < block.to && strings.TrimSpace(lines[from]) == "" {
		from++
	}
	return from
}

// tomlEnding is lines ending as base does: the blank lines after base's
// last line that isn't blank, the empty last element splitLines leaves for
// the final newline included, in place of lines' own. When either is blank
// throughout, lines are left as they are.
func tomlEnding(lines, base []string) []string {
	body, kept := trimBlank(lines), trimBlank(base)
	if len(body) == 0 || len(kept) == 0 {
		return lines
	}
	end := base[len(kept):]
	if len(end) == 0 {
		// no newline at the end: joinLines gives it one, as before
		return lines
	}
	return append(slices.Clone(body), end...)
}

func trimBlank(lines []string) []string {
	for len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

// Raw is a TOML value written as it is: an array or an inline table the
// caller has already spelled out.
type Raw string

// Inline is an inline table, its keys in order, each written quoted. Given
// to SetTOMLTable it is merged into the spelling the file already has for
// the key (see there).
type Inline []KV

func tomlLiteral(v any) string {
	switch x := v.(type) {
	case Raw:
		return string(x)
	case Inline:
		parts := make([]string, len(x))
		for i, e := range x {
			parts[i] = tomlString(e.Path) + " = " + tomlLiteral(e.Value)
		}
		return "{ " + strings.Join(parts, ", ") + " }"
	case bool:
		return strconv.FormatBool(x)
	case int:
		return strconv.Itoa(x)
	}
	return tomlString(toString(v))
}

// tomlString spells s as a TOML basic string. Go's strconv.Quote is not a
// substitute: it escapes a control byte as \x01, and TOML defines no \x
// escape, so such a value leaves a file no TOML parser reads. writeTOML
// refuses that file before any change reaches the disk, so the config is
// never corrupted, but the edit then cannot be made at all — an agent's own
// value has to be writable. Escapes taken from the TOML spec; anything else
// that is printable, including non-ASCII, is written as it is.
func tomlString(s string) string {
	var b strings.Builder
	b.Grow(len(s) + 2)
	b.WriteByte('"')
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		i += size
		if r == utf8.RuneError && size == 1 {
			// One byte that is not part of a rune: TOML has no escape for a
			// single byte, only for code points, so a value that is not valid
			// UTF-8 cannot be written. It is left as it is, and writeTOML
			// refuses the file, rather than being quietly replaced by U+FFFD.
			b.WriteByte(s[i-size])
			continue
		}
		switch r {
		case '\b':
			b.WriteString(`\b`)
		case '\t':
			b.WriteString(`\t`)
		case '\n':
			b.WriteString(`\n`)
		case '\f':
			b.WriteString(`\f`)
		case '\r':
			b.WriteString(`\r`)
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		default:
			if r < 0x20 || r == 0x7f {
				fmt.Fprintf(&b, `\u%04X`, r)
				continue
			}
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

// Table is one TOML table: its header name and its keys, in order.
type Table struct {
	Name string
	KVs  []KV
}

// SetTOMLTables makes the ordinary and array tables whose names begin with
// one of the prefixes the given tables, in one write: a set of tables magpie
// owns as a whole (one per model of its catalog), which would otherwise be
// rewritten once per table. With no tables it only removes. See
// SetTOMLTablesMatching for where each one goes.
func SetTOMLTables(path string, prefixes []string, tables []Table) error {
	return SetTOMLTablesMatching(path, nil, prefixes, tables)
}

// SetTOMLTablesMatching makes the tables whose names are exact matches or
// begin with one of prefixes the given tables, in one write.
//
// Each given table already in the file is written again where it is, and
// one no longer given is taken out; the comments after a table's last key
// stay, as they lead into the next header (#5614). A given table new to the
// file goes right after the last of these tables, else where tomlTail says.
// One that sits after where tomlTail says, which every write before 0.1.5239
// put there, is moved before it once (tomlLift), and stays there from then
// on. Nothing of magpie's is moved to the end of the file: a tool that
// keeps a block of its own at the end and checks that it is the file's tail
// (moshi-hook's "# moshi-hook: managed Kimi hook - do not edit" in Kimi
// Code's config.toml, @CNSA0422 on X) found magpie's tables after it on
// every sync, said "kimi: hooks out of date" and wrote its block again.
func SetTOMLTablesMatching(path string, names, prefixes []string, tables []Table) error {
	raw, err := Read(path)
	if err != nil {
		return err
	}
	lines := splitLines(string(raw))
	doc, err := parseTOMLFile(lines)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	owned := tomlOwned(names, prefixes)
	if lifted, moved := tomlLift(lines, doc, owned); moved {
		lines = lifted
		if doc, err = parseTOMLFile(lines); err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
	}
	blocks := doc.tables
	given := map[string]int{}
	for i, t := range tables {
		if _, ok := given[t.Name]; !ok {
			given[t.Name] = i
		}
	}
	placed := make([]bool, len(tables))
	top := len(lines)
	if len(blocks) > 0 {
		top = blocks[0].from
	}
	out := append([]string{}, lines[:top]...)
	// at is where the given tables new to the file go: past the body of
	// the last owned table, before the comments after it
	at, found, gap := -1, false, false
	for _, block := range blocks {
		if !owned(block.name) {
			if gap && len(out) > 0 {
				out = append(out, "")
			}
			gap = false
			out = append(out, lines[block.from:block.to]...)
			continue
		}
		found = true
		if i, ok := given[block.name]; ok && !placed[i] && !block.array {
			// written again where it is, after whatever was above it
			placed[i] = true
			if n := len(out); n > 0 && !tomlBlankOrComment(out[n-1]) {
				out = append(out, "")
			}
			out = append(out, tomlTableLines(tables[i])...)
		} else {
			out = trimBlank(out)
		}
		at = len(out)
		gap = true
		if lead := tomlLead(lines, block); lead < block.to {
			if len(out) > 0 {
				out = append(out, "")
			}
			out = append(out, lines[lead:block.to]...)
			gap = false
		}
	}
	if !found && len(tables) == 0 {
		return nil
	}
	var fresh [][]string
	for i, t := range tables {
		if !placed[i] {
			fresh = append(fresh, tomlTableLines(t))
		}
	}
	if at < 0 {
		// none of these in the file: out is lines as they were
		at = tomlTail(lines, doc, owned)
	}
	if len(fresh) > 0 {
		out = tomlInsert(out, at, fresh...)
	}
	out = trimBlank(out)
	if len(out) > 0 {
		out = append(out, "")
	}
	return writeTOMLFrom(path, out, string(raw), lines)
}

// tomlTableLines is t as written: its header, then each key.
func tomlTableLines(t Table) []string {
	out := []string{"[" + t.Name + "]"}
	for _, kv := range t.KVs {
		out = append(out, kv.Path+" = "+tomlLiteral(kv.Value))
	}
	return out
}

// tomlBlankOrComment says whether line is blank or a comment of its own.
func tomlBlankOrComment(line string) bool {
	s := strings.TrimSpace(line)
	return s == "" || strings.HasPrefix(s, "#")
}

// tomlTail is the line a table new to the file goes before: the end of the
// file, or, when a comment leads straight into a header, the first line of
// the comment over the first table of the last run of them (tomlTailRun).
// Such a comment is how a tool marks a block of its own (moshi-hook's
// "# moshi-hook: managed Kimi hook - do not edit", kimi-plugin-cc's
// "# === BEGIN ... ===" in Kimi Code's config.toml), and moshi-hook wants
// its block to stay the file's tail. So a new table goes before the run,
// and everything from its first comment to the end of the file stays as it
// was.
func tomlTail(lines []string, doc tomlFile, skip func(string) bool) int {
	at, _ := tomlTailRun(lines, doc, skip)
	return at
}

// tomlTailRun is where the last run of tables a comment leads into starts,
// and the run's tables (indexes into doc.tables, in order), or the end of
// the file and none. A table's comment is the run of comment lines right
// above its header, with no blank line between, after the previous table's
// last key; magpie's own notes are not one, and a table skip says is
// magpie's is passed over. The run is the last table with such a comment
// and the ones before it with the same comment: moshi-hook writes one
// "# moshi-hook: managed Kimi hook - do not edit" over each of its fourteen
// [[hooks]], and a table put before the last of them only (@CNSA0422 on X,
// magpie 0.1.5239) split its block.
func tomlTailRun(lines []string, doc tomlFile, skip func(string) bool) (int, []int) {
	// lead is where the comment over table i starts, and its text
	lead := func(i int) (int, string) {
		prev := doc.root
		prev.from = -1
		if i > 0 {
			prev = doc.tables[i-1]
		}
		floor := prev.from + 1
		if n := len(prev.keys); n > 0 && prev.keys[n-1].to > floor {
			floor = prev.keys[n-1].to
		}
		j := doc.tables[i].from
		var text []string
		for j > floor {
			s := strings.TrimSpace(lines[j-1])
			if !strings.HasPrefix(s, "#") || IsNote(s) {
				break
			}
			text = append(text, s)
			j--
		}
		return j, strings.Join(text, "\n")
	}
	skipped := func(i int) bool { return skip != nil && skip(doc.tables[i].name) }
	for i := len(doc.tables) - 1; i >= 0; i-- {
		if skipped(i) {
			continue
		}
		at, comment := lead(i)
		if at == doc.tables[i].from {
			continue
		}
		run := []int{i}
		for k := i - 1; k >= 0; k-- {
			if skipped(k) {
				continue
			}
			from, c := lead(k)
			if from == doc.tables[k].from || c != comment {
				break
			}
			run = append([]int{k}, run...)
			at = from
		}
		return at, run
	}
	return len(lines), nil
}

// LiftTOMLTables moves the tables whose names are exact matches or begin
// with one of prefixes, each as it is, user's keys and all, from after the
// block at the file's end (tomlTail) to right before it. A magpie before
// 0.1.5239 appended its tables at the end, after such a block, and
// 0.1.5239 left them there (Kimi Code's [providers.magpie] and
// [secondary_model]) or put them inside it; moshi-hook then kept saying
// "hooks out of date" (@CNSA0422 on X). Nothing is written when none is
// there.
func LiftTOMLTables(path string, names, prefixes []string) error {
	raw, err := Read(path)
	if err != nil || raw == nil {
		return err
	}
	lines := splitLines(string(raw))
	doc, err := parseTOMLFile(lines)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	out, moved := tomlLift(lines, doc, tomlOwned(names, prefixes))
	if !moved {
		return nil
	}
	return writeTOMLFrom(path, out, string(raw), out)
}

// tomlOwned says whether a table's name is one of names or begins with one
// of prefixes.
func tomlOwned(names, prefixes []string) func(string) bool {
	return func(name string) bool {
		if slices.Contains(names, name) {
			return true
		}
		for _, p := range prefixes {
			if strings.HasPrefix(name, p) {
				return true
			}
		}
		return false
	}
}

// tomlLift is lines with every table owned says is magpie's that sits past
// tomlTail moved, from its header to its last key, to right before it; the
// comments after its last key stay where they are, as they lead into the
// next header. When the file ended in one of them, it now ends where the
// block it followed does, with the blank lines the block puts between its
// own tables after it: moshi-hook's ends in one, which its check of the
// file's tail wants.
func tomlLift(lines []string, doc tomlFile, owned func(string) bool) ([]string, bool) {
	tail, run := tomlTailRun(lines, doc, owned)
	var moved [][]string
	var out []string
	at, last := 0, -1 // lines copied up to; the last table left in place
	for i, block := range doc.tables {
		if !owned(block.name) || block.from < tail {
			last = i
			continue
		}
		lead := tomlLead(lines, block)
		out = append(out, lines[at:block.from]...)
		moved = append(moved, trimBlank(slices.Clone(lines[block.from:lead])))
		at = lead
	}
	if len(moved) == 0 {
		return lines, false
	}
	out = append(out, lines[at:]...)
	if at == len(lines) {
		// the file ended in a moved table
		out = trimBlank(out)
		if n := len(run); n > 1 && last == run[n-1] {
			for k := tomlRunGap(lines, doc, run); k > 0; k-- {
				out = append(out, "")
			}
		}
		out = append(out, "")
	}
	return tomlInsert(out, tail, moved...), true
}

// tomlRunGap is how many blank lines a run of tables (tomlTailRun) puts
// between its last two: what the run's last table ends in, as its tool
// wrote it.
func tomlRunGap(lines []string, doc tomlFile, run []int) int {
	n := 0
	for j := doc.tables[run[len(run)-1]].from; j > 0; j-- {
		s := strings.TrimSpace(lines[j-1])
		if s == "" {
			n++
		} else if !strings.HasPrefix(s, "#") || n > 0 {
			break
		}
	}
	return n
}

// tomlInsert is lines with tables put in before line at, one blank line
// around each.
func tomlInsert(lines []string, at int, tables ...[]string) []string {
	out := trimBlank(append([]string{}, lines[:at]...))
	for _, t := range tables {
		if len(out) > 0 {
			out = append(out, "")
		}
		out = append(out, t...)
	}
	rest := lines[at:]
	for len(rest) > 0 && strings.TrimSpace(rest[0]) == "" {
		rest = rest[1:]
	}
	if len(rest) == 0 {
		return append(out, "")
	}
	return append(append(out, ""), rest...)
}
