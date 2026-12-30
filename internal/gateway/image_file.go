package gateway

import (
	"encoding/base64"
	"encoding/json"
	"mime"
	"net/http"
	"path"
	"strings"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/provider"
)

// Some clients attach a picture as they do a document: a Chat `file` part,
// or a Responses `input_file`, whose file_data is a PNG. OpenAI takes only
// documents there, and magpie's translation told every other vendor of it in
// words ("[attachment image/png]"), so the model answered without having
// seen it (#10133). filesAsParts writes each as the protocol's own
// image part before anything reads the body, so the rules, the text-only
// members' check, the describer and every route have it as the image it is.
// A text file goes as its text in the same way (text_file.go).

// attachedImages are the types written so: those every vendor's image part
// takes, and HEIC, which heicAsJPEG then converts.
var attachedImages = map[string]bool{
	"image/png": true, "image/jpeg": true, "image/gif": true, "image/webp": true, "image/heic": true,
}

// attachedImage is a file part's data as an image's data: URL, or "" when it
// holds none of attachedImages. Its bytes say what it is before the type or
// the name the client gave it: some send every file as octet-stream.
func attachedImage(data, name string) string {
	mt, _, _ := strings.Cut(mime.TypeByExtension(strings.ToLower(path.Ext(name))), ";")
	b64 := data
	if rest, ok := strings.CutPrefix(data, "data:"); ok {
		head, tail, _ := strings.Cut(rest, ",")
		head, ok = strings.CutSuffix(head, ";base64")
		if !ok {
			return ""
		}
		if head, _, _ = strings.Cut(head, ";"); head != "" {
			mt = head
		}
		b64 = tail
	}
	if b64 == "" {
		return ""
	}
	if len(b64) >= 16 {
		// either alphabet: stdBase64Body has yet to see it
		if b, err := base64.StdEncoding.DecodeString(strings.NewReplacer("-", "+", "_", "/").Replace(b64[:16])); err == nil {
			if isHEIC(b) {
				mt = "image/heic"
			} else if s := http.DetectContentType(b); s != "application/octet-stream" && !strings.HasPrefix(s, "text/") {
				mt = s
			}
		}
	}
	if mt = strings.ToLower(mt); !attachedImages[mt] {
		return ""
	}
	return "data:" + mt + ";base64," + b64
}

// filesAsParts is the body with each image attached as a file written as an
// image part and each text file as a text part, in place; the body as it
// came when there is neither.
func filesAsParts(proto provider.Protocol, body []byte) []byte {
	if proto == provider.Gemini {
		return geminiTextFiles(body)
	}
	if proto != provider.Chat && proto != provider.Responses || !bodyHas(body, `"file_data"`) || !jsonValid(body) {
		return body
	}
	var edits []rawEdit
	put := func(at gjson.Result, with map[string]any) {
		if at.Index <= 0 {
			return
		}
		b, _ := json.Marshal(with)
		edits = append(edits, rawEdit{at.Index, at.Index + len(at.Raw), at.Raw, string(b)})
	}
	// as is what part is written as, nil for one that stays the file it is
	as := func(part gjson.Result) map[string]any {
		file := part.Get("file")
		if part.Get("type").Str == "input_file" && part.Get("file_data").Str != "" {
			file = part
		}
		data, name := file.Get("file_data").Str, file.Get("filename").Str
		if u := attachedImage(data, name); u != "" {
			if proto == provider.Chat {
				return map[string]any{"type": "image_url", "image_url": map[string]any{"url": u}}
			}
			return map[string]any{"type": "input_image", "image_url": u, "detail": "auto"}
		}
		if s, ok := attachedText(data, "", name); ok {
			if proto == provider.Chat {
				return map[string]any{"type": "text", "text": s}
			}
			return map[string]any{"type": "input_text", "text": s}
		}
		return nil
	}
	parts := func(list gjson.Result) {
		if !list.IsArray() {
			return
		}
		list.ForEach(func(_, part gjson.Result) bool {
			if t := part.Get("type").Str; proto == provider.Chat && t == "file" || proto == provider.Responses && t == "input_file" {
				if p := as(part); p != nil {
					put(part, p)
				}
			}
			return true
		})
	}
	root := gjson.ParseBytes(body)
	if proto == provider.Chat {
		root.Get("messages").ForEach(func(_, turn gjson.Result) bool {
			parts(turn.Get("content"))
			return true
		})
		return editedBody(body, edits)
	}
	if in := root.Get("input"); in.IsArray() {
		in.ForEach(func(_, item gjson.Result) bool {
			if item.Get("type").Str == "input_file" {
				// one that is an item of its own (#5452): neither an
				// image nor a text is an item, so it goes in a user's
				// message
				if p := as(item); p != nil {
					put(item, map[string]any{"type": "message", "role": "user", "content": []any{p}})
				}
				return true
			}
			parts(item.Get("content"))
			parts(item.Get("output"))
			return true
		})
	}
	return editedBody(body, edits)
}
