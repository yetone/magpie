package provider

import (
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"
)

// jwaitq on Discord: intents written as paragraphs (150 to 200
// characters) went to Google's gemini-decision-1 as option ids, which
// Google takes only up to 128 characters. Each goes as a short id of its
// own text, the whole text its description, and Google's answer comes
// back under the intent's text.
func TestDecideNamesGoogleLongOptions(t *testing.T) {
	const (
		code = "实际执行任务与修改代码，对准确性和代码质量要求高。适用：开发新功能、增删改或重构代码、排查并修复Bug与报错、编写和运行测试、配置构建与部署环境、阅读大型代码库后做跨文件改动、设计数据结构与算法、处理并发与性能问题、需要多步规划并反复验证结果的工程任务。不适用：只问概念或用法、闲聊、翻译和总结等不需要改动任何文件的请求，这些交给轻量模型处理即可。"
		talk = "日常问答与轻量任务，对响应速度要求高、对推理深度要求低。适用：概念解释、知识问答、翻译润色、总结归纳文章或网页、闲聊、简单的单行命令或配置查询、给出思路建议但不改动代码、格式转换、写简短文案、回答关于工具用法的快速问题、查看文件内容并说明含义。不适用：需要修改代码、排查报错或在多个文件之间做改动的请求，以及任何需要反复运行和验证结果的任务。"
	)
	body, _ := json.Marshal(map[string]any{"model": GoogleDecision, "state": map[string]any{"message": "修一下登录报错"},
		"questions": map[string]any{
			"intent": map[string]any{"type": "choice", "instructions": "Which kind?", "criteria": map[string]any{"none of these": "The message is none of the other kinds", code: nil, talk: nil}},
			"level":  map[string]any{"type": "choice", "instructions": "Which level?", "criteria": map[string]any{code: "The highest level", talk: "The lowest level"}},
		}})
	sent, names := DecideAskNamed(ViaGoogle, GoogleDecision, body)
	var q struct {
		Questions map[string]struct {
			Criteria map[string]string `json:"criteria"`
		} `json:"questions"`
	}
	if err := json.Unmarshal(sent, &q); err != nil {
		t.Fatal(err)
	}
	ids := map[string]map[string]string{} // question: intent: id
	for k, x := range q.Questions {
		ids[k] = map[string]string{}
		for id, d := range x.Criteria {
			if !googleOptionOK(id) || len(id) > 128 {
				t.Fatalf("%s: id %q (%d characters, %d bytes)", k, id, utf8.RuneCountInString(id), len(id))
			}
			for _, in := range []string{code, talk} {
				if strings.HasPrefix(d, in) {
					ids[k][in] = id
					if !strings.HasPrefix(in, strings.TrimSuffix(id, "…")) {
						t.Fatalf("id %q is not the start of its intent", id)
					}
				}
			}
		}
		if len(ids[k]) != 2 {
			t.Fatalf("%s: intents not in the descriptions: %v", k, x.Criteria)
		}
	}
	if d := q.Questions["intent"].Criteria["none of these"]; d != "The message is none of the other kinds" {
		t.Fatalf("a short option renamed or changed: %v", q.Questions["intent"].Criteria)
	}
	if d := q.Questions["level"].Criteria[ids["level"][code]]; d != code+"\nThe highest level" {
		t.Fatalf("level's description %q", d)
	}
	answer, _ := json.Marshal(map[string]any{"answers": map[string]any{
		"intent": map[string]any{"type": "choice", "choice": ids["intent"][code], "confidence": 0.9,
			"probabilities": map[string]any{ids["intent"][code]: 0.93, ids["intent"][talk]: 0.05, "none of these": 0.02}},
		"level": map[string]any{"type": "choice", "choice": ids["level"][talk], "confidence": 0.8,
			"probabilities": map[string]any{ids["level"][code]: 0.1, ids["level"][talk]: 0.9}},
	}, "usage": map[string]int{"total_input_tokens": 9}})
	_, b := DecideResult(ViaGoogle, GoogleDecision, 200, answer)
	var a struct {
		Answers map[string]struct {
			Choice        string             `json:"choice"`
			Probabilities map[string]float64 `json:"probabilities"`
		} `json:"answers"`
		Usage map[string]int `json:"usage"`
	}
	if err := json.Unmarshal(names.Answer(b), &a); err != nil {
		t.Fatal(err)
	}
	if a.Answers["intent"].Choice != code || a.Answers["intent"].Probabilities[code] != 0.93 || a.Answers["intent"].Probabilities["none of these"] != 0.02 ||
		a.Answers["level"].Choice != talk || a.Answers["level"].Probabilities[talk] != 0.9 || a.Usage["input_tokens"] != 9 {
		t.Fatalf("answer read back %+v", a)
	}
}

