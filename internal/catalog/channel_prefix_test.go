package catalog

import (
	"regexp"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

// channelPrefix reads ^[a-z]{2,24}- by hand; it answers as the regexp did,
// and allocates nothing.
func TestChannelPrefixAsTheRegexp(t *testing.T) {
	re := regexp.MustCompile(`^[a-z]{2,24}-`)
	ids := []string{"", "-", "a-", "ab-", "nyro-gpt-5.5", "nyro-gemini-3.8-flash", "Nyro-gpt-5", "gpt-5", "glm5",
		"doubao-seed-2", "openai-gpt-5", "x1-model", "ab_c-d", "zai-glm-5", "ab", "abc",
		strings.Repeat("a", 23) + "-x", strings.Repeat("a", 24) + "-x", strings.Repeat("a", 25) + "-x", strings.Repeat("a", 30)}
	for _, id := range ids {
		if got, want := channelPrefix(id), re.FindString(id); got != want {
			t.Errorf("channelPrefix(%q) = %q, the regexp %q", id, got, want)
		}
	}
	if !raceOn {
		if n := testenv.AllocsPerRun(50, func() { channelPrefix("nyro-gpt-5.5") }); n != 0 {
			t.Errorf("channelPrefix allocated %v times", n)
		}
	}
}
