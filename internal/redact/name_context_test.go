package redact

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// A name a text declares (姓名是…) went as written beside AstrLink Guard
// when the model returned no span for it, and so did its repeats in the
// request (#7169, Laev; checked on Windows by qq01-hub).
func TestDeclaredChineseNamesFirstRequest(test *testing.T) {
	Forget()
	test.Cleanup(Forget)
	names := []string{string([]rune{26519, 20043, 38182}), string([]rune{21608, 30693, 23706})}
	text := fmt.Sprintf("我的姓名是%s，另一位联系人姓名是%s。\nRECEIPT {\"names\":[\"%s\",\"%s\"]}", names[0], names[1], names[0], names[1])
	model := &fakeModel{}
	masked, count := Mask(text, Options{Personal: true, Secrets: true, Model: model.find, NamesByModel: true})
	for _, name := range names {
		if strings.Contains(masked, name) {
			test.Errorf("declared name or its repeat remains in the first request: %q", masked)
		}
	}
	if count != 4 || strings.Count(masked, "{{PERSON_") != 4 {
		test.Errorf("masked %d values, want all four name occurrences: %q", count, masked)
	}
	if restored := Restore(masked, false); restored != text {
		test.Errorf("round trip changed the text: %q", restored)
	}
	if len(model.asked) != 1 {
		test.Errorf("model asked %d times, want once", len(model.asked))
	}
}

func TestDeclaredChineseNamesAllowGivenNameCharacters(test *testing.T) {
	Forget()
	test.Cleanup(Forget)
	names := []string{string([]rune{27784, 20043, 38182}), "许知岚", "司徒予和"}
	model := &fakeModel{}
	for _, name := range names {
		text := "我的姓名是" + name + "。\n[\"" + name + "\"]"
		masked := Preview(text, Options{Personal: true, Model: model.find, NamesByModel: true})
		if strings.Contains(masked, name) || strings.Count(masked, "{{PERSON_") != 2 {
			test.Errorf("a given-name character was treated as sentence prose: %q", masked)
		}
	}
}

func TestDeclaredChineseNamesAcrossRequestTexts(test *testing.T) {
	Forget()
	test.Cleanup(Forget)
	names := []string{"闻人锦岚", "澹台霁棠"}
	messages := make([]map[string]string, 214)
	for index := range messages {
		messages[index] = map[string]string{"role": "user", "content": fmt.Sprintf("History block %03d: ", index) + strings.Repeat("Review the implementation and preserve the contract. ", 10)}
	}
	messages[0]["content"] = fmt.Sprintf("RECEIPT {\"names\":[\"%s\",\"%s\"]}", names[0], names[1])
	messages[len(messages)-1]["content"] = fmt.Sprintf("我的姓名是%s，另一位联系人姓名是%s。", names[0], names[1])
	body, err := json.Marshal(map[string]any{"model": "masking-canary", "messages": messages})
	if err != nil {
		test.Fatal(err)
	}
	model := &fakeModel{}
	masked, count := MaskJSON(body, Options{Personal: true, Secrets: true, Model: model.find, NamesByModel: true, Route: test.Name()})
	for _, name := range names {
		if strings.Contains(string(masked), name) {
			test.Errorf("a name before its declaration remains in the first request")
		}
	}
	if count != 4 || strings.Count(string(masked), "{{PERSON_") != 4 {
		test.Errorf("masked %d values, want all four name occurrences", count)
	}
	if restored := RestoreJSON(masked); string(restored) != string(body) {
		test.Error("round trip changed the request")
	}
	if len(model.asked) != 1 || len(model.asked[0]) != 214 {
		test.Errorf("model was not asked once for the 214 texts: %d calls", len(model.asked))
	}
}

func TestDeclaredChineseNamesSupplementaryHan(test *testing.T) {
	Forget()
	test.Cleanup(Forget)
	name := string([]rune{26519, 134071, 38182})
	body := []byte(fmt.Sprintf(`{"messages":[{"role":"user","content":"[\"%s\"]"},{"role":"user","content":"姓名是%s。"}]}`, name, name))
	model := &fakeModel{}
	masked, count := MaskJSON(body, Options{Personal: true, Model: model.find, NamesByModel: true, Route: test.Name()})
	if count != 2 || strings.Contains(string(masked), name) {
		test.Errorf("a supplementary Han character prevented masking the earlier repeat: %d values", count)
	}
	if restored := RestoreJSON(masked); string(restored) != string(body) {
		test.Error("round trip changed the supplementary Han name")
	}
}

func TestDeclaredChineseNameSyntaxAndBoundaries(test *testing.T) {
	Forget()
	test.Cleanup(Forget)
	const name = "皇甫锦澄"
	model := &fakeModel{}
	options := Options{Personal: true, Model: model.find, NamesByModel: true, MinScore: 1}
	for _, text := range []string{
		"姓名：" + name + "。",
		"姓名 = " + name,
		"姓名为 " + name + "。",
		"姓名為 " + name + "。",
		`{"姓名":"` + name + `","names":["` + name + `"]}`,
	} {
		if masked := Preview(text, options); strings.Contains(masked, name) {
			test.Errorf("explicit name was not masked: %q", text)
		}
	}
	text := "姓名是" + name + "。\n[\"" + name + "\"] " + name + "路 prefix" + name + "suffix"
	masked := Preview(text, options)
	if strings.Count(masked, "{{PERSON_") != 2 || !strings.Contains(masked, name+"路") || !strings.Contains(masked, "prefix"+name+"suffix") {
		test.Errorf("a repeated name was missed or part of a longer word was masked: %q", masked)
	}
	for _, text := range []string{
		"## 关键发现；易触发；node_modules；sequential_cutoff",
		"工具名字是高效。姓名字段是文本。",
		"姓名是高效。姓名是关键。姓名是程序员。",
		"姓名是皇甫锦澄霁。",
	} {
		if masked := Preview(text, options); masked != text {
			test.Errorf("an ordinary word or incomplete longer name was masked: %q", masked)
		}
	}
}

