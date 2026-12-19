package agent

import (
	"reflect"
	"testing"
	"unsafe"
)

// TestOptionEqualSeesEveryField sets each of Option's fields in turn, the
// unexported ones too, and wants Equal to tell the option apart from the
// one without it, as reflect.DeepEqual, which it stands in for, does.
func TestOptionEqualSeesEveryField(t *testing.T) {
	a := Option{Value: "m", Icons: []string{"x"}}
	if b := a; !a.Equal(&b) {
		t.Fatal("an option isn't Equal to its copy")
	}
	ty := reflect.TypeFor[Option]()
	for i := range ty.NumField() {
		b := a
		f := reflect.ValueOf(&b).Elem().Field(i)
		f = reflect.NewAt(f.Type(), unsafe.Pointer(f.UnsafeAddr())).Elem()
		switch f.Kind() {
		case reflect.String:
			f.SetString(f.String() + "+")
		case reflect.Bool:
			f.SetBool(!f.Bool())
		case reflect.Int:
			f.SetInt(f.Int() + 1)
		case reflect.Float64:
			f.SetFloat(f.Float() + 0.5)
		case reflect.Slice:
			f.Set(reflect.Append(f, reflect.ValueOf("y")))
		default:
			t.Fatalf("Option.%s is a %s: teach this test and Equal about it", ty.Field(i).Name, f.Kind())
		}
		if a.Equal(&b) || b.Equal(&a) {
			t.Errorf("Option.%s differs and Equal says alike", ty.Field(i).Name)
		}
		if reflect.DeepEqual(a, b) {
			t.Errorf("Option.%s: the test changed nothing", ty.Field(i).Name)
		}
	}
	// a list of no icons is not the same as no list: DeepEqual's answer
	none, empty := Option{Value: "m"}, Option{Value: "m", Icons: []string{}}
	if none.Equal(&empty) != reflect.DeepEqual(none, empty) {
		t.Error("nil and empty Icons: Equal and DeepEqual differ")
	}
}
