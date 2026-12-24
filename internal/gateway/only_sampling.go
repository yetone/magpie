package gateway

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/provider"
)

// A server can take a sampling field at one value alone and want it said:
// Volcengine Ark's kimi-k3.1-pro with thinking off answers a request that
// carries no temperature 400 "`temperature` only 0.6 is allowed for this
// model", as it answers one at 1 (dake2482, #5877). Leaving the field out,
// which is what a fixed field asks elsewhere (refusedSampling), is refused
// a second time there. So the value its refusal names is what it is asked
// at: once, before the client hears of it, whether the request carried
// another or none, and from then on at that provider's model with thinking
// set the same way. A request that leaves the field out goes on without it
// until the server turns that away too: most fill the value in themselves.
//
// No value is written down here. It is read from the refusal, since the
// same model takes 1 while it thinks, a vendor may move it, and another
// vendor of the model may take any. A refusal that names no single value
// changes nothing here: the field is left out, or the refusal passed on, as
// before.

// onlySamplingKey is who takes a sampling field at one value: a provider's
// model at the address and on the API it was asked.
type onlySamplingKey struct {
	provider, base, model string
	proto                 provider.Protocol
}

// onlyValue is the one value a server takes a sampling field at, and
// whether it turns away a request that leaves the field out too. Until it
// did, such a request goes as it came: most servers fill the value in.
type onlyValue struct {
	value  string
	needed bool
}

// onlySamplings are the one values servers said they take a sampling field
// at, for as long as magpie runs, by thinkingSetting and field. A refusal
// of a value forgets it (nextOnlySampling).
type onlySamplings struct {
	mu sync.Mutex
	m  map[onlySamplingKey]map[[2]string]onlyValue
}

// at is the values known for k with thinking set as thinking, by field.
func (o *onlySamplings) at(k onlySamplingKey, thinking string) map[string]onlyValue {
	o.mu.Lock()
	defer o.mu.Unlock()
	var out map[string]onlyValue
	for at, v := range o.m[k] {
		if at[0] == thinking {
			if out == nil {
				out = map[string]onlyValue{}
			}
			out[at[1]] = v
		}
	}
	return out
}

func (o *onlySamplings) learn(k onlySamplingKey, thinking, field string, v onlyValue) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.m == nil {
		o.m = map[onlySamplingKey]map[[2]string]onlyValue{}
	}
	if o.m[k] == nil {
		o.m[k] = map[[2]string]onlyValue{}
	}
	o.m[k][[2]string{thinking, field}] = v
}

func (o *onlySamplings) forget(k onlySamplingKey, thinking, field string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	delete(o.m[k], [2]string{thinking, field})
}

// has is whether anything is known for k.
func (o *onlySamplings) has(k onlySamplingKey) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	return len(o.m[k]) > 0
}

// onlySamplingTry is what forward's tries did with the values, kept in
// their context.
type onlySamplingTry struct {
	key onlySamplingKey
	// sent is the body the last try sent, and put the fields of it magpie
	// put a value in for
	sent []byte
	put  []string
	// asked are the fields asked again in this forward, each once: at the
	// value, or as the request came when it is ""
	asked map[string]string
}

type onlySamplingTryKey struct{}

func onlySamplingOf(ctx context.Context) *onlySamplingTry {
	t, _ := ctx.Value(onlySamplingTryKey{}).(*onlySamplingTry)
	return t
}

// withOnlySampling is body with each sampling field its server takes at one
// value at that value (onlySamplings), and the fields this forward asks
// again as they are asked again. A body whose server never said so goes as
// it came, byte for byte, and so does one at the value already.
func (s *Server) withOnlySampling(ctx context.Context, to provider.Protocol, body []byte) []byte {
	t := onlySamplingOf(ctx)
	if t == nil {
		return body
	}
	t.put = nil
	if len(t.asked) > 0 || s.onlySamplings.has(t.key) {
		values := map[string]string{}
		for f, v := range s.onlySamplings.at(t.key, thinkingSetting(to, body)) {
			if v.needed || !samplingLeftOut(samplingAt(to, body, f)) {
				values[f] = v.value
			}
		}
		for f, v := range t.asked {
			values[f] = v
		}
		body, t.put = withSamplingAt(to, body, values)
	}
	t.sent = body
	return body
}

