package otlp

import (
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/settings"
)

// protoCollector takes only the forms in takes, 415 for another, and keeps
// what it was sent.
func protoCollector(t *testing.T, takes ...string) (url string, got func() []string, bodies func() map[string][]byte) {
	t.Helper()
	type seen struct {
		path, form string
		body       []byte
	}
	requests := make(chan seen, 64)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		form := r.Header.Get("Content-Type")
		if r.Header.Get("Authorization") != "Bearer collector-test" {
			t.Errorf("sent without the user's header: %q", r.Header)
		}
		requests <- seen{r.URL.Path, form, b}
		if !slices.Contains(takes, form) {
			http.Error(w, "Unsupported content type: "+form, http.StatusUnsupportedMediaType)
			return
		}
		w.Header().Set("Content-Type", form)
	}))
	t.Cleanup(s.Close)
	last := map[string][]byte{}
	return s.URL, func() []string {
		var out []string
		for {
			select {
			case r := <-requests:
				out = append(out, r.path+" "+strings.TrimPrefix(r.form, "application/"))
				last[r.path+" "+r.form] = r.body
			default:
				return out
			}
		}
	}, func() map[string][]byte { return last }
}

// A collector that takes no JSON gets each signal as Protobuf at once, its
// next batch as Protobuf only, and the same call in it.
func TestOTelProtobufForACollectorThatTakesNoJSON(t *testing.T) {
	url, got, bodies := protoCollector(t, otelProtobuf)
	otelConfig(t, settings.OTel{Endpoint: url, Metrics: true})
	e := newOTelExporter()
	defer e.cancel()
	defer e.client.CloseIdleConnections()
	cfg, _ := settings.OTelExport()
	at := time.Unix(1700000000, 123456789)
	r := Record{RouteID: 42, Time: at, Agent: "pi", Provider: "deepseek", Model: "deepseek-chat", Input: 10, CacheRead: 3,
		Output: 4, Millis: 1200, Status: 200, ProviderKeyName: "PRIVATE-ACCOUNT"}
	failed := r
	failed.Status = 502
	batch := []otelItem{{record: r, config: cfg}, {record: failed, config: cfg}}
	e.flush(batch)
	if want, g := []string{"/v1/traces json", "/v1/traces x-protobuf", "/v1/metrics json", "/v1/metrics x-protobuf"}, got(); !slices.Equal(g, want) {
		t.Fatalf("first batch: %q", g)
	}
	e.flush(batch)
	if want, g := []string{"/v1/traces x-protobuf", "/v1/metrics x-protobuf"}, got(); !slices.Equal(g, want) {
		t.Fatalf("a later batch: %q", g)
	}

	traces, metrics := bodies()["/v1/traces "+otelProtobuf], bodies()["/v1/metrics "+otelProtobuf]
	if strings.Contains(string(traces)+string(metrics), "PRIVATE") {
		t.Fatal("the account's name was sent")
	}
	// ExportTraceServiceRequest 1 → ResourceSpans 2 → ScopeSpans 2 → Span
	spans := pbAll(t, pbAll(t, pbAll(t, traces, 1)[0], 2)[0], 2)
	if len(spans) != 2 {
		t.Fatalf("%d spans", len(spans))
	}
	for i, code := range []string{"\x00", "\x02"} {
		s := spans[i]
		if len(pbAll(t, s, 1)[0]) != 16 || len(pbAll(t, s, 2)[0]) != 8 || string(pbAll(t, s, 5)[0]) != "chat deepseek-chat" ||
			string(pbAll(t, s, 6)[0]) != "\x03" || string(pbAll(t, pbAll(t, s, 15)[0], 3)[0]) != code {
			t.Errorf("span %d: %x", i, s)
		}
		start, end := binary.LittleEndian.Uint64(pbAll(t, s, 7)[0]), binary.LittleEndian.Uint64(pbAll(t, s, 8)[0])
		if start != uint64(at.UnixNano()) || end-start != uint64(1200*time.Millisecond) {
			t.Errorf("span %d from %d to %d", i, start, end)
		}
	}
	// … → Metric 9 → Histogram 1 → HistogramDataPoint
	ms := pbAll(t, pbAll(t, pbAll(t, metrics, 1)[0], 2)[0], 2)
	if len(ms) != 2 || string(pbAll(t, ms[0], 1)[0]) != "gen_ai.client.operation.duration" || string(pbAll(t, ms[0], 3)[0]) != "s" {
		t.Fatalf("metrics: %x", ms)
	}
	points := pbAll(t, pbAll(t, ms[0], 9)[0], 1)
	if len(points) != 2 { // one that worked, one that failed
		t.Fatalf("%d points", len(points))
	}
	for _, p := range points {
		buckets, bounds := pbAll(t, p, 6)[0], pbAll(t, p, 7)[0]
		if n, sum := binary.LittleEndian.Uint64(pbAll(t, p, 4)[0]), math.Float64frombits(binary.LittleEndian.Uint64(pbAll(t, p, 5)[0])); n != 1 || sum != 1.2 {
			t.Errorf("count %d sum %v", n, sum)
		}
		if len(buckets) != len(bounds)+8 || math.Float64frombits(binary.LittleEndian.Uint64(bounds)) != .01 {
			t.Errorf("buckets %x bounds %x", buckets, bounds)
		}
	}
}

