package gateway

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

// schemaParts is n parts, each made from its number, with commas between.
func schemaParts(n int, part func(i int) string) string {
	parts := make([]string, n)
	for i := range parts {
		parts[i] = part(i)
	}
	return strings.Join(parts, ",")
}

// doublingSchema is n definitions that each refer twice to the next: a
// check of anything goes through 2^n of them.
func doublingSchema(n int, leaf string) string {
	return `{"$ref":"#/definitions/a0","definitions":{` + schemaParts(n, func(i int) string {
		return fmt.Sprintf(`"a%d":{"allOf":[{"$ref":"#/definitions/a%d"},{"$ref":"#/definitions/a%d"}]}`, i, i+1, i+1)
	}) + fmt.Sprintf(`,"a%d":%s}}`, n, leaf)
}

// A request's schema is the caller's, and a few KB of one can ask for
// gigabytes and hours. What is refused here took, before the work was
// bounded: 400 MB for the patterns, 330 MB for the long name, 2.3 s for
// the numbers, and seconds to days for the rest as they grow.
func TestAnswerSchemaWorkIsBounded(t *testing.T) {
	for name, schema := range map[string]string{
		"numbers of a million digits": `{"properties":{` + schemaParts(200, func(i int) string { return fmt.Sprintf(`"p%d":{"minimum":1e999999}`, i) }) + `}}`,
		"patterns of repeats":         `{"properties":{` + schemaParts(3, func(i int) string { return fmt.Sprintf(`"p%d":{"pattern":"(%s){1000}"}`, i, strings.Repeat("a", 3000)) }) + `}}`,
		"a long name over many":       `{"properties":{"` + strings.Repeat("n", 50000) + `":{"properties":{` + schemaParts(2000, func(i int) string { return fmt.Sprintf(`"p%d":{}`, i) }) + `}}}}`,
		"schemas inside one another":  strings.Repeat(`{"properties":{"a":`, 3000) + `{}` + strings.Repeat(`}}`, 3000),
		"references to odd places": `{"x":{` + schemaParts(5000, func(i int) string { return fmt.Sprintf(`"p%d":{}`, i) }) + `},"properties":{` +
			schemaParts(5000, func(i int) string { return fmt.Sprintf(`"p%d":{"$ref":"#/x/p%d"}`, i, i) }) + `}}`,
	} {
		t.Run(name, func(t *testing.T) {
			_, err := compileAnswerSchema(json.RawMessage(schema))
			if err == nil || !strings.Contains(err.Error(), "too much work") {
				t.Fatalf("%d bytes of schema: %.300v", len(schema), err)
			}
		})
	}
}

// A schema's check against a call is bounded too, and a call it can't
// finish for is not an answer. With 22 levels it took seconds unbounded,
// with 30 many minutes.
func TestAnswerCheckWorkIsBounded(t *testing.T) {
	for name, tc := range map[string]struct{ schema, input string }{
		"definitions that double": {doublingSchema(22, `{"type":"object"}`), `{}`},
		"numbers":                 {`{"properties":{"a":{"items":{"minimum":1}}}}`, `{"a":[` + schemaParts(200, func(int) string { return "1e999999" }) + `]}`},
		"a pattern on a long text": {`{"properties":{"a":{"pattern":"^(.*x?){1000}$"}}}`,
			`{"a":"` + strings.Repeat("a", 60000) + `"}`},
	} {
		t.Run(name, func(t *testing.T) {
			c := schemaTUI(t, tc.schema)
			res := c.answerCall("toolu_1", tc.input)
			if said, _ := res.Content[0]["text"].(string); !res.IsError || !strings.Contains(said, "too much work") {
				t.Fatalf("told %.300v", res)
			}
			if a := c.run.takeAnswer(); a != nil {
				t.Fatalf("%.100s was kept as the answer unchecked", a)
			}
		})
	}
}

