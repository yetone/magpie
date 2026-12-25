//go:build darwin && cgo

package netproxy

import (
	"reflect"
	"testing"

	"github.com/yetone/magpie/internal/proc"
)

// What this Mac answers magpie is what scutil prints.
func TestSystemAsScutilSays(t *testing.T) {
	for range 3 { // the settings may change between the two
		said, err := proc.Command("/usr/sbin/scutil", "--proxy").Output()
		if err != nil {
			t.Fatal(err)
		}
		got, ok := system()
		if !ok {
			t.Fatal("the system's proxies couldn't be read")
		}
		if reflect.DeepEqual(got, parseScutil(string(said))) {
			return
		}
	}
	t.Fatal("scutil prints other proxies than the system answers") // whose are the reader's own
}

func BenchmarkSystemProxies(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		if _, ok := system(); !ok {
			b.Fatal("no answer")
		}
	}
}
