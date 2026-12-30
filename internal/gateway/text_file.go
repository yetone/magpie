package gateway

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"html"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/tidwall/gjson"
)

// A text file attached to a message (a Chat `file` part, a Responses
// `input_file`, a Gemini inlineData) went only to an upstream of the
// client's own API: every other one was told of it in words ("[attachment
// text/markdown]"), so the model answered that it couldn't open the file
// (plugins#3133). It is text, which every model reads: it goes as the text
// it holds, under its name, before anything reads the body, so its values
// are masked as the message's are.

// textFileMax is the longest text file written so, in bytes: a longer one
// goes on as the file it came as.
const textFileMax = 1 << 20

// attachedText is a file part's data (a data: URL, or bare base64) as the
// text to send, or false for a file that is no UTF-8 text: a PDF, an
// archive, a recording. typ is its type where it isn't in data. Its bytes
// decide for every type but a medium's own (ownMedium).
func attachedText(data, typ, name string) (string, bool) {
	if rest, ok := strings.CutPrefix(data, "data:"); ok {
		head, tail, _ := strings.Cut(rest, ",")
		if ownMedium(head) {
			return "", false
		}
		if !strings.HasSuffix(head, ";base64") {
			if len(tail) > 3*textFileMax {
				return "", false
			}
			plain, err := url.PathUnescape(tail)
			if err != nil {
				return "", false
			}
			return fileText([]byte(plain), name)
		}
		data = tail
	}
	if data == "" || ownMedium(typ) || len(data) > base64.StdEncoding.EncodedLen(textFileMax) {
		return "", false
	}
	std := data
	if s, ok := stdBase64(data); ok {
		std = s
	}
	// the first bytes turn a PDF or an archive away before the whole of it
	// is decoded
	if n := min(len(std), 64) &^ 3; n > 0 {
		b, err := base64.StdEncoding.DecodeString(std[:n])
		if err != nil || bytes.HasPrefix(b, []byte("%PDF-")) || bytes.IndexByte(b, 0) >= 0 {
			return "", false
		}
	}
	b, err := base64.StdEncoding.DecodeString(std)
	if err != nil {
		return "", false
	}
	return fileText(b, name)
}

// ownMedium is whether a file of type mt goes as itself wherever it can,
// whatever its bytes: a picture (but an SVG, which is text no vendor takes
// as one), a recording, a video (but a browser's name for a .ts file), a
// PDF, an Office file.
func ownMedium(mt string) bool {
	mt = mediaTypeOf(mt)
	major, _, _ := strings.Cut(mt, "/")
	switch major {
	case "audio":
		return true
	case "image":
		return mt != "image/svg+xml"
	case "video":
		return mt != "video/mp2t"
	}
	return mt == "application/pdf" || officeMediaTypes[mt]
}

// fileText is a text file's bytes as they go in a message.
func fileText(b []byte, name string) (string, bool) {
	b = bytes.TrimPrefix(b, []byte("\ufeff"))
	if len(b) == 0 || len(b) > textFileMax || !utf8.Valid(b) || bytes.IndexByte(b, 0) >= 0 || bytes.HasPrefix(b, []byte("%PDF-")) {
		return "", false
	}
	open := "<file>"
	if name = strings.Join(strings.Fields(name), " "); name != "" {
		open = `<file name="` + html.EscapeString(name) + `">`
	}
	return open + "\n" + strings.TrimSuffix(string(b), "\n") + "\n</file>", true
}

// geminiTextFiles is a Gemini request with each text file a turn has
// inline written as a text part; the body as it came when there is none.
func geminiTextFiles(body []byte) []byte {
	if !bodyHas(body, `"inlineData"`) && !bodyHas(body, `"inline_data"`) || !jsonValid(body) {
		return body
	}
	var edits []rawEdit
	gjson.GetBytes(body, "contents").ForEach(func(_, turn gjson.Result) bool {
		turn.Get("parts").ForEach(func(_, part gjson.Result) bool {
			in := part.Get("inlineData")
			if !in.Exists() {
				in = part.Get("inline_data")
			}
			if part.Index <= 0 || in.Get("data").Str == "" {
				return true
			}
			name := in.Get("displayName").Str
			if name == "" {
				name = in.Get("display_name").Str
			}
			typ := in.Get("mimeType").Str
			if typ == "" {
				typ = in.Get("mime_type").Str
			}
			if s, ok := attachedText(in.Get("data").Str, typ, name); ok {
				b, _ := json.Marshal(map[string]any{"text": s})
				edits = append(edits, rawEdit{part.Index, part.Index + len(part.Raw), part.Raw, string(b)})
			}
			return true
		})
		return true
	})
	return editedBody(body, edits)
}
