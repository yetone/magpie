package gateway

import (
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// A relay's refusal of 4 MB, all of it echoes of the request, is told to the
// agent in the time a short one is.
func TestRefusalOfManyEchoes(t *testing.T) {
	const n = 200_000
	for name, body := range map[string]string{
		"fields":  `{"error":{"message":"bad request","type":"invalid_request_error"},"e":[` + strings.Repeat(`{"request_body":{}},`, n) + `0]}`,
		"strings": `{"error":{"message":"bad request","type":"invalid_request_error"},"e":[` + strings.Repeat(`"request body: {",`, n) + `0]}`,
	} {
		t.Run(name, func(t *testing.T) {
			setup(t, provider.Chat, &fake{t: t, reply: body, ctype: "application/json", code: 400})
			inOneGo(t, name, func() {
				if code, got := post(t, "/v1/chat/completions", `{"model":"fake/m1","messages":[{"role":"user","content":"hi"}]}`); code != 400 || !strings.Contains(got, "bad request") {
					t.Errorf("%d %.200s", code, got)
				}
			})
		})
	}
}
