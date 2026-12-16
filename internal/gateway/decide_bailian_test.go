package gateway

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
)

// Bailian's decision API doc's curl, its request and its answer byte for
// byte (help.aliyun.com/zh/model-studio/decision-model-api, Beijing):
// POST …/compatible-mode/v1/systemone, "model" "设为 decision-model".
const (
	bailianDocAsk    = `{"model":"decision-model","state":{"ticket_id":"T-1001","content":"订单支付后超过 24 小时仍未到账，用户无法继续使用核心服务，要求立即处理。"},"questions":{"department":{"type":"choice","instructions":"应该由哪个团队处理？","criteria":{"billing":"支付、退款和账单问题","technical":"产品故障和集成问题"}},"escalate":{"type":"noul","instructions":"是否需要立即通知值班人员？"},"severity":{"type":"score","instructions":"这个问题有多严重？","criteria":["轻微问题，不影响功能","部分功能受影响，但存在替代方案","核心功能不可用，没有替代方案","造成严重业务或安全影响"]}}}`
	bailianDocAnswer = `{"model":"decision-model","request_id":"7b986c65-b223-9341-b5f0-b988e27ecaac","answers":{"department":{"type":"choice","choice":"billing","confidence":0.88,"probabilities":{"billing":0.94,"technical":0.06}},"escalate":{"type":"noul","noul":0.99},"severity":{"type":"score","score":2.25,"confidence":0.91,"legend":{"0":"轻微问题，不影响功能","1":"部分功能受影响，但存在替代方案","2":"核心功能不可用，没有替代方案","3":"造成严重业务或安全影响"},"probabilities":{"0":0.0,"1":0.01,"2":0.73,"3":0.26}}},"usage":{"input_tokens":125},"latency_ms":52.9}`
	// the same answer's shape to a routing group's classifier question
	bailianIntentAnswer = `{"model":"decision-model","request_id":"7b986c65-b223-9341-b5f0-b988e27ecaac","answers":{"intent":{"type":"choice","choice":"code","confidence":0.88,"probabilities":{"code":0.94,"none":0.06}}},"usage":{"input_tokens":125},"latency_ms":52.9}`
)

// bailianSystemOne answers as Bailian's System One API at a workspace's
// host: the doc's answer to a request for decision-model, and DashScope's
// 404 for a model it doesn't serve (hoky on X: Bailian Decision Model's
// test answered 404). Each request's body is kept.
type bailianSystemOne struct {
	mu     sync.Mutex
	asked  []map[string]any
	answer string
}

func (b *bailianSystemOne) RoundTrip(r *http.Request) (*http.Response, error) {
	reply := func(status int, body string) *http.Response {
		return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body)), Request: r}
	}
	if r.URL.Host != "ws-1.cn-beijing.maas.aliyuncs.com" || r.Method != http.MethodPost || r.URL.Path != "/compatible-mode/v1/systemone" {
		return reply(http.StatusNotFound, ""), nil
	}
	if r.Header.Get("Authorization") != "Bearer sk-ws" {
		return reply(http.StatusUnauthorized, `{"error":{"message":"Invalid API-key provided.","type":"invalid_request_error","code":"invalid_api_key"}}`), nil
	}
	raw, _ := io.ReadAll(r.Body)
	var q map[string]any
	if json.Unmarshal(raw, &q) != nil {
		return reply(http.StatusUnprocessableEntity, ""), nil
	}
	b.mu.Lock()
	b.asked = append(b.asked, q)
	b.mu.Unlock()
	if q["model"] != "decision-model" {
		return reply(http.StatusNotFound, `{"error":{"message":"The model `+"`"+`decision-model-preview`+"`"+` does not exist or you do not have access to it.","type":"invalid_request_error","code":"model_not_found"}}`), nil
	}
	return reply(http.StatusOK, b.answer), nil
}

