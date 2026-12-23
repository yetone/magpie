package redact

import "testing"

// sentKeyOptions are a request's options as internal/masking makes them for
// someone who set a few kinds and actions of their own.
func sentKeyOptions() Options {
	return Options{Secrets: true, Personal: true, Route: "openai/gpt-6-luna",
		Kinds:       map[string]bool{"phone": true, "email": true, "address": false, "person": true, "date": false, "url": false, "ip": true, "username": false},
		PluginKinds: []PluginKind{{Kind: "tel-uk", Cat: "phone"}, {Kind: "nino", Cat: "id"}},
		CatOn:       map[string]bool{"id": true, "phone": true},
		Actions:     map[string]string{"email": "mask", "phone": "keep"},
	}
}

// BenchmarkSentKeyFor is one text's key, asked for every text of every
// masked request.
func BenchmarkSentKeyFor(b *testing.B) {
	Forget()
	for _, c := range []struct {
		name string
		o    Options
	}{{"plain", Options{Secrets: true, Personal: true, Route: "openai/gpt-6-luna"}}, {"chosen", sentKeyOptions()}} {
		b.Run(c.name, func(b *testing.B) {
			k := key()
			c.o.keys = takeKeys()
			defer giveKeys(c.o.keys)
			b.ReportAllocs()
			for b.Loop() {
				sentKeyFor(k, "step 12: the order webhook still fails on retries, look at the logs and fix it", sentKnown, c.o, false)
			}
		})
	}
}
