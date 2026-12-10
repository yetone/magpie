package gateway

import (
	"bytes"
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// bodyIndex skips a picture's base64 by a byte of the needle base64
// never holds; it still finds what bytes.Index finds: before, after and
// across a picture, between pictures, in one that is escaped ("\/"), and
// needles made only of base64's bytes, which can be inside one.
func TestBodyIndexAcrossPictures(t *testing.T) {
	const abc = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"
	needles := []string{"web_search", "oogle_search", "googleSearch", "image/hei", `image\/hei`, "eXB",
		`"tools"`, `_call"`, `"compaction`, "video", `"$ref"`, `" "`, `a"`, `"a`, "a_b", "Q_", "_Q", `a=_`, `\"`}
	r := rand.New(rand.NewPCG(3, 4))
	picture := func() string {
		n := 64 + r.IntN(6000)
		var s strings.Builder
		for range n {
			c := abc[r.IntN(len(abc))]
			if c == '/' && r.IntN(2) == 0 {
				s.WriteByte('\\')
			}
			s.WriteByte(c)
		}
		if r.IntN(3) == 0 {
			s.WriteString("==")
		}
		return s.String()
	}
	text := []byte(` "eta:,{}_vXQ\`)
	for round := range 4000 {
		var b strings.Builder
		for b.Len() < 1024 || r.IntN(4) != 0 {
			switch r.IntN(4) {
			case 0:
				b.WriteString(`"data:image/png;base64,` + picture() + `"`)
			case 1:
				b.WriteString(picture()) // a picture with nothing around it
			case 2:
				b.WriteString(needles[r.IntN(len(needles))])
			default:
				for range r.IntN(40) {
					b.WriteByte(text[r.IntN(len(text))])
				}
			}
		}
		body := []byte(b.String())
		ns := needles
		if round%2 == 0 { // a needle cut from the body, often across a picture's end
			at := r.IntN(len(body) - 12)
			ns = []string{string(body[at : at+2+r.IntN(10)])}
		}
		for _, n := range ns {
			if got, want := bodyIndex(body, n), bytes.Index(body, []byte(n)); got != want {
				t.Fatalf("bodyIndex(%q) = %v, want %v (round %d, %d B)", n, got, want, round, len(body))
			}
		}
	}
	// a real request of three pictures
	body := imageConversation(provider.Chat, "m", 3)
	for _, n := range append(needles, `"go on"`, `"role"`, string(body[len(body)-30:])) {
		if got, want := bodyIndex(body, n), bytes.Index(body, []byte(n)); got != want {
			t.Errorf("three pictures: bodyIndex(%q) = %v, want %v", n, got, want)
		}
	}
}
