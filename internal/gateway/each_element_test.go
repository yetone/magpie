package gateway

import (
	"fmt"
	"testing"
)

// A reasoning item whose content isn't a list panicked in eachElement, and
// the client's request ended with no answer.
func TestReasoningContentNotAList(t *testing.T) {
	for _, content := range []string{`0`, `1`, `true`, `"x"`, `""`, `{}`, `{"text":"x"}`} {
		it := fmt.Sprintf(`{"type":"reasoning","summary":[],"content":%s}`, content)
		if r := reasoningOf([]byte(it)); !r.reasoning || r.text || r.contentOK {
			t.Errorf("reasoningOf(%s) = %+v", it, r)
		}
		body := fmt.Sprintf(`{"model":"m","input":[%s]}`, it)
		withoutBareReasoning([]byte(body))
		withoutReasoningText([]byte(body))
	}
}

func TestEachElementOfWhatIsNoArray(t *testing.T) {
	for in, want := range map[string]int{
		``: 0, `0`: 0, `null`: 0, `"[1,2]"`: 0, `{"a":[1]}`: 0, `{}`: 0,
		`[]`: 0, `[ ]`: 0, `[1]`: 1, `[ 1 , [2,3] ,{"a":[4]}]`: 3,
	} {
		n := 0
		eachElement([]byte(in), func([]byte) bool { n++; return true })
		if n != want {
			t.Errorf("eachElement(%s) gave %d elements, want %d", in, n, want)
		}
	}
}