// What is wrong with a call is told in a few KB: 16 levels of doubling
// used to say it in 8 MB.
func TestAnswerRefusalIsShort(t *testing.T) {
	c := schemaTUI(t, doublingSchema(16, `{"type":"number"}`))
	res := c.answerCall("toolu_1", `{}`)
	said, _ := res.Content[0]["text"].(string)
	if !res.IsError || !strings.Contains(said, "got object, want number") {
		t.Fatalf("told %.300v", res)
	}
	if len(said) > 3*mostSchemaSaid {
		t.Fatalf("told in %d bytes", len(said))
	}
	_, err := compileAnswerSchema(json.RawMessage(`{"properties":{` + schemaParts(5000, func(i int) string { return fmt.Sprintf(`"p%d":{"type":5}`, i) }) + `}}`))
	if err == nil || len(err.Error()) > 3*mostSchemaSaid {
		t.Fatalf("a schema of 5,000 mistakes is refused with %.300v", err)
	}
}

// An exponent past a million isn't read as a number at all; it used to be
// a nil one, and a panic.
func TestAnswerNumberPastReading(t *testing.T) {
	c := schemaTUI(t, `{"properties":{"a":{"minimum":1},"b":{"uniqueItems":true}}}`)
	if res := c.answerCall("toolu_1", `{"a":1e9999999}`); !res.IsError {
		t.Fatalf("told %v", res)
	}
	if res := c.answerCall("toolu_2", `{"b":[`+schemaParts(30, func(i int) string { return fmt.Sprintf("1e99999%d", 100+i) })+`]}`); res.IsError {
		t.Fatalf("thirty numbers apart: %v", res)
	}
}

// What people send fits well inside the bound: 300 models of ten fields
// that refer to one another, 9,000 schemas with 3,000 patterns, and 3,000
// items of a union of 100.
func TestAnswerSchemaRoomForLarge(t *testing.T) {
	models := `{"$ref":"#/$defs/M0","$defs":{` + schemaParts(300, func(i int) string {
		return fmt.Sprintf(`"M%d":{"type":"object","additionalProperties":false,"required":["f0","f1"],"properties":{`, i) + schemaParts(10, func(j int) string {
			return fmt.Sprintf(`"f%d":{"anyOf":[{"$ref":"#/$defs/M%d"},{"type":"null"},{"type":"string","maxLength":200,"pattern":"^[a-z]{1,40}$"}],"description":"what it is"}`, j, (i*7+j)%300)
		}) + `}}`
	}) + `}}`
	union := `{"type":"object","properties":{"items":{"type":"array","items":{"anyOf":[` + schemaParts(100, func(i int) string {
		return fmt.Sprintf(`{"type":"object","required":["kind","v"],"properties":{"kind":{"const":"k%d"},"v":{"type":"number"}}}`, i)
	}) + `]}}}}`
	items := func(kind string) string {
		return `{"items":[` + schemaParts(3000, func(i int) string { return fmt.Sprintf(`{"kind":"%s%d","v":%d.5}`, kind, i%100, i) }) + `]}`
	}
	for name, tc := range map[string]struct {
		schema, input string
		fits          bool
	}{
		"models":       {models, strings.Repeat(`{"f0":"abc","f1":`, 8) + `null` + strings.Repeat(`,"f2":"def"}`, 8), true},
		"models wrong": {models, `{"f0":"abc"}`, false},
		"union":        {union, items("k"), true},
		"union wrong":  {union, items("z"), false},
	} {
		t.Run(name, func(t *testing.T) {
			s, err := compileAnswerSchema(json.RawMessage(tc.schema))
			if err != nil {
				t.Fatalf("%.300v", err)
			}
			v, err := jsonschema.UnmarshalJSON(strings.NewReader(tc.input))
			if err != nil {
				t.Fatal(err)
			}
			// a third of the room is enough for each
			err = s.ValidateWithin(v, mostSchemaWork/3)
			if _, much := err.(*jsonschema.TooMuchWorkError); much || (err == nil) != tc.fits {
				t.Fatalf("fits %v, want %v: %.300v", err == nil, tc.fits, err)
			}
		})
	}
}
