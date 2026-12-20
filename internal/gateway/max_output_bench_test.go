package gateway

import (
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// BenchmarkWithMaxOutput is a group's or a Max output's cap on a 2 MB
// conversation the request's earlier decodes have read: asking for less
// than the cap (sent as it is) and for more (lowered).
func BenchmarkWithMaxOutput(b *testing.B) {
	for _, c := range []struct {
		name  string
		proto provider.Protocol
		limit int
	}{
		{"anthropic-under", provider.Anthropic, 64000},
		{"anthropic-over", provider.Anthropic, 8192},
		{"chat-under", provider.Chat, 64000},
	} {
		b.Run(c.name, func(b *testing.B) {
			body := largeConversation(c.proto, "m", 300000)
			var seen struct {
				Model string `json:"model"`
			}
			if err := decodeJSONView(body, &seen); err != nil {
				b.Fatal(err)
			}
			b.SetBytes(int64(len(body)))
			b.ReportAllocs()
			for b.Loop() {
				_ = withMaxOutput(c.proto, body, c.limit)
			}
		})
	}
}
