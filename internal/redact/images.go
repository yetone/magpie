package redact

import (
	"bytes"
	"encoding/base64"
	"strings"
)

// Image is an image a request carries in its JSON as base64, which
// masking can't put a placeholder in: the text in it is covered where it
// is instead (internal/imgmask). Images finds two forms, by where they
// sit in each protocol:
//   - a string that is a data: URL of an image (OpenAI's image_url,
//     Responses' input_image, Ollama's images once made a chat's);
//   - an object's "data" beside its media type, image/… (Anthropic's
//     source of type base64, Gemini's inlineData and inline_data).
//
// One under a sealed part (a thought signature, a signed or encrypted
// reasoning block, scan's signed roots) is left out: the vendor checks
// it was sent back as it came.
type Image struct {
	Type string // its media type as written: image/png
	Data string // its base64, as written
	// Path is where it is in the body: keys and indexes joined by dots
	Path string

	url        bool   // it is a data: URL, in the string at str
	head       string // a data: URL's part up to the base64, as written
	str, typ   [2]int // the string literals of its data (or URL) and media type
	type0, at0 string // Type and Data as found
}

// Images are the images body carries inline as base64, in body's order;
// none when it isn't JSON.
func Images(body []byte) []Image {
	if !bytes.Contains(body, []byte("image/")) && !bytes.Contains(body, []byte(`image\/`)) {
		return nil
	}
	signed, _, _ := scan(body)
	w := imgWalker{in: body, signed: signed}
	if end, ok := w.value(w.ws(0), 0); !ok || w.ws(end) != len(body) {
		return nil
	}
	return w.out
}

// WithImages is body with each of imgs (from Images(body)) whose Type or
// Data was changed written as it is now: a data: URL with its new media
// type and base64, or the data and media type beside it. With none
// changed it is body.
func WithImages(body []byte, imgs []Image) []byte {
	var edits []strEdit
	for _, im := range imgs {
		newType := im.Type != im.type0
		if !newType && im.Data == im.at0 {
			continue
		}
		if im.url {
			head := im.head
			if newType {
				head = "data:" + im.Type + ";base64,"
			}
			edits = append(edits, strEdit{im.str[0], im.str[1], head + im.Data})
			continue
		}
		edits = append(edits, strEdit{im.str[0], im.str[1], im.Data})
		if newType {
			edits = append(edits, strEdit{im.typ[0], im.typ[1], im.Type})
		}
	}
	return withEdits(body, edits)
}

// ImageFormat is the format of the image base64 data holds, by its first
// bytes: png, jpeg, gif or webp; "" for another or none.
func ImageFormat(data string) string {
	head := strings.Map(func(r rune) rune {
		if r == '\n' || r == '\r' || r == ' ' || r == '\t' {
			return -1
		}
		return r
	}, data[:min(len(data), 96)])
	if len(head) > 64 {
		head = head[:64]
	}
	head = strings.TrimRight(head[:len(head)/4*4], "=")
	b, err := base64.RawStdEncoding.DecodeString(head)
	if err != nil {
		if b, err = base64.RawURLEncoding.DecodeString(head); err != nil {
			return ""
		}
	}
	switch {
	case bytes.HasPrefix(b, []byte("\x89PNG\r\n\x1a\n")):
		return "png"
	case bytes.HasPrefix(b, []byte("\xff\xd8\xff")):
		return "jpeg"
	case bytes.HasPrefix(b, []byte("GIF87a")), bytes.HasPrefix(b, []byte("GIF89a")):
		return "gif"
	case len(b) >= 12 && string(b[:4]) == "RIFF" && string(b[8:12]) == "WEBP":
		return "webp"
	}
	return ""
}

type imgWalker struct {
	in     []byte
	signed []string
	path   []byte
	out    []Image
}

func (w *imgWalker) ws(i int) int {
	for i < len(w.in) && (w.in[i] == ' ' || w.in[i] == '\t' || w.in[i] == '\n' || w.in[i] == '\r') {
		i++
	}
	return i
}

func (w *imgWalker) push(k string) int {
	prev := len(w.path)
	if prev > 0 {
		w.path = append(w.path, '.')
	}
	w.path = append(w.path, k...)
	return prev
}

// sealed says the value at the path walked to now is under a sealed part.
func (w *imgWalker) sealed() bool {
	return len(w.signed) > 0 && under(string(w.path), w.signed)
}

