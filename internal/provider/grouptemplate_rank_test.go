package provider

import (
	"fmt"
	"reflect"
	"runtime"
	"testing"
)

// The six templates are made of the user's models ranked once: each
// sorting the whole list again (strongest, cheapest) was ~1 MB of every
// load of the Routing page. What each makes is what it makes alone.
func TestTemplatesRankModelsOnce(t *testing.T) {
	var ms []rated
	for i := range 300 {
		ms = append(ms, tm(fmt.Sprintf("p%d", i%7), fmt.Sprintf("model-%d", i), float64(1+i%50), i%3 == 0, fmt.Sprintf("2026-%02d-01", 1+i%12)))
	}
	ms = append(ms, tm("p1", "model-mini", 0.5, true, "2026-11-01"))
	all := templatesOf(ms, nil)
	for i, k := range TemplateKinds {
		if alone := templateOf(k, ms, nil); !reflect.DeepEqual(all[i], alone) {
			t.Fatalf("%s made with the others %+v, alone %+v", k, all[i], alone)
		}
	}
	least := func(f func()) uint64 {
		f()
		var l uint64
		for range 5 {
			var a, b runtime.MemStats
			runtime.ReadMemStats(&a)
			f()
			runtime.ReadMemStats(&b)
			if d := b.TotalAlloc - a.TotalAlloc; l == 0 || d < l {
				l = d
			}
		}
		return l
	}
	one := least(func() { templateOf(TemplateSmart, ms, nil) })
	six := least(func() { templatesOf(ms, nil) })
	t.Logf("one template %d B, all six %d B", one, six)
	if six > one*5/2 {
		t.Fatalf("all six templates allocate %d B against one's %d B: the models are ranked again for each", six, one)
	}
}
