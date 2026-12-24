package redact

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"unicode"
)

func TestWriteJSONEscapedMatchesEncoder(t *testing.T) {
	var allCtrl strings.Builder
	for i := range 0x20 {
		allCtrl.WriteByte(byte(i))
	}
	cases := []string{
		"",
		"plain ascii 123",
		`quote " and backslash \ and slash /`,
		allCtrl.String(),
		"<script>a & b > c</script>",
		"line\u2028sep\u2029para",
		"中文 emoji 🚀",
		"bad utf8 \xff\xfe\x80 end",
		"partial utf8 \xe2\x82 end",
	}
	for _, s := range cases {
		var encBuf bytes.Buffer
		enc := json.NewEncoder(&encBuf)
		enc.SetEscapeHTML(false)
		if err := enc.Encode(s); err != nil {
			t.Fatalf("encode %q: %v", s, err)
		}
		want := strings.TrimSuffix(encBuf.String(), "\n")
		want = want[1 : len(want)-1]
		if got := jsonEscape(s); got != want {
			t.Errorf("jsonEscape(%q) = %q, want %q", s, got, want)
		}
	}
}

func TestMaskJSONFastScannerEdgeCases(t *testing.T) {
	secret := "alice@acme-corp.io"
	opts := Options{Personal: true, Words: []string{"mysecretword"}}

	// 1. Duplicate signature key overwritten to empty is NOT sealed.
	dupEmpty := []byte(`{"messages":[{"role":"assistant","content":[{"type":"thinking","signature":"sig123","signature":"","thinking":"contact alice@acme-corp.io"}]}]}`)
	out, n := MaskJSON(dupEmpty, opts)
	if n == 0 || bytes.Contains(out, []byte(secret)) {
		t.Fatalf("overwritten empty signature stayed sealed: n=%d out=%s", n, out)
	}

	// 1b. Distinct thoughtSignature and thought_signature keys do not clobber each other.
	distinctThought := []byte(`{"candidates":[{"content":{"parts":[{"thoughtSignature":"sig123","thought_signature":"","text":"contact alice@acme-corp.io"}]}}]}`)
	out, _ = MaskJSON(distinctThought, opts)
	if !bytes.Contains(out, []byte(secret)) {
		t.Fatalf("empty thought_signature clobbered non-empty thoughtSignature: out=%s", out)
	}

	// 2. Escaped key name "sign\u0061ture" IS recognized as sealed on thinking block.
	escSig := []byte(`{"messages":[{"role":"assistant","content":[{"type":"thinking","sign\u0061ture":"sig123","thinking":"contact alice@acme-corp.io"}]}]}`)
	out, _ = MaskJSON(escSig, opts)
	if !bytes.Contains(out, []byte(secret)) {
		t.Fatalf("escaped signature failed to protect thinking block: out=%s", out)
	}

	// 3. Privacy invariant: tool_use input containing "signature" MUST still be masked.
	toolArg := []byte(`{"messages":[{"role":"assistant","content":[{"type":"tool_use","id":"call_1","name":"send","input":{"type":"thinking","signature":"sig","note":"alice@acme-corp.io mysecretword"}}]}]}`)
	out, n = MaskJSON(toolArg, opts)
	if n == 0 || bytes.Contains(out, []byte(secret)) || bytes.Contains(out, []byte("mysecretword")) {
		t.Fatalf("tool_use input with signature was not masked: n=%d out=%s", n, out)
	}

	// 4. defs: description is masked, schema/grammar rule name is kept; text as string is NOT a def.
	defsBody := []byte(`{"tools":[{"name":"mysecretword","description":"ask alice@acme-corp.io","input_schema":{"properties":{"mysecretword":{"type":"string"}}}}],"text":"hello mysecretword"}`)
	out, _ = MaskJSON(defsBody, opts)
	if bytes.Contains(out, []byte(secret)) {
		t.Fatalf("tool description was not masked: %s", out)
	}
	if !bytes.Contains(out, []byte(`"name":"mysecretword"`)) {
		t.Fatalf("tool name was unexpectedly masked: %s", out)
	}
	if bytes.Contains(out, []byte(`"text":"hello mysecretword"`)) {
		t.Fatalf("string top-level text was treated as def: %s", out)
	}

	// 5. Malformed JSON falls back to plain Mask.
	bad := []byte(`{"text":"contact alice@acme-corp.io"`)
	out, n = MaskJSON(bad, opts)
	if n == 0 || bytes.Contains(out, []byte(secret)) {
		t.Fatalf("malformed JSON fallback failed: n=%d out=%s", n, out)
	}
}