// mediaKeys are the keys an image's media type has beside its data.
var mediaKeys = map[string]bool{"media_type": true, "mimeType": true, "mime_type": true}

func (w *imgWalker) value(i, depth int) (int, bool) {
	if i >= len(w.in) || depth > maxScanDepth {
		return i, false
	}
	switch w.in[i] {
	case '"':
		end, esc, ok := scanStr(w.in, i)
		if !ok {
			return i, false
		}
		if raw := w.in[i+1 : end-1]; bytes.HasPrefix(raw, []byte("data:image")) {
			if s, ok := decodeTokenStr(w.in[i:end], esc); ok {
				w.dataURL(s, i, end)
			}
		}
		return end, true
	case '{':
		if w.sealed() {
			sc := byteScanner{in: w.in}
			return sc.skipValue(i)
		}
		i = w.ws(i + 1)
		if i < len(w.in) && w.in[i] == '}' {
			return i + 1, true
		}
		var data, typ [2]int
		var dataS, typS string
		for {
			if i >= len(w.in) || w.in[i] != '"' {
				return i, false
			}
			kEnd, kEsc, ok := scanStr(w.in, i)
			if !ok {
				return i, false
			}
			k, ok := decodeTokenStr(w.in[i:kEnd], kEsc)
			if !ok {
				return i, false
			}
			i = w.ws(kEnd)
			if i >= len(w.in) || w.in[i] != ':' {
				return i, false
			}
			v := w.ws(i + 1)
			prev := w.push(k)
			end, ok := w.value(v, depth+1)
			w.path = w.path[:prev]
			if !ok {
				return end, false
			}
			if v < len(w.in) && w.in[v] == '"' {
				switch {
				case k == "data":
					_, esc, _ := scanStr(w.in, v)
					if s, ok := decodeTokenStr(w.in[v:end], esc); ok {
						data, dataS = [2]int{v, end}, s
					}
				case mediaKeys[k]:
					_, esc, _ := scanStr(w.in, v)
					if s, ok := decodeTokenStr(w.in[v:end], esc); ok {
						typ, typS = [2]int{v, end}, s
					}
				}
			}
			i = w.ws(end)
			if i < len(w.in) && w.in[i] == ',' {
				i = w.ws(i + 1)
				continue
			}
			if i < len(w.in) && w.in[i] == '}' {
				if data[1] > 0 && typ[1] > 0 && strings.HasPrefix(strings.ToLower(typS), "image/") {
					w.out = append(w.out, Image{Type: typS, Data: dataS, Path: string(w.path), str: data, typ: typ, type0: typS, at0: dataS})
				}
				return i + 1, true
			}
			return i, false
		}
	case '[':
		i = w.ws(i + 1)
		if i < len(w.in) && w.in[i] == ']' {
			return i + 1, true
		}
		for n := 0; ; n++ {
			prev := len(w.path)
			if prev > 0 {
				w.path = append(w.path, '.')
			}
			w.path = appendInt(w.path, n)
			end, ok := w.value(i, depth+1)
			w.path = w.path[:prev]
			if !ok {
				return end, false
			}
			i = w.ws(end)
			if i < len(w.in) && w.in[i] == ',' {
				i = w.ws(i + 1)
				continue
			}
			if i < len(w.in) && w.in[i] == ']' {
				return i + 1, true
			}
			return i, false
		}
	}
	for i < len(w.in) && strings.IndexByte(",}] \t\r\n", w.in[i]) < 0 {
		i++
	}
	return i, true
}

// dataURL adds the data: URL s, the string literal at in[start:end], when
// it is an image's base64.
func (w *imgWalker) dataURL(s string, start, end int) {
	comma := strings.IndexByte(s, ',')
	if comma < 0 {
		return
	}
	head := s[:comma+1]
	params := strings.Split(s[len("data:"):comma], ";")
	if len(params) < 2 || !strings.EqualFold(params[len(params)-1], "base64") {
		return
	}
	typ := params[0]
	if !strings.HasPrefix(strings.ToLower(typ), "image/") {
		return
	}
	w.out = append(w.out, Image{Type: typ, Data: s[comma+1:], Path: string(w.path), url: true, head: head, str: [2]int{start, end}, type0: typ, at0: s[comma+1:]})
}

func appendInt(b []byte, n int) []byte {
	if n >= 10 {
		b = appendInt(b, n/10)
	}
	return append(b, byte('0'+n%10))
}
