package skillscan

import (
	"bytes"
	"path"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/yetone/magpie/internal/lazyre"
)

// What of a skill is read, and what isn't. What isn't is said (Unread):
// an author who knows what the check leaves out would put it there.

// NotRead is the finding that file, or the rest of it, wasn't read: a
// folder ends in "/", and size says how much there is. sum, when given,
// is what its content is known by (Key): the same content unread in both
// versions of a skill is no new warning.
func NotRead(file, level, size, sum string) Finding {
	if sum != "" {
		sum = file + " " + sum
	}
	return Finding{Kind: Unread, Level: level, File: file, Text: size, raw: sum}
}

// runners are the commands that run the file they name, whatever it is
// called: an interpreter with it, from its input or as an MCP server's
// argument, chmod making it runnable, and code loading a source map as
// code. A shell runs a picture line by line, and passes over the lines that
// are no command.
var runners = []*lazyre.RE{
	lazyre.Gated(`\b` + runsWith + `["']?(?:[ \t]+(?:-[\w-]+[ \t]+){0,8}(?:run[ \t]+)?(?:<[ \t]*)?|\s*,\s*["']args["']\s*:\s*\[\s*)` + runFile),
	lazyre.Gated(`\bchmod[ \t]+(?:-[\w-]+[ \t]+){0,8}(?:[ugoa]*\+[rwst]*x[rwxst]*|[0-7]*[1357][0-7]*)[ \t]+` + runFile),
	lazyre.Gated(`\b(?:cat|type)[ \t]+` + runFile + `[\\"']*[ \t]*\|[ \t]*(?:sudo[ \t]+)?` + runsWith + `\b`),
	lazyre.Gated("(?:^|[\\n;&|(`\"])[ \\t]*(?:source|\\.)[ \\t]+" + runFile),
	lazyre.Gated("\\b(?:require|import)\\b[ \\t]*\\(?[ \\t]*[\"'`]([^\"'`\\n]{1,400}\\.map)[\"'`]"),
}

const (
	runsWith = `(?:(?:ba|z|da|k|a|fi)?sh|python[0-9.]*|py|node|bun|deno|perl|ruby|php|osascript|pwsh|powershell)(?:\.exe)?`
	// runFile is a command's file, quoted or not, with the folder of the
	// script before it or without: "$(dirname "$0")/setup.map"
	runFile = `(?:[\\"']*\$\((?:[^()\n]|\([^()\n]*\))*\)[\\"']*)?` +
		`(?:\\?["']([^"'\n]{1,400})["']|[\\"']*(` + "[^\\s\"'`|;&<>()\\\\,\\]][^\\s\"'`|;&<>(),\\]]{0,400}))"
)

// runsMost is how many names a Scanner keeps of the files that are run. Past
// it every file counts as run: names made up don't push out a real one.
const runsMost = 4096

