package gateway

import (
	"bufio"
	"encoding/json"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// The real streamed guard must use the user's language on every protocol,
// and keep its notice in an error event rather than assistant history
func TestReplyLoopNoticeInTheConversationsLanguage(t *testing.T) {
	for _, lang := range []struct{ name, ask, says string }{
		{"en", "why does parse panic?", "This reply was stopped"},
		{"zh", "parse 为什么会 panic？帮我看看", "这条回复已停止"},
		{"zh-TW", "parse 為什麼會 panic？幫我看看這個", "這則回覆已停止"},
		{"ja", "parse がパニックするのはなぜ？", "この応答を停止しました"},
		{"ko", "parse가 왜 패닉하나요?", "이 응답을 중단했습니다"},
		{"de", "Warum stürzt parse ab? Kannst du das prüfen?", "Diese Antwort wurde angehalten"},
	} {
		for _, x := range loopAsks {
			t.Run(lang.name+"/"+x.name, func(t *testing.T) {
				v := &loopingVendor{said: "Checking the parser now", letGo: make(chan bool, 4)}
				gw := deepseekOn(t, v)
				body := strings.Replace(x.body, "add TOML", lang.ask, 1)
				got := askStream(t, gw+x.path, body)
				var notices []string
				scan := bufio.NewScanner(strings.NewReader(got))
				for scan.Scan() {
					line := scan.Text()
					if !strings.HasPrefix(line, "data:") {
						continue
					}
					data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
					var event map[string]json.RawMessage
					if json.Unmarshal([]byte(data), &event) != nil {
						continue
					}
					errorBytes := event["error"]
					if string(event["type"]) == `"response.failed"` {
						var response struct{ Error json.RawMessage }
						if err := json.Unmarshal(event["response"], &response); err != nil {
							t.Fatal(err)
						}
						errorBytes = response.Error
					}
					if len(errorBytes) == 0 {
						if strings.Contains(data, lang.says) || strings.Contains(strings.ToLower(data), "magpie") {
							t.Fatalf("guard notice leaked into assistant content: %s", data)
						}
						continue
					}
					var failure struct{ Message string }
					if err := json.Unmarshal(errorBytes, &failure); err != nil {
						t.Fatal(err)
					}
					notices = append(notices, failure.Message)
				}
				if err := scan.Err(); err != nil {
					t.Fatal(err)
				}
				if len(notices) != 1 || !strings.Contains(notices[0], lang.says) {
					t.Fatalf("not told in %s through one error event: %q", lang.name, notices)
				}
				lower := strings.ToLower(notices[0])
				for _, forbidden := range []string{"magpie", "deepseek", "quota", "output limit"} {
					if strings.Contains(lower, forbidden) {
						t.Errorf("notice sent as history would expose %q: %s", forbidden, notices[0])
					}
				}
				if !magpieSaid(notices[0]) || textStatus(notices[0]+" (HTTP 503)") != 0 {
					t.Errorf("localized local guard was treated as a vendor failure: %s", notices[0])
				}
				if got := v.asked.Load(); got != 1 || !<-v.letGo {
					t.Fatalf("loop request was not stopped after one ask: %d", got)
				}
			})
		}
	}
}

// Both kinds of loop explain the observed repetition in either channel,
// and a relayed legacy notice still names no account failure
func TestReplyLoopNoticeVariantsAndRemoteRecognition(t *testing.T) {
	for _, c := range []struct{ lang, reasoning, text string }{
		{"en", "reasoning", "text"},
		{"zh", "推理", "正文"},
		{"zh-TW", "推理", "正文"},
		{"ja", "推論", "本文"},
		{"ko", "추론", "본문"},
		{"de", "Denkvorgang", "Text"},
		{"", "reasoning", "text"},
		{"unrecognized", "reasoning", "text"},
	} {
		for _, reasoning := range []bool{false, true} {
			for _, runOn := range []bool{false, true} {
				trip := loopTrip{reasoning: reasoning, runOn: runOn, window: 256, units: []string{"repeat-one", "repeat-two", "repeat-three", "repeat-four", "repeat-five", "repeat-six", "repeat-seven"}}
				got := trip.message(c.lang)
				want := c.text
				if reasoning {
					want = c.reasoning
				}
				if !strings.Contains(got, want) || !strings.Contains(got, "256") || !strings.Contains(got, "repeat-one") || !strings.Contains(got, "…") || strings.Contains(got, "repeat-seven") || strings.Contains(got, "%!") {
					t.Errorf("%s reasoning=%v runOn=%v: %q", c.lang, reasoning, runOn, got)
				}
				if !magpieSaid(got) || textStatus(got+" (HTTP 503)") != 0 {
					t.Errorf("local loop notice treated as upstream failure: %s", got)
				}
			}
		}
	}
	if !magpieSaid("Remote peer: magpie ended this reply: a loop (HTTP 503)") || textStatus("Remote peer: magpie ended this reply: a loop (HTTP 503)") != 0 {
		t.Error("a legacy peer's loop was treated as an upstream failure")
	}
	for _, ordinary := range []string{
		"The vendor is unavailable (HTTP 503)",
		"This reply was stopped because your quota is exhausted (HTTP 429)",
		"This reply was stopped: the model's text reached your quota (HTTP 429)",
		"这条回复已停止：余额不足 (HTTP 429)",
		"这条回复已停止: 模型的正文达到了配额上限 (HTTP 429)",
		"這則回覆已停止: 模型的正文達到了配額上限 (HTTP 429)",
		"この応答を停止しました: 使用量が上限に達しました (HTTP 429)",
		"이 응답을 중단했습니다: 사용량 한도에 도달했습니다 (HTTP 429)",
		"Diese Antwort wurde angehalten: Dein Kontingent ist aufgebraucht (HTTP 429)",
	} {
		if magpieSaid(ordinary) || textStatus(ordinary) == 0 {
			t.Errorf("an ordinary upstream failure was treated as a local guard: %s", ordinary)
		}
	}
}

// A translated stream resets its detector in place after a reasoning
// loop, but the notice after the second loop keeps the user's language
func TestReplyLoopReaskKeepsTheConversationsLanguage(t *testing.T) {
	for _, x := range loopAsks {
		t.Run(x.name, func(t *testing.T) {
			v := &loopingVendor{letGo: make(chan bool, 4)}
			gw := deepseekOn(t, v)
			got := askStream(t, gw+x.path, strings.Replace(x.body, "add TOML", "parse 为什么会 panic？帮我看看", 1))
			if !strings.Contains(got, "这条回复已停止") || strings.Contains(got, loopGuardSaid) || strings.Contains(got, x.done) {
				t.Fatalf("the error after re-asking was not Chinese: %s", got[max(len(got)-1500, 0):])
			}
			if asks := v.asked.Load(); asks != 2 {
				t.Fatalf("asked %d times, want the reasoning loop re-asked once", asks)
			}
			for range 2 {
				if !<-v.letGo {
					t.Fatal("a looping request was not let go")
				}
			}
			// The loop was an error, not a text the next request replays
			from := map[string]provider.Protocol{"chat": provider.Chat, "anthropic": provider.Anthropic, "responses": provider.Responses, "gemini": provider.Gemini}[x.name]
			var text strings.Builder
			decode := decoder(from)
			if err := readSSE(strings.NewReader(got), func(_, data string) error {
				return decode(data, func(ev Event) {
					if ev.Kind == KText {
						text.WriteString(ev.Text)
					}
				})
			}); err != nil {
				t.Fatal(err)
			}
			if strings.Contains(text.String(), "这条回复已停止") {
				t.Fatalf("the notice became assistant history: %s", text.String())
			}
		})
	}
}

// An exact cycle's notice names the block's size in every language, quotes
// nothing, and is still known as the guard's own (#6544)
func TestReplyLoopCycleNoticeInEachLanguage(t *testing.T) {
	for lang, says := range map[string]string{
		langEN: "block of 9", langZH: "9 行的内容", langZHTW: "9 行的內容",
		langJA: "9 行のまとまり", langKO: "9줄 묶음", langDE: "Block aus 9",
	} {
		for _, reasoning := range []bool{false, true} {
			got := loopTrip{reasoning: reasoning, window: 128, cycle: 9}.message(lang)
			if !strings.Contains(got, says) || !strings.Contains(got, "128") || strings.Contains(got, "%!") || strings.Contains(got, `"`) {
				t.Errorf("%s reasoning=%v: %q", lang, reasoning, got)
			}
			lower := strings.ToLower(got)
			for _, forbidden := range []string{"magpie", "quota", "output limit"} {
				if strings.Contains(lower, forbidden) {
					t.Errorf("%s: names %q: %s", lang, forbidden, got)
				}
			}
			if !magpieSaid(got) || textStatus(got+" (HTTP 502)") != 0 {
				t.Errorf("%s: a cycle notice taken for a vendor failure: %s", lang, got)
			}
		}
	}
}
