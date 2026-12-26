package catalog

import (
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"reflect"
	"runtime"
	"slices"
	"testing"
)

// filled gives v, and each thing in it, a value that isn't its zero one,
// but the field left out.
func filled(t *testing.T, v reflect.Value, name, leave string) {
	if name == leave {
		return
	}
	switch v.Kind() {
	case reflect.Struct:
		for i := range v.NumField() {
			filled(t, v.Field(i), name+"."+v.Type().Field(i).Name, leave)
		}
	case reflect.Pointer:
		v.Set(reflect.New(v.Type().Elem()))
		filled(t, v.Elem(), name, leave)
	case reflect.Slice:
		v.Set(reflect.MakeSlice(v.Type(), 1, 1))
		filled(t, v.Index(0), name+"[]", leave)
	case reflect.Map:
		v.Set(reflect.MakeMap(v.Type()))
		k, x := reflect.New(v.Type().Key()).Elem(), reflect.New(v.Type().Elem()).Elem()
		filled(t, k, name+"[k]", leave)
		filled(t, x, name+"[v]", leave)
		v.SetMapIndex(k, x)
	case reflect.String:
		v.SetString(name)
	case reflect.Bool:
		v.SetBool(true)
	case reflect.Int, reflect.Int64:
		v.SetInt(7)
	case reflect.Float64:
		v.SetFloat(7.5)
	default:
		t.Fatalf("%s is a %s: say here how it is filled", name, v.Kind())
	}
}

// A model read back from a set is the one put into it, whichever of its
// fields say something: a field added to mdModel that a row doesn't keep
// is lost without a word.
func TestSetGivesEachModelBack(t *testing.T) {
	var fields []string
	var walk func(rt reflect.Type, name string)
	walk = func(rt reflect.Type, name string) {
		fields = append(fields, name)
		if rt.Kind() == reflect.Struct {
			for i := range rt.NumField() {
				walk(rt.Field(i).Type, name+"."+rt.Field(i).Name)
			}
		}
	}
	walk(reflect.TypeFor[mdModel](), "m")
	if len(fields) < 15 {
		t.Fatalf("only %d fields tried: %v", len(fields), fields)
	}
	no, yes := false, true
	ms := map[string]mdModel{
		"plain":        {ID: "plain", Name: "Plain", Status: "beta"},
		"another-id":   {ID: "id", Name: "N"},
		"no-id":        {Name: "N", Family: "f"},
		"status":       {ID: "status", Status: "retired"},
		"cool":         {ID: "cool", Temperature: &no},
		"warm":         {ID: "warm", Temperature: &yes},
		"empty lists":  {ID: "empty lists", Modalities: mdModalities{Input: []string{}, Output: []string{}}, Reasoning: []mdReasoning{}},
		"input alone":  {ID: "input alone", Modalities: mdModalities{Input: []string{"text"}}},
		"output alone": {ID: "output alone", Modalities: mdModalities{Output: []string{"text"}}},
	}
	for i, n := range []int{math.MaxInt32, math.MaxInt32 + 1, -1, math.MinInt32 - 1} {
		for j := range 3 {
			m := mdModel{ID: fmt.Sprintf("big-%d-%d", i, j)}
			*[]*int{&m.Limit.Context, &m.Limit.Input, &m.Limit.Output}[j] = n
			ms[m.ID] = m
		}
	}
	for _, status := range statuses {
		id := "status-" + status
		ms[id] = mdModel{ID: id, Status: status}
	}
	for _, leave := range fields {
		var m mdModel
		filled(t, reflect.ValueOf(&m).Elem(), "m", leave)
		for _, id := range []string{"full" + leave, "own" + leave} {
			if leave != "m.ID" && id[0] == 'o' {
				m.ID = id
				m.Experimental = mdExperimental{} // or the row keeps it whole
				m.Status = "beta"
				if leave == "m.Status" {
					m.Status = ""
				}
			}
			ms[id] = m
		}
	}
	s := newTableIndex().setOfMap(ms)
	whole := 0
	for _, r := range s.rows {
		if r.whole != nil {
			whole++
		}
	}
	if whole == 0 || whole > len(ms)*2/3 {
		t.Errorf("%d of %d models are kept whole: nothing was tried of the rows, or of these", whole, len(ms))
	}
	if s.len() != len(ms) {
		t.Fatalf("%d models in the set, want %d", s.len(), len(ms))
	}
	want := slices.Sorted(maps.Keys(ms))
	i := 0
	for id, m := range s.all() {
		if id != want[i] {
			t.Fatalf("model %d is %q, want %q", i, id, want[i])
		}
		if !reflect.DeepEqual(m, ms[id]) {
			t.Errorf("%s: %+v\nwant %+v", id, m, ms[id])
		}
		if got := s.familyAt(i); got != ms[id].Family {
			t.Errorf("%s: family %q, want %q", id, got, ms[id].Family)
		}
		if got, ok := s.get(id); !ok || !reflect.DeepEqual(got, m) || !reflect.DeepEqual(s.at(i), m) || !reflect.DeepEqual(s.one(id), m) {
			t.Errorf("%s asked for: %+v, %v\nwant %+v", id, got, ok, m)
		}
		i++
	}
	for _, id := range []string{"", "a", "plai", "plain ", "zzz"} {
		if m, ok := s.get(id); ok || !reflect.DeepEqual(m, mdModel{}) || !reflect.DeepEqual(s.one(id), mdModel{}) {
			t.Errorf("%q is in the set: %+v", id, m)
		}
	}
	for m := range s.all() { // stopped before its end
		_ = m
		break
	}
}