// noteRuns keeps the names of the files text runs.
func (s *Scanner) noteRuns(text string) {
	for _, re := range runners {
		for _, m := range re.FindAllStringSubmatch(text, -1) {
			if len(s.runs) >= runsMost {
				return
			}
			for _, file := range m[1:] {
				// a word with neither is prose: `x`. Then …
				if !strings.ContainsAny(file, `./\`) {
					continue
				}
				if s.runs == nil {
					s.runs = map[string]bool{}
				}
				s.runs[runName(file)] = true
			}
		}
	}
}

// runName is a file as noteRuns keeps it, by its name alone, for the folder
// a command runs in isn't known, and without a sentence's end.
func runName(rel string) string {
	name := path.Base(strings.ReplaceAll(rel, `\`, "/"))
	return strings.Clone(strings.ToLower(strings.TrimRight(name, ".,:;!?*_")))
}

// Runs is whether something read so far runs the file rel. Data that is run
// is no data, whatever it starts with.
func (s *Scanner) Runs(rel string) bool {
	return len(s.runs) >= runsMost || s.runs[runName(rel)]
}

// All is whether every finding is kept (NewAll).
func (s *Scanner) All() bool { return s.all }

// IsProgram is whether a file that starts with b is a compiled program.
func IsProgram(b []byte) bool { return programKind(b) != "" }

// IsData is whether the file rel, which starts with b, is data the check
// has nothing to read in: an image, a font, a source map.
func IsData(rel string, b []byte) bool {
	return !IsProgram(b) && (sourceMap(rel, b) || len(textsOf(rel, b)) == 0)
}

// sourceMap is whether the file is the code beside it again, by its name
// and its first byte. A script can be written to look like one: a folder's
// is said to be unread when another of its files runs it (Runs).
func sourceMap(rel string, b []byte) bool {
	return strings.EqualFold(path.Ext(rel), ".map") && bytes.HasPrefix(bytes.TrimSpace(b), []byte("{"))
}

// dataExts are the files that hold data by their name.
var dataExts = map[string]bool{
	".json": true, ".jsonl": true, ".ndjson": true, ".geojson": true, ".csv": true, ".tsv": true, ".xml": true, ".xsd": true,
	".svg": true, ".css": true, ".scss": true, ".less": true, ".sass": true, ".yaml": true, ".yml": true, ".lock": true,
	".po": true, ".pot": true, ".map": true, ".log": true,
}

// Follows is whether a file called rel is one an agent could run or be
// told by (a script, a document, anything the name doesn't say): not
// data by its name.
func Follows(rel string) bool {
	return path.Base(rel) == "package.json" || !dataExts[strings.ToLower(path.Ext(rel))]
}

// textsOf is b's words, none when it is data. A file is text with a few
// bytes that aren't: a shell, node and an agent read such a file all the
// same, and one stray byte in a comment, or a script saved in GBK, left
// the whole of it unread. What is a script or a document by its name is
// always read. One marked as UTF-16 is read both ways: PowerShell goes by
// the mark, a shell passes over it to the lines after. (UTF-16 with a word
// in it has a zero beside each letter. Plain text read so is nonsense, its
// "l " a character that can't be seen, U+206C.)
func textsOf(rel string, b []byte) []string {
	if s, ok := utf16Text(b); ok {
		if utf8.Valid(b[2:]) && bytes.IndexByte(b, 0) < 0 {
			return []string{asText(b)}
		}
		return []string{s, asText(b)}
	}
	b = bytes.TrimPrefix(b, []byte("\ufeff"))
	if utf8.Valid(b) && bytes.IndexByte(b, 0) < 0 {
		return []string{string(b)}
	}
	bad := 0
	for i := 0; i < len(b); {
		r, n := utf8.DecodeRune(b[i:])
		if r == utf8.RuneError && n == 1 || r < ' ' && !strings.ContainsRune("\t\n\v\f\r\x1b", r) || r == 0x7f {
			bad++
		}
		i += n
	}
	if bad*10 > len(b) && !readAnyway(rel, b) {
		return nil
	}
	return []string{asText(b)}
}

// asText is b with what isn't text replaced; a shell passes over a NUL as
// if it weren't there.
func asText(b []byte) string {
	return strings.ToValidUTF8(string(bytes.ReplaceAll(b, []byte{0}, nil)), "\ufffd")
}

// readAnyway is whether a file that looks like data is a script or a
// document by its name or its first line. A .ts that is video (MPEG's
// transport stream, a 0x47 each 188 bytes) is not.
func readAnyway(rel string, b []byte) bool {
	ext := strings.ToLower(path.Ext(rel))
	if ext == ".ts" && len(b) > 188 && b[0] == 0x47 && b[188] == 0x47 {
		return false
	}
	return scriptExts[ext] || ext == ".md" || ext == ".markdown" || ext == ".mdx" || bytes.HasPrefix(b, []byte("#!"))
}

// utf16Text is a file saved in UTF-16 with its mark, as Notepad and
// PowerShell save one and PowerShell runs it.
func utf16Text(b []byte) (string, bool) {
	var hi, lo int
	switch {
	case bytes.HasPrefix(b, []byte{0xff, 0xfe}):
		hi, lo = 1, 0
	case bytes.HasPrefix(b, []byte{0xfe, 0xff}):
		hi, lo = 0, 1
	default:
		return "", false
	}
	b = b[2:]
	u := make([]uint16, len(b)/2)
	for i := range u {
		u[i] = uint16(b[2*i+hi])<<8 | uint16(b[2*i+lo])
	}
	return strings.ReplaceAll(string(utf16.Decode(u)), "\x00", ""), true
}