func TestUnquoteJSONStringMatchesStdlib(t *testing.T) {
	cases := [][]byte{
		[]byte(`""`),
		[]byte(`"plain ascii"`),
		[]byte(`"a\nb\rc\td\be\ff\"g\\h\/i"`),
		[]byte(`"\u0041\u00e9\u4e2d\u0000\u001f"`),
		[]byte(`"\uD83D\uDE80"`),
		[]byte(`"\uD800"`),
		[]byte(`"\uDC00"`),
		[]byte(`"\uD800\uD800\uDC00"`),
		[]byte(`"\uD800x"`),
		[]byte(`"\u123"`),
		[]byte(`"\u123g"`),
		[]byte(`"\'bad"`),
		[]byte(`"\x41"`),
		[]byte("\"raw\nctrl\""),
		[]byte("\"raw\x00ctrl\""),
		[]byte("\"raw\x1fctrl\""),
		[]byte("\"ok \xe4\xb8\xad \xf0\x9f\x9a\x80\""),
		[]byte("\"bad \xff\xfe\x80 \\n end\""),
		[]byte("\"partial \xe2\x82 \\t end\""),
		[]byte(`"trailing\`),
		[]byte(`unquoted`),
	}
	for _, raw := range cases {
		var want string
		wantErr := json.Unmarshal(raw, &want)
		got, gotOK := unquoteJSONString(raw)
		if gotOK != (wantErr == nil) {
			t.Errorf("unquoteJSONString(%q): ok=%v, stdlib err=%v", raw, gotOK, wantErr)
			continue
		}
		if gotOK && got != want {
			t.Errorf("unquoteJSONString(%q) = %q, want %q", raw, got, want)
		}
	}
}

func TestSentSpansHeaderMatchesFmt(t *testing.T) {
	opts := []Options{
		{Route: "anthropic/claude", Secrets: true, Personal: true},
		{
			Route: "quote\"and\nline", Secrets: true, Personal: false, NamesByModel: true, MinScore: 0.725, ModelGeneration: "g2",
			Model: func([]string) [][]Found { return nil },
			ExtraModels: []PluginModel{
				{Model: func([]string) [][]Found { return nil }},
				{Model: func([]string) [][]Found { return nil }},
			},
			Kinds:       map[string]bool{"EMAIL": true, "PHONE": false, "API_KEY": true},
			PluginKinds: []PluginKind{{Kind: "USCC", Cat: "plugin:a:uscc", Off: true}, {Kind: "EMAIL", Cat: "plugin:b:email"}, {Kind: "USCC", Cat: "plugin:a:uscc"}},
			Actions:     map[string]string{"EMAIL": Warn, "USCC": Block},
			CatOn:       map[string]bool{"plugin:b:email": true, "plugin:a:uscc": false},
		},
		{Route: "", Secrets: false, Personal: true, MinScore: 1e-7, ModelGeneration: "v1\t0"},
	}
	for _, what := range []byte{sentKnown, sentModel} {
		for _, o := range opts {
			var want bytes.Buffer
			fmt.Fprintf(&want, "%d\x00%q\x00%t\x00%t\x00%t\x00%d\x00%t\x00%g\x00%q\x00",
				what, o.Route, o.Secrets, o.Personal, o.Model != nil, len(o.ExtraModels), o.NamesByModel, o.MinScore, o.ModelGeneration)
			kinds := make([]string, 0, len(o.Kinds))
			for k := range o.Kinds {
				kinds = append(kinds, k)
			}
			slices.Sort(kinds)
			fmt.Fprintf(&want, "%d\x00", len(kinds))
			for _, k := range kinds {
				fmt.Fprintf(&want, "%q\x00%t\x00", k, o.Kinds[k])
			}
			pks := slices.Clone(o.PluginKinds)
			slices.SortFunc(pks, func(a, b PluginKind) int {
				if c := strings.Compare(a.Kind, b.Kind); c != 0 {
					return c
				}
				if c := strings.Compare(a.Cat, b.Cat); c != 0 {
					return c
				}
				return int(boolInt(a.Off) - boolInt(b.Off))
			})
			fmt.Fprintf(&want, "%d\x00", len(pks))
			for _, pk := range pks {
				fmt.Fprintf(&want, "%q\x00%q\x00%t\x00", pk.Kind, pk.Cat, pk.Off)
			}
			actions := make([]string, 0, len(o.Actions))
			for k := range o.Actions {
				actions = append(actions, k)
			}
			slices.Sort(actions)
			fmt.Fprintf(&want, "%d\x00", len(actions))
			for _, k := range actions {
				fmt.Fprintf(&want, "%q\x00%q\x00", k, o.Actions[k])
			}
			catOn := make([]string, 0, len(o.CatOn))
			for c := range o.CatOn {
				catOn = append(catOn, c)
			}
			slices.Sort(catOn)
			fmt.Fprintf(&want, "%d\x00", len(catOn))
			for _, c := range catOn {
				fmt.Fprintf(&want, "%q\x00%t\x00", c, o.CatOn[c])
			}
			got := appendSentHeader(nil, what, o)
			if !bytes.Equal(got, want.Bytes()) {
				t.Errorf("what=%d opts=%+v:\n got  %q\n want %q", what, o, got, want.Bytes())
			}
		}
	}
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func BenchmarkRestoreShapes(b *testing.B) {
	mu.Lock()
	oldShapes, oldValues := shapes, values
	shapes = make(map[string]string, 100)
	values = make(map[string]string, 100)
	var sb strings.Builder
	pad := strings.Repeat("The gateway streamed output chunk with ordinary prose and JSON fields. ", 18)
	for i := range 50 {
		k := fmt.Sprintf("sk_fake_key_%04d_xxxxxxxxxxxx", i)
		shapes[k] = "API_KEY"
		values[k] = fmt.Sprintf("sk_real_key_%04d_yyyyyyyyyyyy", i)
		sb.WriteString(pad)
		sb.WriteString(k)
		sb.WriteByte('\n')
	}
	for i := range 50 {
		u := fmt.Sprintf("userfake%02d", i)
		shapes[u] = "USERNAME"
		values[u] = fmt.Sprintf("alice_%02d", i)
	}
	sb.WriteString("Hello Userfake07 and userfake42.\n")
	reindexShapes()
	mu.Unlock()
	b.Cleanup(func() {
		mu.Lock()
		shapes, values = oldShapes, oldValues
		reindexShapes()
		mu.Unlock()
	})
	input := sb.String()
	b.SetBytes(int64(len(input)))
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		put := map[string]int{}
		mu.RLock()
		out := restoreShapes(input, put)
		mu.RUnlock()
		if len(out) == 0 || put["userfake07"] != 1 || put["sk_fake_key_0000_xxxxxxxxxxxx"] != 1 {
			b.Fatalf("unexpected restore: len=%d put=%v", len(out), put)
		}
	}
}

func BenchmarkOutsideEscapesLarge(b *testing.B) {
	s := strings.Repeat(`{"line":"hello\nworld\u00e9\\path"},`, 8000)
	base := []span{
		{start: 15, end: 22, kind: "TERM"},
		{start: len(s)/2 + 3, end: len(s)/2 + 12, kind: "SECRET"},
		{start: len(s) - 20, end: len(s) - 5, kind: "EMAIL"},
	}
	buf := make([]span, len(base))
	b.SetBytes(int64(len(s)))
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		copy(buf, base)
		_ = outsideEscapes(s, buf[:len(base)])
	}
}

func BenchmarkInStringsLarge(b *testing.B) {
	var sb strings.Builder
	sb.WriteString(`{"items":[`)
	for i := range 2000 {
		if i > 0 {
			sb.WriteByte(',')
		}
		fmt.Fprintf(&sb, `{"cmd":"export FOO_%d=bar\\nbaz","n":%d}`, i, i)
	}
	sb.WriteString(`]}`)
	s := sb.String()
	base := []span{
		{start: 20, end: 40, kind: "SECRET"},
		{start: len(s) / 2, end: len(s)/2 + 18, kind: "SECRET"},
		{start: len(s) - 25, end: len(s) - 2, kind: "SECRET"},
	}
	buf := make([]span, len(base))
	b.SetBytes(int64(len(s)))
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		copy(buf, base)
		_ = inStrings(s, buf[:len(base)])
	}
}

func BenchmarkWordsAnyCaseLarge(b *testing.B) {
	s := strings.Repeat("The quick brown fox jumps over the lazy dog in production logs.\n", 2000) + "SecretProjectAlpha appeared once.\n"
	opts := Options{
		Words:        []string{"secretprojectalpha", "internalcodename", "acmecorporation", "phantomgateway"},
		WordsAnyCase: true,
		WordsWhole:   true,
	}
	b.SetBytes(int64(len(s)))
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		out, n := mask(s, opts, tag, false)
		if n != 1 || len(out) == 0 {
			b.Fatalf("n=%d len=%d", n, len(out))
		}
	}
}

func TestOutsideEscapesMatchesReference(t *testing.T) {
	ref := func(s string, found []span) []span {
		if len(found) == 0 || strings.IndexByte(s, '\\') < 0 {
			return found
		}
		type edges struct{ from, to int }
		esc := make([]edges, len(s)+1)
		for i := 0; i < len(s); i++ {
			if s[i] != '\\' {
				continue
			}
			n := 2
			if i+1 < len(s) && s[i+1] == 'u' {
				n = 6
			}
			end := min(i+n, len(s))
			for j := i + 1; j < end; j++ {
				esc[j] = edges{i + 1, end + 1}
			}
			i = end - 1
		}
		out := found[:0]
		for _, f := range found {
			if e := esc[f.start]; e.to > 0 {
				f.start = e.to - 1
			}
			if e := esc[f.end]; e.from > 0 {
				f.end = e.from - 1
			}
			if f.start < f.end {
				out = append(out, f)
			}
		}
		return out
	}
	rng := rand.New(rand.NewPCG(7, 11))
	samples := []string{
		`plain text`,
		`\\n\\\n\\u0061\u0061\u12\`,
		`a\u\nb\u1234\n`,
		strings.Repeat(`\`, 1500) + `n secret`, // triggers linear fallback > 1024 backslashes
		`ok ` + strings.Repeat(`\`, 1500) + `u0041 tail`,
	}
	alphabet := []byte{'a', 'b', '\\', 'u', 'n', '"', '0'}
	for range 200 {
		b := make([]byte, rng.IntN(40)+1)
		for i := range b {
			b[i] = alphabet[rng.IntN(len(alphabet))]
		}
		samples = append(samples, string(b))
	}
	for _, s := range samples {
		var found []span
		for range 12 {
			a := rng.IntN(len(s) + 1)
			b := rng.IntN(len(s) + 1)
			if a > b {
				a, b = b, a
			}
			found = append(found, span{start: a, end: b, kind: "SECRET"})
		}
		got := outsideEscapes(s, slices.Clone(found))
		want := ref(s, slices.Clone(found))
		if !slices.Equal(got, want) {
			t.Fatalf("outsideEscapes mismatch on len=%d:\n got %+v\nwant %+v", len(s), got, want)
		}
	}
}

func TestInStringsMatchesReference(t *testing.T) {
	ref := func(s string, found []span) []span {
		if len(found) == 0 || !json.Valid([]byte(s)) {
			return found
		}
		in := make([]int32, len(s))
		n := int32(0)
		for i := 0; i < len(s); i++ {
			if s[i] != '"' {
				continue
			}
			n++
			j := i + 1
			for ; j < len(s) && s[j] != '"'; j++ {
				in[j] = n
				if s[j] == '\\' && j+1 < len(s) {
					j++
					in[j] = n
				}
			}
			i = j
		}
		out := found[:0]
		for _, f := range found {
			a := f.start
			for a < f.end && in[a] == 0 {
				a++
			}
			if a == f.end {
				if bareValue(s, f.start, f.end) {
					f.bare = true
					out = append(out, f)
				}
				continue
			}
			b := a
			for b < f.end && in[b] == in[a] {
				b++
			}
			f.start, f.end = a, b
			out = append(out, f)
		}
		return out
	}
	samples := []string{
		`{"empty":"","k":"v\"q\\","num":12345,"arr":[1,true,"a",""]}`,
		`not json at all`,
		`{"cmd":"export DB_PASSWORD=Hunt3r!","n":99,"x":"foo"}`,
	}
	rng := rand.New(rand.NewPCG(13, 17))
	for _, s := range samples {
		for _, count := range []int{5, 70} { // exercise both bitmask/stack and heap paths
			found := make([]span, count)
			for i := range count {
				a := rng.IntN(len(s) + 1)
				b := rng.IntN(len(s) + 1)
				if a > b {
					a, b = b, a
				}
				found[i] = span{start: a, end: b, kind: "SECRET"}
			}
			got := inStrings(s, slices.Clone(found))
			want := ref(s, slices.Clone(found))
			if !slices.Equal(got, want) {
				t.Fatalf("inStrings mismatch (count=%d) on %s:\n got %+v\nwant %+v", count, s, got, want)
			}
		}
	}
}

func TestCrossScriptASCIIFoldComplete(t *testing.T) {
	for r := rune(0); r < 0x80; r++ {
		f := unicode.SimpleFold(r)
		for f != r {
			if f >= 0x80 && !hasCrossScriptASCIIFold(string(byte(r))) {
				t.Fatalf("ASCII %q (%U) folds to non-ASCII %U without being in hasCrossScriptASCIIFold", r, r, f)
			}
			f = unicode.SimpleFold(f)
		}
	}
}

func TestWordsAnyCaseMatchesRegexp(t *testing.T) {
	texts := []string{
		"Alpha beta ALPHA aLpHa alpha1 _alpha",
		"Kelvin \u212aelvin and long \u017fecret with 中文 alpha 词",
		strings.Repeat("x", 4094) + "AbCd" + strings.Repeat("y", 4096) + "aBcD",
		"123-ABC 123-abc 0.123-abc",
	}
	words := []string{"alpha", "kelvin", "secret", "abcd", "123-abc", "中文"}
	for _, s := range texts {
		for _, w := range words {
			for _, whole := range []bool{false, true} {
				got, gn := mask(s, Options{Words: []string{w}, WordsAnyCase: true, WordsWhole: whole}, tag, false)
				// Compare directly against regexp anyCase.
				re := anyCase(w)
				var wantSpans []span
				for i := 0; i <= len(s); {
					m := re.FindStringIndex(s[i:])
					if m == nil {
						break
					}
					a, b := i+m[0], i+m[1]
					if whole && !wholeWord(s, a, b) {
						i = a + 1
						for i < len(s) && s[i]&0xc0 == 0x80 {
							i++
						}
						continue
					}
					wantSpans = append(wantSpans, span{a, b, "TERM", ByWord, 0, false, knownByUnknown, ""})
					i = max(b, a+1)
				}
				want, wn := apply(s, wantSpans, tag, Options{Words: []string{w}, WordsAnyCase: true, WordsWhole: whole})
				if gn != wn || got != want {
					t.Errorf("mask(%q, w=%q, whole=%v): got (%d, %q), want (%d, %q)", s[:min(len(s), 24)], w, whole, gn, got[:min(len(got), 24)], wn, want[:min(len(want), 24)])
				}
			}
		}
	}
}

func TestSecretNameMatchesRegexp(t *testing.T) {
	names := []string{
		"", "a", "id", "key", "KEY", "pass", "PASS", "db_pass", "DB_PASS", "bypass",
		"password", "MyPasswd", "passphrase", "client_secret", "access_token",
		"max_tokens", "prompt_tokens", "token_count", "total_token_count", "tokens",
		"apikey", "api_key", "api-key", "x-api-key", "accessKey", "access-key", "access_key",
		"private_key", "private-key", "privatekey", "priv_key", "priv-key", "privkey",
		"public_key", "cache_key", "sort_key", "monkey_api_key", "key_api",
		"credential", "credentials", "Authorization", "authorisation", "Set-Cookie", "cookie",
		"type", "role", "content", "model", "status", "arguments", "encrypted_content",
		"api_\u212aey", "\u017fecret", "中文_token", "中文_next_page_token",
		"continuationToken", "continuation_token", "NextContinuationToken",
		"nextPageToken", "next_page_token", "pageToken", "page_token",
		"prevPageToken", "previous_page_token", "cursorToken", "syncToken", "resumeToken", "nextToken",
		"page_access_token", "sync_auth_token", "session_resume_token", "csrf_token", "mysecret_next_token",
		strings.Repeat("x", 140) + "_secret",
		strings.Repeat("x", 140) + "_tokens",
	}
	for _, name := range names {
		got := SecretName(name)
		low := strings.ToLower(name)
		want := secretName.MatchString(low) && !strings.HasSuffix(low, "tokens") && !strings.HasSuffix(low, "token_count") && !cursorTokenField(name)
		if got != want {
			t.Errorf("SecretName(%q) = %v, want %v", name, got, want)
		}
	}
}
