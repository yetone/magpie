package settings

import (
	"bytes"
	"reflect"
)

// origin is what a Settings was read from, carried by every copy of it, so
// that Save writes what its holder changed and nothing else. The settings
// a holder changes are up to a second old while a request holds them
// (filememo.Hold), and older when it did something slow before saving;
// written whole, they put back whatever another save, another magpie or
// the user's editor changed in between.
type origin struct {
	path string
	raw  []byte // settings.json's bytes it was read from
	// was is what the holder last knew the file to hold, when that isn't
	// raw: the Settings of a file that isn't there or can't be read, and
	// after a save the Settings saved. So the same Settings changed back
	// and saved again is a change, and a copy from before the save undoes
	// it. Read only, as it may be Ref's defaults, and set only under fileMu
	// held for a write.
	was *Settings
}

// known is what the holder last knew the file to hold.
func (o *origin) known() Settings {
	if o.was != nil {
		return *o.was
	}
	s, _, _ := decode(o.raw)
	return s.normal()
}

// saveOnto is Save, called with fileMu held for a write.
func saveOnto(s Settings) error {
	o := s.from
	if o == nil || o.path != pathNow() {
		// made without reading the file, or read from another one: whole
		return save(s, false)
	}
	saved := s.clone() // a save sorts and trims lists in place
	saved.from = nil
	// settings that can't be read are save's to refuse
	if now, err := loadChecked(); err == nil && !(o.was == nil && now.from.was == nil && bytes.Equal(o.raw, now.from.raw)) {
		s = over(o.known(), s, now)
	}
	if err := save(s, false); err != nil {
		return err
	}
	o.was = &saved
	return nil
}

// SaveOver is Save of s made from was without being a copy of it (a page's
// body, a backup): what s has as was does stays as the file has it now.
func SaveOver(was, s Settings) error {
	s.from = was.from
	return Save(s)
}

// together are the settings that are one choice in several fields: any of
// them changed, all are the changer's.
var together = [][]string{
	{"Dock", "DockWindow", "DockNever", "DockSettled"},
	{"WhatsNew", "NoWhatsNew"},
	{"LANKey", "LANKeyID"},
	{"DesktopIsolatedClaude", "DesktopIsolatedClaudeChosen"},
}

// over is now with what changed from was to s. A setting kept by key (a
// model's, an account's) is taken key by key; any other, a list too, whole.
func over(was, s, now Settings) Settings {
	from, to, out := reflect.ValueOf(&was).Elem(), reflect.ValueOf(&s).Elem(), reflect.ValueOf(&now).Elem()
	differs := func(a, b reflect.Value) bool { return !reflect.DeepEqual(a.Interface(), b.Interface()) }
	t := out.Type()
	for i := range t.NumField() {
		if !t.Field(i).IsExported() || !differs(from.Field(i), to.Field(i)) {
			continue
		}
		if t.Field(i).Type.Kind() == reflect.Map {
			out.Field(i).Set(overMap(from.Field(i), to.Field(i), out.Field(i)))
		} else {
			out.Field(i).Set(to.Field(i))
		}
	}
	for _, names := range together {
		for _, n := range names {
			if differs(from.FieldByName(n), to.FieldByName(n)) {
				for _, n := range names {
					out.FieldByName(n).Set(to.FieldByName(n))
				}
				break
			}
		}
	}
	return now
}

// overMap is over of one map.
func overMap(was, s, now reflect.Value) reflect.Value {
	out := reflect.MakeMapWithSize(s.Type(), now.Len())
	for it := now.MapRange(); it.Next(); {
		out.SetMapIndex(it.Key(), it.Value())
	}
	for it := was.MapRange(); it.Next(); {
		if !s.MapIndex(it.Key()).IsValid() {
			out.SetMapIndex(it.Key(), reflect.Value{}) // taken out
		}
	}
	for it := s.MapRange(); it.Next(); {
		if v := was.MapIndex(it.Key()); !v.IsValid() || !reflect.DeepEqual(v.Interface(), it.Value().Interface()) {
			out.SetMapIndex(it.Key(), it.Value())
		}
	}
	if out.Len() == 0 && s.IsNil() {
		return s
	}
	return out
}
