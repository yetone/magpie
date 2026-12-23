package sessions

import (
	"encoding/binary"
	"encoding/json"
	"reflect"
	"testing"
)

// A subagent's fields are written under the keys StateMore had for them,
// and a record written when they were StateMore's reads into AgentOnly:
// a cache reads the same on either side of the move.
func TestSubagentFieldsKeepTheirKeys(t *testing.T) {
	meta := &ccSubMeta{AgentType: "Explore", Description: "d"}
	b, err := json.Marshal(moreBlob{nil, "look", true, meta})
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"task":"look","task_read":true,"sub_meta":{"agentType":"Explore","description":"d","parentAgentId":""}}`; string(b) != want {
		t.Fatalf("written as %s, want %s", b, want)
	}
	// as a magpie with them in StateMore wrote them, beside another field
	old := []byte(`{"named":"n","task":"look","task_read":true,"sub_meta":{"agentType":"Explore","description":"d"}}`)
	r := &reader{b: append(binary.AppendUvarint(nil, uint64(len(old))), old...)}
	m := readJSON(r, (*jsonIn).more)
	if r.bad || m.StateMore == nil || m.Named != "n" || m.Task != "look" || !m.TaskRead || !reflect.DeepEqual(m.SubMeta, meta) {
		t.Fatalf("read back as %+v %+v", m, m.StateMore)
	}
}

// none knows every field of AgentOnly: one set is not none.
func TestAgentOnlyNoneKnowsEveryField(t *testing.T) {
	if !(*AgentOnly)(nil).none() || !(&AgentOnly{}).none() {
		t.Fatal("an empty AgentOnly isn't none")
	}
	typ := reflect.TypeFor[AgentOnly]()
	for i := range typ.NumField() {
		var o AgentOnly
		f := reflect.ValueOf(&o).Elem().Field(i)
		switch f.Kind() {
		case reflect.String:
			f.SetString("x")
		case reflect.Bool:
			f.SetBool(true)
		case reflect.Pointer:
			f.Set(reflect.New(f.Type().Elem()))
		default:
			t.Fatalf("%s: kind %s not set by this test", typ.Field(i).Name, f.Kind())
		}
		if o.none() {
			t.Errorf("%s set, and none() says the AgentOnly is empty", typ.Field(i).Name)
		}
	}
}