// A Bailian Decision Model account saved before 12-15, its model picked
// as the preview id, and a routing group's classifier that names it: the
// doc's request at /v1/systemone, under either id, and the classifier's
// question each reach Bailian as decision-model, and the doc's answer
// comes back.
func TestBailianDecisionAskedAsTheDocSays(t *testing.T) {
	fresh(t)
	p, err := provider.FromPreset("bailian-decision")
	if err != nil {
		t.Fatal(err)
	}
	p.Key, p.Decide, p.Models = "sk-ws", "https://ws-1.cn-beijing.maas.aliyuncs.com/compatible-mode/v1", []string{"decision-model-preview"}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	up := &bailianSystemOne{answer: bailianDocAnswer}
	s := New()
	s.client.Transport = up

	var doc map[string]any
	json.Unmarshal([]byte(bailianDocAsk), &doc)
	for _, model := range []string{"bailian-decision/decision-model", "bailian-decision/decision-model-preview", "bailian-decision"} {
		up.asked = nil
		ask := strings.Replace(bailianDocAsk, `"model":"decision-model"`, `"model":"`+model+`"`, 1)
		code, out := sendTo(s, "/v1/systemone", ask)
		if code != 200 {
			t.Fatalf("%s: %d %s", model, code, out)
		}
		var got, want map[string]any
		json.Unmarshal([]byte(out), &got)
		json.Unmarshal([]byte(bailianDocAnswer), &want)
		if g, _ := json.Marshal(got["answers"]); string(g) != string(mustJSON(want["answers"])) {
			t.Fatalf("%s: answered %s", model, out)
		}
		if len(up.asked) != 1 || string(mustJSON(up.asked[0])) != string(mustJSON(doc)) {
			t.Fatalf("%s: Bailian was asked %v\nwant the doc's %s", model, up.asked, bailianDocAsk)
		}
	}

	// a routing group's classifier, saved as the preview id
	up.asked, up.answer = nil, bailianIntentAnswer
	saved, err := provider.Find(p.ID)
	if err != nil {
		t.Fatal(err)
	}
	v, err := s.askDecider(5*time.Second, access.Identity{}, *saved, "decision-model-preview", []string{"code"}, before{}, false, "fix the failing test")
	if err != nil || v.Intent != "code" {
		t.Fatalf("classified %+v: %v", v, err)
	}
	if len(up.asked) != 1 || up.asked[0]["model"] != "decision-model" {
		t.Fatalf("the classifier asked %v", up.asked)
	}
}

// decision-model disabled in magpie (#1867): a request naming the preview
// id, which magpie sends as decision-model, is refused at /v1/systemone
// and by a routing group's classifier, and Bailian is never asked.
func TestBailianDecisionPreviewIdHeldToTheDisabledList(t *testing.T) {
	fresh(t)
	p, err := provider.FromPreset("bailian-decision")
	if err != nil {
		t.Fatal(err)
	}
	p.Key, p.Decide, p.Models = "sk-ws", "https://ws-1.cn-beijing.maas.aliyuncs.com/compatible-mode/v1", []string{"decision-model-preview"}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetDisabledModels([]string{p.ID + "/decision-model"}); err != nil {
		t.Fatal(err)
	}
	up := &bailianSystemOne{answer: bailianIntentAnswer}
	s := New()
	s.client.Transport = up
	// AskSystemOne posts through http.DefaultClient: Bailian is the fake
	// there too, so the old code's ask never leaves the test
	old := http.DefaultTransport
	http.DefaultTransport = up
	t.Cleanup(func() { http.DefaultTransport = old })
	for _, model := range []string{"bailian-decision/decision-model", "bailian-decision/decision-model-preview"} {
		ask := strings.Replace(bailianDocAsk, `"model":"decision-model"`, `"model":"`+model+`"`, 1)
		if code, out := sendTo(s, "/v1/systemone", ask); code == 200 {
			t.Fatalf("%s: answered %d %s", model, code, out)
		}
	}
	saved, err := provider.Find(p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if v, err := s.askDecider(5*time.Second, access.Identity{}, *saved, "decision-model-preview", []string{"code"}, before{}, false, "fix the failing test"); err == nil && v.Intent == "code" {
		t.Fatalf("the classifier was answered %+v", v)
	}
	if err := saved.AskSystemOne(t.Context(), "decision-model-preview"); err == nil || !strings.Contains(err.Error(), "disabled") {
		t.Fatalf("AskSystemOne: %v", err)
	}
	if len(up.asked) != 0 {
		t.Fatalf("Bailian was asked %v", up.asked)
	}
}