// nextOnlySampling is the field to ask a refused request again with, at
// value, or as the request came when value is "": one the refusal b says
// the model takes at one value alone, or one magpie had put such a value in
// for, which the server no longer takes. A value refused is forgotten here,
// whatever is asked next; known are the ones known until now, with thinking
// set as thinking. ok is false when there is nothing to ask again, or the
// field was asked again already.
func (s *Server) nextOnlySampling(t *onlySamplingTry, to provider.Protocol, thinking string, known map[string]onlyValue, b []byte) (field, value string, ok bool) {
	if field, value, ok = onlySampling(b); ok {
		at := samplingAt(to, t.sent, field)
		if known[field].value != "" && !samplingLeftOut(at) {
			// what it takes has changed, or it is refused at that too
			s.onlySamplings.forget(t.key, thinking, field)
		}
		_, asked := t.asked[field]
		return field, value, !asked && !sameNumber(at, value)
	}
	for _, f := range samplingFields {
		if known[f].value == "" || samplingLeftOut(samplingAt(to, t.sent, f)) || !namesSampling(b, f) {
			continue
		}
		s.onlySamplings.forget(t.key, thinking, f)
		if _, asked := t.asked[f]; !asked && !ok && slices.Contains(t.put, f) {
			field, ok = f, true
		}
	}
	return field, "", ok
}

// retryOnlySampling asks a request again when its server turned it away over
// a sampling field it takes at one value, which the refusal names, at that
// value. A server names one field a refusal, so each is asked again, and
// once: a value that is refused too leaves the first refusal the answer,
// and the field as it came (refusedSamplingOf). Any other answer keeps the
// value for the next requests, a 429 or a 500 too: the gateway asks those
// again, and each time would be refused first.
func (s *Server) retryOnlySampling(ctx context.Context, p provider.Provider, to provider.Protocol, path string, body []byte, in http.Header, res *http.Response) (*http.Response, error) {
	t := onlySamplingOf(ctx)
	if t == nil {
		return res, nil
	}
	for badRequest(res.StatusCode) && t.sent != nil {
		thinking := thinkingSetting(to, t.sent)
		known := s.onlySamplings.at(t.key, thinking)
		field, value, ok := s.nextOnlySampling(t, to, thinking, known, peekError(res))
		if !ok {
			return res, nil
		}
		// a server that turned a request without the field away wants it
		// said still when the value it takes has moved
		needed := known[field].needed || samplingLeftOut(samplingAt(to, t.sent, field))
		if t.asked == nil {
			t.asked = map[string]string{}
		}
		t.asked[field] = value
		again, err := s.forwardOnce(ctx, p, to, path, body, in)
		if err != nil {
			delete(t.asked, field)
			return res, nil
		}
		if value != "" {
			if badRequest(again.StatusCode) && namesSampling(peekError(again), field) {
				again.Body.Close()
				delete(t.asked, field)
				return samplingAsked(res, field), nil
			}
			log.Printf("gateway: %s takes %s at %s alone for %s; sent at it from now on", p.ID, field, value, t.key.model)
			s.onlySamplings.learn(t.key, thinking, field, onlyValue{value, needed})
		}
		res.Body.Close()
		res = again
	}
	return res, nil
}

// samplingAskedKey marks a refusal of a request that was asked again at the
// one value it names for a field, and refused at that too.
type samplingAskedKey struct{}

func samplingAsked(res *http.Response, field string) *http.Response {
	if res.Request != nil {
		res.Request = res.Request.WithContext(context.WithValue(res.Request.Context(), samplingAskedKey{}, field))
	}
	return res
}

// refusedSamplingOf is the sampling fields of body to ask again without,
// res being the reply that turned it away and b what it says
// (refusedSampling, withReasoningSampling): none when the one it names was
// asked again already, at the value it names.
func refusedSamplingOf(p provider.Provider, to provider.Protocol, body, b []byte, res *http.Response) []string {
	refused := refusedSampling(res.StatusCode, b, body)
	if res.Request != nil {
		if f, _ := res.Request.Context().Value(samplingAskedKey{}).(string); slices.Contains(refused, f) {
			return nil
		}
	}
	return withReasoningSampling(p, to, body, refused)
}

// onlyWord is every "only" of a refusal: one that isn't fixedSampling's
// says more than one value is taken, or names it in words not known here.
var onlyWord = lazyre.New(`(?i)\bonly\b`)

// onlySampling is the sampling field a refusal b says its model takes at
// one value alone, and the value as it wrote it. Only what the vendor says
// is read, not the request a relay echoes in its error, and only a field
// known here at a number in the range such a field has: anything else is
// not ok.
func onlySampling(b []byte) (field, value string, ok bool) {
	said := []byte(provider.VendorWords(provider.Unechoed(b)))
	all := fixedSampling.FindAllSubmatch(said, -1)
	if len(all) == 0 || len(all) != len(onlyWord.FindAllIndex(said, -1)) {
		return "", "", false
	}
	for i, m := range all {
		f, v := samplingNamed(string(m[1])), string(m[2])
		if i > 0 && (f != field || v != value) {
			return "", "", false
		}
		field, value = f, v
	}
	return field, value, samplingInRange(field, value)
}

// samplingNamed is the sampling field a refusal names as word, in its own
// spelling or Gemini's (topP).
func samplingNamed(word string) string {
	flat := func(w string) string { return strings.ToLower(strings.ReplaceAll(w, "_", "")) }
	for _, f := range samplingFields {
		if flat(f) == flat(word) {
			return f
		}
	}
	return ""
}