// Keys a vendor takes go as they are: short options to Google, and
// anything to a vendor with no documented limit (Jev, OpenAI).
func TestDecideNamesKeepTakenKeys(t *testing.T) {
	long := strings.Repeat("长", 200)
	short := `{"model":"m","state":"hi","questions":{"intent":{"type":"choice","criteria":{"简单任务":null,"复杂任务":"hard"}}}}`
	for _, c := range []struct{ via, body string }{
		{ViaGoogle, short},
		{ViaSystemOne, `{"model":"m","state":"hi","questions":{"a b":{"type":"choice","criteria":{"` + long + `":null,"x":null}}}}`},
		{ViaOpenAI, `{"model":"m","state":"hi","questions":{"intent":{"type":"choice","criteria":{"` + long + `":null,"x":null}}}}`},
	} {
		sent, names := DecideAskNamed(c.via, "m", []byte(c.body))
		if want := DecideAsk(c.via, "m", []byte(c.body)); string(sent) != string(want) {
			t.Fatalf("%s: sent %s\nwant %s", c.via, sent, want)
		}
		if names.questions != nil || names.options != nil {
			t.Fatalf("%s: renamed %+v", c.via, names)
		}
	}
}

// A question key Google or a Clef turns away goes as a plain key, and
// its answer comes back under the key asked; two that come out the same
// stay apart.
func TestDecideNamesQuestionKeys(t *testing.T) {
	body := `{"model":"m","state":"hi","questions":{"is it urgent?":{"type":"noul","instructions":"Urgent?"},"is it urgent!":{"type":"noul","instructions":"Really?"},"is_it_urgent":{"type":"noul","instructions":"Same?"},"紧急吗":{"type":"noul","instructions":"急?"}}}`
	for _, c := range []struct{ via, model string }{{ViaGoogle, GoogleDecision}, {ViaCloudflare, "@cf/cloudflare/clef-flash"}} {
		sent, names := DecideAskNamed(c.via, c.model, []byte(body))
		var q map[string]any
		if err := json.Unmarshal(sent, &q); err != nil {
			t.Fatal(err)
		}
		qs := q["questions"].(map[string]any)
		if len(qs) != 4 || qs["is_it_urgent"].(map[string]any)["instructions"] != "Same?" {
			t.Fatalf("%s: sent %v", c.via, qs)
		}
		answers := map[string]any{}
		for k, v := range qs {
			if !googleQuestionKey.MatchString(k) {
				t.Fatalf("%s: key %q", c.via, k)
			}
			answers[k] = map[string]any{"type": "noul", "noul": 0.5, "said": v.(map[string]any)["instructions"]}
		}
		b, _ := json.Marshal(map[string]any{"answers": answers})
		var a struct {
			Answers map[string]map[string]any `json:"answers"`
		}
		if err := json.Unmarshal(names.Answer(b), &a); err != nil {
			t.Fatal(err)
		}
		for k, said := range map[string]string{"is it urgent?": "Urgent?", "is it urgent!": "Really?", "is_it_urgent": "Same?", "紧急吗": "急?"} {
			if a.Answers[k]["said"] != said {
				t.Fatalf("%s: %q answered %v", c.via, k, a.Answers)
			}
		}
	}
}

// An option Google would turn away for its spaces or control characters
// is renamed too, and two long options sharing their start stay apart.
func TestDecideNamesOptionsApart(t *testing.T) {
	a := strings.Repeat("同", 130) + "甲"
	b := strings.Repeat("同", 130) + "乙"
	c := " 前后有空格 "
	d := "全角　空格"
	body, _ := json.Marshal(map[string]any{"model": "m", "state": "hi", "questions": map[string]any{
		"k": map[string]any{"type": "choice", "criteria": map[string]any{a: nil, b: nil, c: nil, d: nil, "ok": nil}}}})
	sent, names := DecideAskNamed(ViaGoogle, GoogleDecision, body)
	var q struct {
		Questions map[string]struct {
			Criteria map[string]string `json:"criteria"`
		} `json:"questions"`
	}
	if err := json.Unmarshal(sent, &q); err != nil {
		t.Fatal(err)
	}
	crit := q.Questions["k"].Criteria
	if len(crit) != 5 || crit["ok"] != "" {
		t.Fatalf("criteria %v", crit)
	}
	for id, desc := range crit {
		if !googleOptionOK(id) || len(id) > 128 {
			t.Fatalf("id %q", id)
		}
		if id != "ok" && names.options["k"][id] != desc {
			t.Fatalf("%q: description %q, read back as %q", id, desc, names.options["k"][id])
		}
	}
}
