package provider

import (
	"strings"
	"testing"
)

func TestTypedError(t *testing.T) {
	for _, c := range []struct {
		where, body, name string
		status            int
	}{
		{"Messages", `{"type":"error","error":{"type":"invalid_request_error","error_type":"context_length_exceeded","message":"m"}}`, "context_length_exceeded", 400},
		{"Chat", `{"error":{"code":503,"message":"m","metadata":{"error_type":"provider_overloaded"}}}`, "provider_overloaded", 503},
		{"Responses", `{"error":{"code":"server_error","message":"m"},"error_type":"timeout"}`, "timeout", 504},
		{"a failed response", `{"type":"response.failed","response":{"error_type":"rate_limit_exceeded","error":{"code":"rate_limit_exceeded"}}}`, "rate_limit_exceeded", 429},
		{"an error object", `{"code":403,"metadata":{"error_type":"refusal"}}`, "refusal", 403},
		{"a vendor's own", `{"error":{"error_type":"AccountThing","message":"m"}}`, "", 0},
		{"no string", `{"error":{"error_type":4,"message":"m"}}`, "", 0},
		{"quoted in the message", `{"error":{"message":"you sent \"error_type\":\"timeout\""}}`, "", 0},
		{"none", `{"error":{"type":"rate_limit_error","message":"m"}}`, "", 0},
		{"no JSON", `"error_type" timeout`, "", 0},
	} {
		if name, status := TypedError([]byte(c.body)); name != c.name || status != c.status {
			t.Errorf("%s: %q %d, want %q %d", c.where, name, status, c.name, c.status)
		}
	}
}

// The type is said after the vendor's words, once, and only when it says
// more than that there was an error; an error without one reads as before.
func TestAPIErrorSaysTheCanonicalType(t *testing.T) {
	for body, want := range map[string]string{
		`{"error":{"code":400,"message":"Provider returned error","metadata":{"error_type":"context_length_exceeded"}}}`:                              "Provider returned error (context_length_exceeded)",
		`{"type":"error","error":{"type":"billing_error","error_type":"payment_required","message":"Payment required: add credits"}}`:                 "Payment required: add credits",
		`{"type":"error","error":{"type":"invalid_request_error","error_type":"invalid_request","message":"Invalid Anthropic Messages API request"}}`: "Invalid Anthropic Messages API request",
		`{"type":"error","error":{"type":"invalid_request_error","message":"Provider returned error"}}`:                                               "Provider returned error",
		`{"error":{"message":"No.","error_type":"AccountThing"}}`:                                                                                     "No.",
	} {
		if got := APIError([]byte(body), "fallback"); got != want {
			t.Errorf("%s\nsays %q, want %q", body, got, want)
		}
	}
}

// A refusal can bring a large body; one with no error_type costs a scan.
func BenchmarkTypedErrorLargeBody(b *testing.B) {
	body := []byte(`{"error":{"message":"` + strings.Repeat("word ", 5<<20) + `"}}`)
	b.SetBytes(int64(len(body)))
	for b.Loop() {
		TypedError(body)
	}
}