func TestDeclaredChineseNameOptions(test *testing.T) {
	Forget()
	test.Cleanup(Forget)
	const name = "南宫锦霁"
	text := "姓名是" + name + "。\n[\"" + name + "\"]"
	for _, scenario := range []string{"no-model", "personal-off", "allowed", "warn", "block", "secrets-off"} {
		test.Run(scenario, func(subtest *testing.T) {
			model := &fakeModel{}
			var hits []Hit
			options := Options{Personal: true, Secrets: true, Model: model.find, NamesByModel: true, Seen: func(hit Hit) { hits = append(hits, hit) }}
			switch scenario {
			case "no-model":
				options.Model = nil
			case "personal-off":
				options.Personal = false
			case "allowed":
				options.Allow = []string{name}
			case "warn", "block":
				options.Actions = map[string]string{"PERSON": scenario}
			case "secrets-off":
				options.Secrets = false
			}
			masked := Preview(text, options)
			shouldMask := scenario == "block" || scenario == "secrets-off"
			if shouldMask && strings.Contains(masked, name) || !shouldMask && masked != text {
				subtest.Errorf("option was not respected: %q", masked)
			}
			if scenario == "warn" || scenario == "block" {
				if len(hits) != 2 {
					subtest.Fatalf("got %d hits, want both name occurrences", len(hits))
				}
				for _, hit := range hits {
					if hit.Kind != "PERSON" || hit.Action != scenario {
						subtest.Errorf("wrong action: %+v", hit)
					}
				}
			}
		})
	}
}

func TestDeclaredChineseNamesKeepSentPrefix(test *testing.T) {
	Forget()
	test.Cleanup(Forget)
	const name = "公孙锦澜"
	model := &fakeModel{}
	options := Options{Personal: true, Model: model.find, NamesByModel: true, Route: test.Name()}
	prefix := "Names [\"" + name + "\"]"
	if masked, _ := Mask(prefix, options); masked != prefix {
		test.Fatal("the undeclared name was masked before it was known")
	}
	body := []byte(fmt.Sprintf(`{"messages":[{"role":"user","content":%q},{"role":"user","content":"姓名是%s。"}]}`, prefix, name))
	masked, count := MaskJSON(body, options)
	if count != 1 || strings.Count(string(masked), name) != 1 {
		test.Errorf("previously sent prefix was rewritten or the new declaration was missed: %d", count)
	}
	options.Route += "-new-provider"
	masked, count = MaskJSON(body, options)
	if count != 2 || strings.Contains(string(masked), name) {
		test.Errorf("name was not masked afresh on another route: %d", count)
	}
}

func TestDeclaredChineseNamesRespectProtocolExemptions(test *testing.T) {
	Forget()
	test.Cleanup(Forget)
	name := string([]rune{35199, 38376, 38182, 38657})
	for _, scenario := range []struct {
		name string
		body string
	}{
		{"signed", `{"messages":[{"role":"assistant","content":[{"type":"thinking","thinking":"姓名是呼延锦桐。","signature":"synthetic-signature"}]},{"role":"user","content":"Names [\"呼延锦桐\"]"}]}`},
		{"definition", fmt.Sprintf(`{"tools":[{"type":"function","function":{"name":"lookup","description":"姓名是%s。","parameters":{"type":"object"}}}],"messages":[{"role":"user","content":"Names [\"%s\"]"}]}`, name, name)},
	} {
		test.Run(scenario.name, func(subtest *testing.T) {
			model := &fakeModel{}
			masked, count := MaskJSON([]byte(scenario.body), Options{Personal: true, Model: model.find, NamesByModel: true, Route: subtest.Name()})
			if count != 0 || string(masked) != scenario.body {
				subtest.Error("a protocol-exempt field seeded a name or was rewritten")
			}
		})
	}
}

func TestDeclaredChineseNameInEscapedToolArguments(test *testing.T) {
	Forget()
	test.Cleanup(Forget)
	name := string([]rune{24917, 23481, 38182, 38657})
	body := []byte(`{"messages":[{"role":"user","content":"姓名是` + name + `。"},{"role":"assistant","tool_calls":[{"id":"call_name_guard","type":"function","function":{"name":"lookup","arguments":"{\"person\":\"` + name + `\"}"}}]}]}`)
	model := &fakeModel{}
	masked, count := MaskJSON(body, Options{Personal: true, Secrets: true, Model: model.find, NamesByModel: true, Route: test.Name()})
	if count != 2 || strings.Contains(string(masked), name) || !strings.Contains(string(masked), "call_name_guard") || !strings.Contains(string(masked), "lookup") {
		test.Errorf("tool name, id or arguments were not handled correctly: %d", count)
	}
	if restored := RestoreJSON(masked); string(restored) != string(body) {
		test.Error("round trip changed the escaped tool arguments")
	}
}
