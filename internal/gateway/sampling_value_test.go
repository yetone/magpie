package gateway

import (
	"encoding/json"
	"fmt"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// outOfRangeTemperature is #9114's refusal, word for word: a vendor
// naming the value it turned away before the field, with no
// unsupported_value code.
const outOfRangeTemperature = `{"error":{"message":"'1.5' is not supported for 'temperature' on this model. Supported range: 0 to 1.","type":"invalid_request_error"}}`

// A value named before its field ("'1.5' is not supported for
// 'temperature'") is the value's refusal, not the field's: only the tier,
// a preference the request does without (#3978), is dropped for it.
func TestValueRefusedForFieldKeepsTheField(t *testing.T) {
	request := []byte(`{"model":"m1","temperature":1.5,"top_p":0.9,"verbosity":"high","prompt_cache_retention":"24h","service_tier":"priority"}`)
	for _, tt := range []struct {
		name, reply string
		sampling    []string
		optional    []string
	}{
		{"temperature", outOfRangeTemperature, nil, nil},
		{"top-p", `{"error":{"message":"'0.9' is not supported for 'top_p' on this model."}}`, nil, nil},
		{"verbosity", `{"error":{"message":"'high' is not supported for 'verbosity' on this model."}}`, nil, nil},
		{"retention", `{"error":{"message":"'24h' is not supported for 'prompt_cache_retention' on this model."}}`, nil, nil},
		// the tier keeps #3978's reading
		{"tier", `{"error":{"message":"'priority' is not supported for 'service_tier' on this model."}}`, nil, []string{"service_tier"}},
		// a field's own refusal is still one
		{"field", copilotTemperatureRefusal, []string{"temperature"}, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := refusedSampling(400, []byte(tt.reply), request); !slices.Equal(got, tt.sampling) {
				t.Errorf("sampling refused %v, want %v", got, tt.sampling)
			}
			if got := refusedOptional(400, []byte(tt.reply), request); !slices.Equal(got, tt.optional) {
				t.Errorf("optional refused %v, want %v", got, tt.optional)
			}
		})
	}
}

// #9114 (ManTouMT): a model that takes temperature in [0, 1] turned 1.5
// away as a value. The 1.5 request goes back to the client as the 400 it
// was, and the next request's valid 0.5 still reaches the model, on
// every API the client can speak.
func TestOutOfRangeTemperatureNotRemembered(t *testing.T) {
	for _, proto := range []provider.Protocol{provider.Chat, provider.Responses} {
		for _, path := range []string{"", "/v1/messages"} {
			t.Run(fmt.Sprintf("%s%s", proto, path), func(t *testing.T) {
				f := &fake{t: t, reply: optionalFieldReply(proto)}
				f.refuse = func(b []byte) (int, string) {
					var v struct{ Temperature *float64 }
					json.Unmarshal(b, &v)
					if v.Temperature != nil && *v.Temperature > 1 {
						return 400, outOfRangeTemperature
					}
					return 0, ""
				}
				setup(t, proto, f)
				srv := New()
				ask, body := optionalFieldAsk(proto)
				if path != "" {
					ask, body = path, `{"model":"m1","max_tokens":100,"stream":true,"messages":[{"role":"user","content":"hi"}]}`
				}
				for turn, temp := range []float64{0.5, 1.5, 0.5} {
					calls := f.calls
					code, reply := postTo(t, srv, ask, string(withFields([]byte(body), map[string]any{"temperature": temp})))
					wantCode := 200
					if temp > 1 {
						wantCode = 400
					}
					if code != wantCode || f.calls-calls != 1 {
						t.Fatalf("turn %d (temperature %v): %d after %d calls, want %d after 1: %s", turn+1, temp, code, f.calls-calls, wantCode, reply)
					}
					var sent struct{ Temperature *float64 }
					json.Unmarshal(f.got, &sent)
					if sent.Temperature == nil || *sent.Temperature != temp {
						t.Errorf("turn %d: temperature %v not sent as asked: %s", turn+1, temp, f.got)
					}
				}
				for _, class := range []string{"none", "default", "on"} {
					if !srv.fits("fake", samplingFieldRefused("temperature", "m1", class), proto) {
						t.Errorf("temperature remembered unfit for the model at %s", class)
					}
				}
			})
		}
	}
}