// Every other collector gets JSON alone, as before, and one that takes
// neither form is asked in each once a batch.
func TestOTelJSONWhereItIsTaken(t *testing.T) {
	for _, c := range []struct {
		name  string
		takes []string
		want  []string
	}{
		{"both", []string{otelJSON, otelProtobuf}, []string{"/v1/traces json", "/v1/traces json"}},
		{"neither", nil, []string{"/v1/traces json", "/v1/traces x-protobuf", "/v1/traces json", "/v1/traces x-protobuf"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			url, got, _ := protoCollector(t, c.takes...)
			otelConfig(t, settings.OTel{Endpoint: url})
			e := newOTelExporter()
			defer e.cancel()
			defer e.client.CloseIdleConnections()
			cfg, _ := settings.OTelExport()
			for range 2 {
				e.flush([]otelItem{{record: Record{Time: time.Now(), Status: 200}, config: cfg}})
			}
			if g := got(); !slices.Equal(g, c.want) {
				t.Fatalf("%q, want %q", g, c.want)
			}
		})
	}
}

// A collector changed for one that takes JSON alone, at the same address,
// gets JSON again.
func TestOTelBackToJSON(t *testing.T) {
	url, got, _ := protoCollector(t, otelJSON)
	otelConfig(t, settings.OTel{Endpoint: url})
	e := newOTelExporter()
	defer e.cancel()
	defer e.client.CloseIdleConnections()
	cfg, _ := settings.OTelExport()
	e.takes = map[string]string{url + "/v1/traces": otelProtobuf}
	for range 2 {
		e.flush([]otelItem{{record: Record{Time: time.Now(), Status: 200}, config: cfg}})
	}
	if want, g := []string{"/v1/traces x-protobuf", "/v1/traces json", "/v1/traces json"}, got(); !slices.Equal(g, want) {
		t.Fatalf("%q", g)
	}
}

// Every field an export can have has a number: what a session's spans add
// (a parent, bodies, a cost) as well.
func TestOTelProtoNamesEveryField(t *testing.T) {
	e := newOTelExporter()
	defer e.cancel()
	parent := "2122232425262728"
	span := &OTelSpan{TraceID: "0102030405060708090a0b0c0d0e0f10", SpanID: "1112131415161718", ParentID: parent, End: time.Unix(1700000009, 0),
		Name: "tool", Type: "tool", SessionID: "s", TraceName: "t", Session: true, Inferred: true}
	b, _ := json.Marshal(e.traces([]otelItem{{record: Record{Time: time.Unix(1700000000, 0), Agent: "codex", Status: 500, BodyIn: "<in> 你好 \xff", BodyOut: "out"}, span: span}}))
	p, err := otelProto("traces", b)
	if err != nil {
		t.Fatal(err)
	}
	s := pbAll(t, pbAll(t, pbAll(t, p, 1)[0], 2)[0], 2)[0]
	if hex.EncodeToString(pbAll(t, s, 4)[0]) != parent || hex.EncodeToString(pbAll(t, s, 1)[0]) != span.TraceID {
		t.Fatalf("%x", s)
	}
	if !strings.Contains(string(s), "<in> 你好 \ufffd") {
		t.Fatalf("the request's text: %q", s)
	}
	for _, bad := range []string{`{"resourceSpans":[],"new":1}`, `{"resourceSpans":[{"scopeSpans":[{"spans":[{"traceId":"xyz"}]}]}]}`, `[]`, `{`} {
		if _, err := otelProto("traces", []byte(bad)); err == nil {
			t.Errorf("%s: no error", bad)
		}
	}
}

func TestPbRejected(t *testing.T) {
	// partial_success{rejected_spans: 3, error_message: "no"}
	if n := pbRejected([]byte{0x0a, 6, 0x08, 3, 0x12, 2, 'n', 'o'}); n != 3 {
		t.Errorf("%d", n)
	}
	for _, b := range [][]byte{nil, {}, {0x0a, 0}, {0x0a, 9, 1}, {0x0a}, []byte("{}"), {0x0a, 2, 0x12, 0}} {
		if n := pbRejected(b); n != 0 {
			t.Errorf("%x: %d", b, n)
		}
	}
}

// pbAll is each value of field num in the message b: the bytes of a string
// or message, 4 or 8 of a fixed number, a varint as it is written.
func pbAll(t *testing.T, b []byte, num uint64) [][]byte {
	t.Helper()
	var out [][]byte
	for len(b) > 0 {
		tag, n := binary.Uvarint(b)
		if n <= 0 {
			t.Fatalf("no tag in %x", b)
		}
		b = b[n:]
		size := 0
		switch tag & 7 {
		case 0:
			_, size = binary.Uvarint(b)
		case 1:
			size = 8
		case 2:
			l, n := binary.Uvarint(b)
			b, size = b[n:], int(l)
		case 5:
			size = 4
		default:
			t.Fatalf("wire type %d", tag&7)
		}
		if size > len(b) {
			t.Fatalf("%d bytes of %d", size, len(b))
		}
		if tag>>3 == num {
			out = append(out, b[:size])
		}
		b = b[size:]
	}
	if out == nil {
		t.Fatalf("no field %d", num)
	}
	return out
}
