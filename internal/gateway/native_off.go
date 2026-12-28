package gateway

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/provider"
)

// A model the user turned off, on a provider's own API (nativeAny). magpie
// passes a request on there without knowing the API, and each names its
// model where it likes: Google and Vertex AI, Azure and Bedrock in the
// path, a transcription in a form, a batch in each request it holds. Only
// a JSON body's own "model" was looked at, so a disabled Gemini answered
// at models/<it>:generateContent.

// errNativeForm is a form magpie can't read while a model is disabled.
var errNativeForm = errors.New("some models are disabled in magpie, and this form can't be read, so magpie can't tell whether it names one of them: nothing was sent")

// nativePathMost and nativeSegsMost are the longest path a disabled model is
// looked for in: every run of its segments may be the model's id, so the
// work grows with the cube of them.
const (
	nativePathMost = 4 << 10
	nativeSegsMost = 64
)

// errNativePath is a longer path, while a model is disabled.
var errNativePath = errors.New("some models are disabled in magpie, and this path is too long for magpie to tell whether it names one of them: nothing was sent")

// nativeOff collects the refusal for a request to p's own API that names a
// model the user turned off: "" while it names none.
type nativeOff struct {
	p      provider.Provider
	listed map[string]bool // every id p lists or knows a model by, in lower case
	msg    string
}

// nativeOffOf is nil when no model is disabled, so nothing is looked for.
func nativeOffOf(p provider.Provider) *nativeOff {
	if !provider.DisabledUnknown() && len(provider.DisabledModels()) == 0 {
		return nil
	}
	return &nativeOff{p: p}
}

func (o *nativeOff) ask(model string) {
	if model = strings.TrimSpace(model); o.msg == "" && model != "" {
		o.msg, _ = modelOff(o.p, model, o.p.ID+"/"+model)
	}
}

func (o *nativeOff) lists(id string) bool {
	if o.listed == nil {
		o.listed = map[string]bool{}
		add := func(id string) {
			o.listed[strings.ToLower(id)] = true
			o.listed[strings.ToLower(o.p.OwnModelID(id))] = true
		}
		for _, m := range o.p.Available() {
			add(m.ID)
		}
		// those typed in by hand, and those turned off by name, which its
		// list may not have
		for _, id := range o.p.Models {
			add(id)
		}
		for _, pat := range provider.DisabledModels() {
			if id, ours := strings.CutPrefix(pat, o.p.ID+"/"); ours && !strings.ContainsAny(id, "*?") {
				add(id)
			}
		}
	}
	return o.listed[strings.ToLower(id)]
}

// nativeModelAfter are the path segments an API names a model after:
// Google's, Vertex AI's and Hugging Face's, Bedrock's, Azure's, OpenAI's
// first, and Workers AI's.
var nativeModelAfter = map[string]bool{"models": true, "model": true, "deployments": true, "engines": true, "run": true}

// asksOfPath says a request by r's method runs what its path names, rather
// than looks it up or deletes it; a header that says another method than
// the request's own is taken at its word.
func asksOfPath(r *http.Request) bool {
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodDelete, http.MethodOptions:
		return r.Header.Get("X-HTTP-Method-Override") != "" || r.Header.Get("X-HTTP-Method") != "" || r.Header.Get("X-Method-Override") != ""
	}
	return true
}

// path asks for the models raw, a path as the caller escaped it, may name.
// How many segments a model's id has isn't known, nor whether what follows
// a colon is a method (:generateContent) or a tag, so after a segment of
// nativeModelAfter each reading is asked for, the longest first, down to
// one the provider lists. Anywhere else (fal's fal-ai/flux) only an id the
// provider lists is a model's.
func (o *nativeOff) path(raw string) error {
	path, err := url.PathUnescape(raw)
	if err != nil {
		return nil // nativeTarget refuses it
	}
	segs := strings.FieldsFunc(path, func(c rune) bool { return c == '/' })
	if len(path) > nativePathMost || len(segs) > nativeSegsMost {
		return errNativePath
	}
	for i := range segs {
		after := i > 0 && nativeModelAfter[strings.ToLower(segs[i-1])]
		for j := len(segs); j > i; j-- {
			id, short := strings.Join(segs[i:j], "/"), ""
			listed := o.lists(id)
			if k := strings.LastIndexByte(id, ':'); !listed && k > strings.LastIndexByte(id, '/') {
				if short = id[:k]; o.lists(short) {
					id, short, listed = short, "", true
				}
			}
			if after || listed {
				o.ask(id)
				o.ask(short)
			}
			if listed || o.msg != "" {
				break
			}
		}
	}
	return nil
}

// query asks for a ?model=, or another that names one.
func (o *nativeOff) query(raw string) {
	q, _ := url.ParseQuery(raw) // what it can read of one that is malformed
	o.values(q)
}

func (o *nativeOff) values(q url.Values) {
	for k, vs := range q {
		if fieldNamesModel(&k) {
			for _, v := range vs {
				o.names().field(k, v)
			}
		}
	}
}