// Of two models of one id the later is the one, as a map keeps it, and no
// set has none.
func TestSetKeepsTheLaterOfTwo(t *testing.T) {
	s := newTableIndex().setOf([]readModel{{"b", mdModel{ID: "b", Name: "1"}}, {"a", mdModel{ID: "a"}}, {"b", mdModel{ID: "b", Name: "2"}}, {"b", mdModel{ID: "b", Name: "3"}}})
	if s.len() != 2 || s.one("b").Name != "3" || s.one("a").ID != "a" {
		t.Errorf("%+v", s.asMap())
	}
	var none *modelSet
	if _, ok := none.get("a"); ok || none.len() != 0 || none.asMap() != nil {
		t.Error("no set has a model")
	}
	for id := range none.all() {
		t.Errorf("no set has %q", id)
	}
	if e := newTableIndex().setOf(nil); e.len() != 0 || e.asMap() == nil {
		t.Error("an empty set is none")
	}
}

// The catalog magpie ships with is what encoding/json reads of it, model by
// model.
func TestBundledCatalogsSetsAreItsModels(t *testing.T) {
	b := bundledForTest(t)
	var want map[string]struct{ Models map[string]mdModel }
	if err := json.Unmarshal(b, &want); err != nil {
		t.Fatal(err)
	}
	writeCatalog(t, string(b))
	all, n := load().mdev, 0
	for pid, p := range want {
		for id, m := range p.Models {
			if m.Cost != nil { // Claude's 1-hour cache write, filled in on load
				OneHourFor(id, m.Cost)
			}
			if got, ok := all[pid].Models.get(id); !ok || !reflect.DeepEqual(got, m) {
				t.Fatalf("%s/%s: %+v, %v\nwant %+v", pid, id, got, ok, m)
			}
			n++
		}
		if got := all[pid].Models.len(); got != len(p.Models) {
			t.Errorf("%s has %d models, want %d", pid, got, len(p.Models))
		}
	}
	if n < 5000 {
		t.Fatalf("only %d models tried", n)
	}
}

// A loaded catalog holds little for each model: 519 bytes while it was maps
// of whole entries and eleven more by bare id, about 230 as rows.
func TestLoadedCatalogIsSmall(t *testing.T) {
	if raceOn {
		t.Skip("the race detector's own memory is counted")
	}
	writeCatalog(t, string(bundledForTest(t)))
	Reset()
	held := func() uint64 {
		var m runtime.MemStats
		for range 3 {
			runtime.GC()
		}
		runtime.ReadMemStats(&m)
		return m.HeapAlloc
	}
	before := held()
	c := load()
	size := int(held() - before)
	n := 0
	for _, p := range c.mdev {
		n += p.Models.len()
	}
	runtime.KeepAlive(c)
	t.Logf("%d models: %d bytes held, %d for each", n, size, size/n)
	if per := size / n; per > 300 {
		t.Errorf("a loaded catalog of %d models holds %d bytes, %d for each: want at most 300", n, size, per)
	}
}
