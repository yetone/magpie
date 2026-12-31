package settings

import (
	"reflect"
	"sync"
)

// clone is a deep copy of s: every map, slice and pointer it holds is its
// own, so a caller changing what Load gave it changes nothing another
// caller holds, nor the settings parse keeps for the file's bytes.
func (s Settings) clone() Settings {
	out := s
	copyStructFieldsInPlace(reflect.ValueOf(&out).Elem(), settingsTypeInfo())
	return out
}

func (s *Settings) hasNonNilRefs() bool {
	return structHasNonNilRef(reflect.ValueOf(s).Elem(), settingsTypeInfo())
}

func structHasNonNilRef(v reflect.Value, p *structPlan) bool {
	for _, i := range p.refFields {
		if valueHasNonNilRef(v.Field(i)) {
			return true
		}
	}
	return false
}

func valueHasNonNilRef(v reflect.Value) bool {
	switch v.Kind() {
	case reflect.Map, reflect.Slice, reflect.Pointer, reflect.Interface, reflect.Chan, reflect.Func, reflect.UnsafePointer:
		return !v.IsNil()
	case reflect.Array:
		if plain(v.Type().Elem()) {
			return false
		}
		for i := range v.Len() {
			if valueHasNonNilRef(v.Index(i)) {
				return true
			}
		}
	case reflect.Struct:
		p := planFor(v.Type())
		if !p.plain {
			return structHasNonNilRef(v, p)
		}
	}
	return false
}

type structPlan struct {
	plain     bool
	refFields []int // fields that hold a map, slice, pointer, interface, or non-plain aggregate
}

var (
	plainCache       sync.Map // reflect.Type -> bool
	structPlanCache  sync.Map // reflect.Type -> *structPlan
	settingsTypeInfo = sync.OnceValue(func() *structPlan { return planFor(reflect.TypeFor[Settings]()) })
)

func planFor(t reflect.Type) *structPlan {
	if p, ok := structPlanCache.Load(t); ok {
		return p.(*structPlan)
	}
	p := &structPlan{plain: true}
	for i := range t.NumField() {
		if t.Field(i).Type == reflect.TypeFor[*origin]() {
			continue // a copy is read from where its original was
		}
		if !plain(t.Field(i).Type) {
			p.plain = false
			p.refFields = append(p.refFields, i)
		}
	}
	structPlanCache.Store(t, p)
	return p
}

func copyStructFields(dst, src reflect.Value, p *structPlan) {
	for _, i := range p.refFields {
		sf := src.Field(i)
		switch sf.Kind() {
		case reflect.Map, reflect.Slice, reflect.Pointer, reflect.Interface:
			if sf.IsNil() {
				continue
			}
		}
		deepCopy(dst.Field(i), sf)
	}
}

func copyStructFieldsInPlace(v reflect.Value, p *structPlan) {
	for _, i := range p.refFields {
		deepCopyInPlace(v.Field(i))
	}
}

func deepCopyInPlace(v reflect.Value) {
	switch v.Kind() {
	case reflect.Map, reflect.Slice, reflect.Pointer, reflect.Interface:
		if !v.IsNil() {
			deepCopy(v, v)
		}
	case reflect.Array:
		if !plain(v.Type().Elem()) {
			for i := range v.Len() {
				deepCopyInPlace(v.Index(i))
			}
		}
	case reflect.Struct:
		p := planFor(v.Type())
		if !p.plain {
			copyStructFieldsInPlace(v, p)
		}
	}
}

// deepCopy sets dst, a settable value of src's type, to a copy of src
// sharing no map, slice or pointer with it. A nil map or slice stays nil
// and an empty one stays empty, as normal and Save tell the two apart.
func deepCopy(dst, src reflect.Value) {
	switch src.Kind() {
	case reflect.Map:
		if src.IsNil() {
			dst.SetZero()
			return
		}
		t := src.Type()
		m := reflect.MakeMapWithSize(t, src.Len())
		// one key and value, set from each entry in turn: SetMapIndex
		// copies them into the map
		k, v := reflect.New(t.Key()).Elem(), reflect.New(t.Elem()).Elem()
		var kc, vc reflect.Value
		if !plain(t.Key()) {
			kc = reflect.New(t.Key()).Elem()
		}
		if !plain(t.Elem()) {
			vc = reflect.New(t.Elem()).Elem()
		}
		it := src.MapRange()
		for it.Next() {
			k.SetIterKey(it)
			v.SetIterValue(it)
			key, val := k, v
			if kc.IsValid() {
				kc.SetZero()
				deepCopy(kc, k)
				key = kc
			}
			if vc.IsValid() {
				vc.SetZero()
				deepCopy(vc, v)
				val = vc
			}
			m.SetMapIndex(key, val)
		}
		dst.Set(m)
	case reflect.Slice:
		if src.IsNil() {
			dst.SetZero()
			return
		}
		n := reflect.MakeSlice(src.Type(), src.Len(), src.Len())
		if plain(src.Type().Elem()) {
			reflect.Copy(n, src)
		} else {
			for i := range src.Len() {
				deepCopy(n.Index(i), src.Index(i))
			}
		}
		dst.Set(n)
	case reflect.Pointer:
		if src.IsNil() {
			dst.SetZero()
			return
		}
		p := reflect.New(src.Type().Elem())
		deepCopy(p.Elem(), src.Elem())
		dst.Set(p)
	case reflect.Interface:
		if src.IsNil() {
			dst.SetZero()
			return
		}
		v := reflect.New(src.Elem().Type()).Elem()
		deepCopy(v, src.Elem())
		dst.Set(v)
	case reflect.Array:
		dst.Set(src)
		if !plain(src.Type().Elem()) {
			for i := range src.Len() {
				deepCopy(dst.Index(i), src.Index(i))
			}
		}
	case reflect.Struct:
		dst.Set(src)
		p := planFor(src.Type())
		if !p.plain {
			copyStructFields(dst, src, p)
		}
	default:
		dst.Set(src)
	}
}

// plain is whether a value of t holds nothing shared: no map, slice,
// pointer or interface anywhere in it, so a plain assignment copies it.
func plain(t reflect.Type) bool {
	if v, ok := plainCache.Load(t); ok {
		return v.(bool)
	}
	res := true
	switch t.Kind() {
	case reflect.Map, reflect.Slice, reflect.Pointer, reflect.Interface, reflect.Chan, reflect.Func, reflect.UnsafePointer:
		res = false
	case reflect.Array:
		res = plain(t.Elem())
	case reflect.Struct:
		for i := range t.NumField() {
			if !plain(t.Field(i).Type) {
				res = false
				break
			}
		}
	}
	plainCache.Store(t, res)
	return res
}