// body asks for the models a body names, by each type it says it is and as
// JSON whatever it says.
func (o *nativeOff) body(types []string, body []byte) error {
	for _, t := range types {
		mt, params, err := mime.ParseMediaType(t)
		switch {
		case strings.HasPrefix(strings.ToLower(strings.TrimSpace(t)), "multipart/"):
			if err != nil || o.form(body, params["boundary"]) != nil {
				return errNativeForm
			}
		case mt == "application/x-www-form-urlencoded":
			o.query(bytesStr(body))
		}
	}
	o.json(gjson.Parse(bytesStr(bareJSON(body))), 0)
	return nil
}

// bareJSON is body without a byte order mark, and as UTF-8 where it is
// ASCII in UTF-16 or UTF-32, which Python's json reads too: a model's id is.
func bareJSON(body []byte) []byte {
	first := body[:min(8, len(body))]
	if head := bytes.TrimLeft(first, "\x00\xff\xfe \t\r\n"); bytes.IndexByte(first, 0) >= 0 && len(head) > 0 && (head[0] == '{' || head[0] == '[') {
		return bytes.TrimLeft(bytes.ReplaceAll(body, []byte{0}, nil), "\xff\xfe")
	}
	return bytes.TrimPrefix(body, []byte("\xef\xbb\xbf"))
}

// json asks for the "model" of an object, and of each request it holds
// where it is a batch: Anthropic's requests[].params, Google's
// batch.input_config.requests.requests[].request and an embeddings batch's
// requests[], and requests[].body, as a line of OpenAI's batch file has it.
// Each is asked for the models it names beside its own too.
func (o *nativeOff) json(v gjson.Result, depth int) {
	if depth > 8 || !v.IsObject() && !v.IsArray() {
		return
	}
	list := v.IsArray()
	if !list {
		o.beside(v.Raw)
	}
	v.ForEach(func(k, m gjson.Result) bool {
		if list {
			o.json(m, depth+1)
			return o.msg == ""
		}
		switch k := strings.ToLower(k.String()); {
		case k == "model":
			if m.Type == gjson.String {
				o.ask(strings.Clone(m.String()))
			}
		case nativeRequestIn[k]:
			o.json(m, depth+1)
		}
		return o.msg == ""
	})
}

// nativeRequestIn are the members of a batch that lead to the requests it
// holds.
var nativeRequestIn = map[string]bool{"requests": true, "batch": true, "input_config": true, "inputconfig": true, "params": true, "request": true, "body": true}

// beside asks for the models an object names in its other fields: a
// fallback, a tool's or an advisor's own model (key_model_fields.go). What
// leads to a batch's requests is left to json, which reads each as a
// request.
func (o *nativeOff) beside(obj string) {
	b := []byte(obj)
	if !jsonCheck(b) { // JSON with something after it
		var first json.RawMessage
		if json.NewDecoder(bytes.NewReader(b)).Decode(&first) != nil {
			return
		}
		b = first
	}
	o.names().request(slices.DeleteFunc(bodyMembers(trimJSON(b)), func(m bodyMember) bool {
		k, _ := unquoteJSON(m.key)
		return nativeRequestIn[strings.ToLower(k)]
	}), false)
}

// names judges each model it is shown, and changes nothing: the first
// that is off is the refusal.
func (o *nativeOff) names() *heldNames {
	return &heldNames{offOnly: true, allowed: func(model string) bool {
		o.ask(model)
		return o.msg == ""
	}}
}

// fieldNamesModel says a form's or a query's field is one that names models, its
// name then without the [] some write a list's with.
func fieldNamesModel(field *string) bool {
	name := strings.TrimSuffix(*field, "[]")
	quoted, _ := json.Marshal(name)
	is, _ := namesModels(plainName(quoted))
	if is {
		*field = name
	}
	return is
}

// form asks for the models a form's fields name, and for those a file of
// batched requests names, one a line, where the form's purpose says the
// file is one.
func (o *nativeOff) form(body []byte, boundary string) error {
	batch := false
	if err := eachPart(body, boundary, func(name string, part io.Reader) error {
		models, purpose := fieldNamesModel(&name), strings.EqualFold(name, "purpose")
		if !models && !purpose {
			return nil
		}
		b, err := io.ReadAll(io.LimitReader(part, 64<<10))
		if models {
			o.names().field(name, string(b))
		} else if bytes.Contains(bytes.ToLower(b), []byte("batch")) {
			batch = true
		}
		return err
	}); err != nil || !batch {
		return err
	}
	return eachPart(body, boundary, func(name string, part io.Reader) error {
		if !strings.EqualFold(name, "file") {
			return nil
		}
		b, err := io.ReadAll(part)
		for line := range bytes.Lines(b) {
			o.json(gjson.Parse(bytesStr(bytes.TrimPrefix(line, []byte("\xef\xbb\xbf")))), 0)
		}
		return err
	})
}

// eachPart hands f each part of a multipart body and its field's name.
func eachPart(body []byte, boundary string, f func(name string, part io.Reader) error) error {
	if boundary == "" {
		return errNativeForm
	}
	mr := multipart.NewReader(bytes.NewReader(body), boundary)
	for {
		part, err := mr.NextPart()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		name := part.FormName()
		if name == "" && strings.HasPrefix(strings.ToLower(strings.TrimSpace(part.Header.Get("Content-Disposition"))), "form-data") {
			return errNativeForm // one name to magpie, another to the vendor
		}
		if err := f(name, part); err != nil {
			return err
		}
	}
}