// samplingInRange is whether value is a JSON number a server could take
// field at.
func samplingInRange(field, value string) bool {
	if len(value) > 12 || !json.Valid([]byte(value)) {
		return false
	}
	n, err := strconv.ParseFloat(value, 64)
	if err != nil {
		return false
	}
	switch field {
	case "temperature":
		return n >= 0 && n <= 2
	case "top_p":
		return n > 0 && n <= 1
	case "top_k":
		return n >= 1 && n <= 1000 && n == float64(int(n))
	case "presence_penalty", "frequency_penalty":
		return n >= -2 && n <= 2
	}
	return false
}

// namesSampling is whether what the vendor says in b names field, in its
// own spelling or Gemini's (topP).
func namesSampling(b []byte, field string) bool {
	said := strings.ToLower(provider.VendorWords(provider.Unechoed(b)))
	return strings.Contains(said, field) || strings.Contains(said, strings.ToLower(geminiSampling[field]))
}

// geminiSampling are the sampling fields as Gemini's generationConfig
// names them.
var geminiSampling = map[string]string{
	"temperature":       "temperature",
	"top_p":             "topP",
	"top_k":             "topK",
	"presence_penalty":  "presencePenalty",
	"frequency_penalty": "frequencyPenalty",
}

// geminiGenConfig is where body carries Gemini's generationConfig, "" for
// an API that has none, and the object as it stands.
func geminiGenConfig(to provider.Protocol, body []byte) (in string, config gjson.Result) {
	switch to {
	case provider.Gemini:
		return "generationConfig", topGet(body, "generationConfig")
	case provider.CodeAssist:
		return "request", topGet(body, "request").Get("generationConfig")
	}
	return "", gjson.Result{}
}

// samplingAt is the value body asks field at, as to carries it.
func samplingAt(to provider.Protocol, body []byte, field string) gjson.Result {
	if in, config := geminiGenConfig(to, body); in != "" {
		return config.Get(geminiSampling[field])
	}
	return topGet(body, field)
}

// samplingLeftOut is whether a request with v at a sampling field asks
// nothing of it: absent, or null, which a server reads the same way.
func samplingLeftOut(v gjson.Result) bool {
	return !v.Exists() || v.Type == gjson.Null
}

// sameNumber is whether v is the number value, however either is written.
func sameNumber(v gjson.Result, value string) bool {
	n, err := strconv.ParseFloat(value, 64)
	return err == nil && v.Type == gjson.Number && v.Num == n
}

// withSamplingAt is body asking each field of values at its value, and the
// fields that changed: body itself, every byte, when none did.
func withSamplingAt(to provider.Protocol, body []byte, values map[string]string) ([]byte, []string) {
	set := map[string]any{}
	var put []string
	in, config := geminiGenConfig(to, body)
	for _, f := range samplingFields {
		v := values[f]
		if v == "" || sameNumber(samplingAt(to, body, f), v) {
			continue
		}
		name := f
		if in != "" {
			name = geminiSampling[f]
		}
		set[name] = json.Number(v)
		put = append(put, f)
	}
	if len(set) == 0 {
		return body, nil
	}
	if in == "" {
		return withFields(body, set), put
	}
	gc := []byte("{}")
	if config.IsObject() {
		gc = []byte(config.Raw)
	}
	gc = withFields(gc, set)
	if in == "request" {
		return withFields(body, map[string]any{in: json.RawMessage(
			withFields([]byte(topGet(body, in).Raw), map[string]any{"generationConfig": json.RawMessage(gc)}))}), put
	}
	return withFields(body, map[string]any{in: json.RawMessage(gc)}), put
}

// thinkingSetting is what body says of thinking: "off", "on" at whatever
// level, or "" when it leaves it to the model, each of which a server may
// take its own sampling with. The switch says it before the effort:
// ZCode's request to Ark named effort max with thinking disabled, and
// didn't think (#5877).
func thinkingSetting(to provider.Protocol, body []byte) string {
	set := func(off bool) string {
		if off {
			return "off"
		}
		return "on"
	}
	if in, config := geminiGenConfig(to, body); in != "" {
		tc := config.Get("thinkingConfig")
		if !tc.IsObject() {
			return ""
		}
		budget := tc.Get("thinkingBudget")
		return set(budget.Exists() && budget.Num == 0)
	}
	if kind := topGet(body, "thinking").Get("type").String(); kind != "" {
		return set(kind == "disabled")
	}
	if on := topGet(body, "enable_thinking"); on.IsBool() {
		return set(!on.Bool())
	}
	if e := bodyEffort(to, body); e != "" {
		return set(strings.EqualFold(e, "none"))
	}
	return ""
}
