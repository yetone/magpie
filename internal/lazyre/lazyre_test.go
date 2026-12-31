package lazyre

import (
	"sync"
	"testing"
	"unsafe"
)

func TestCompiledOnFirstUse(t *testing.T) {
	r := New(`a(b+)`)
	if r.c != nil {
		t.Fatal("compiled at New")
	}
	if got := r.FindStringSubmatch("xabbb"); len(got) != 2 || got[1] != "bbb" {
		t.Fatalf("FindStringSubmatch = %q", got)
	}
	if r.c == nil {
		t.Fatal("not compiled after use")
	}
}

func TestConcurrentFirstUse(t *testing.T) {
	r := New(`^[0-9]+$`)
	var wg sync.WaitGroup
	for range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if !r.MatchString("123") {
				t.Error("no match")
			}
		}()
	}
	wg.Wait()
}

func TestBadPatternPanicsInMustAll(t *testing.T) {
	defer func() {
		allMu.Lock()
		last = last.next
		made--
		allMu.Unlock()
		if recover() == nil {
			t.Fatal("MustAll did not panic on a bad pattern")
		}
	}()
	New(`(`)
	MustAll()
}

// An RE is made for each of the patterns before main runs, so it stays in
// the 48-byte size class: what it makes on first use is one pointer away.
func TestSmallUntilUsed(t *testing.T) {
	if n := unsafe.Sizeof(RE{}); n > 48 {
		t.Fatalf("an RE is %d bytes, want at most 48", n)
	}
}

func TestAllInOrderMade(t *testing.T) {
	before := len(All())
	a, b := New(`a`), New(`b`)
	defer func() {
		allMu.Lock()
		last = last.next.next
		made -= 2
		allMu.Unlock()
	}()
	rs := All()
	if len(rs) != before+2 || rs[len(rs)-2] != a || rs[len(rs)-1] != b {
		t.Fatalf("All ends %v, want a then b", rs[len(rs)-2:])
	}
}
