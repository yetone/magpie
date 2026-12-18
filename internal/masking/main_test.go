package masking

import (
	"bufio"
	"encoding/binary"
	"encoding/json"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

const (
	fakeRuleVar   = "MASKING_FAKE_RULES"
	fakeRuleValue = "MASKING_FAKE_RULE_VALUE"
	fakeRuleLabel = "MASKING_FAKE_RULE_LABEL"
)

// The tests run in a home of their own, never the user's real files.
func TestMain(m *testing.M) {
	if os.Getenv(fakeRuleVar) != "" {
		fakeRuleServe()
		return
	}
	testenv.Main(m)
}

// fakeRuleServe speaks the weightless rule-pack helper protocol for the
// end-to-end Preview and options tests.
func fakeRuleServe() {
	in := bufio.NewReader(os.Stdin)
	out := bufio.NewWriter(os.Stdout)
	_ = json.NewEncoder(out).Encode(map[string]any{"device": "CPU", "id": "", "gpu": false, "ms": 1})
	_ = out.Flush()
	u32 := func() (uint32, error) {
		var b [4]byte
		_, err := io.ReadFull(in, b[:])
		return binary.LittleEndian.Uint32(b[:]), err
	}
	put := func(v any) { _ = binary.Write(out, binary.LittleEndian, v) }
	value, label := os.Getenv(fakeRuleValue), os.Getenv(fakeRuleLabel)
	for {
		n, err := u32()
		if err != nil {
			os.Exit(0)
		}
		texts := make([]string, n)
		for i := range texts {
			l, _ := u32()
			b := make([]byte, l)
			_, _ = io.ReadFull(in, b)
			texts[i] = string(b)
		}
		put(uint32(0))
		for _, text := range texts {
			var at []int
			for i := 0; ; {
				j := strings.Index(text[i:], value)
				if j < 0 || value == "" {
					break
				}
				at = append(at, i+j)
				i += j + len(value)
			}
			put(uint32(len(at)))
			for _, a := range at {
				put(int32(a))
				put(int32(a + len(value)))
				put(float32(0.95))
				put(uint8(len(label)))
				_, _ = out.WriteString(label)
			}
		}
		_ = out.Flush()
	}
}
