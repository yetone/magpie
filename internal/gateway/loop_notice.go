package gateway

import (
	"fmt"
	"strings"
	"sync"
)

// loopGuardSaid begins the English notice, recognized as a local error
// even when another gateway relays it (magpieSaid).
const loopGuardSaid = "This reply was stopped"

// loopNotice is the reply-loop notice in one language: colon follows the
// prefix and semi the reason, in that language's punctuation.
type loopNotice struct {
	prefix, reasoning, text, tool, lines, runOn, cycle, next, colon, semi string
	// blank is a tool call's arguments run on in blank space (blankRun)
	blank string
}

// loopNotices are errors a client can copy into the conversation, so they
// name neither this product nor a vendor's limits, only the loop seen.
var loopNotices = map[string]loopNotice{
	langEN: {
		loopGuardSaid, "reasoning", "text", "tool call",
		"the model's %s was stuck in a loop, its last %d lines and sentences all among the same %d (%s)",
		"the model's %s was stuck in a loop, its last %d characters the same over and over without a break (%s)",
		"the model's %s was stuck in a loop, its last %d lines and sentences repeating the same block of %d, at least four times",
		"Ask again, or set Settings › Models › Replies › Stop looping replies off",
		": ", ". ",
		"the model's tool call was stuck writing blank space, its last %d characters spaces, tabs and newlines and nothing else",
	},
	langZH: {
		"这条回复已停止", "推理", "正文", "工具调用",
		"模型的%s陷入了循环，最近 %d 行和句子都在重复同样的 %d 种内容（%s）",
		"模型的%s陷入了循环，最近 %d 个字符一直不间断地重复相同内容（%s）",
		"模型的%s陷入了循环，最近 %d 行和句子在重复同一段 %d 行的内容，至少四遍",
		"请重新提问，或在 设置 › 模型 › 回复 › 停止循环的回复 中关闭这项检查",
		"：", "；",
		"模型的工具调用陷入了循环，最近 %d 个字符全是空格、制表符和换行，没有别的内容",
	},
	langZHTW: {
		"這則回覆已停止", "推理", "正文", "工具呼叫",
		"模型的%s陷入了循環，最近 %d 行和句子都在重複同樣的 %d 種內容（%s）",
		"模型的%s陷入了循環，最近 %d 個字元一直不間斷地重複相同內容（%s）",
		"模型的%s陷入了循環，最近 %d 行和句子在重複同一段 %d 行的內容，至少四遍",
		"請重新提問，或在 設定 › 模型 › 回覆 › 停止循環的回覆 中關閉這項檢查",
		"：", "；",
		"模型的工具呼叫陷入了循環，最近 %d 個字元全是空格、定位字元和換行，沒有別的內容",
	},
	langJA: {
		"この応答を停止しました", "推論", "本文", "ツール呼び出し",
		"モデルの%sがループし、直近の %d 行と文が同じ %d 種類の内容を繰り返しています（%s）",
		"モデルの%sがループし、直近の %d 文字が途切れず同じ内容を繰り返しています（%s）",
		"モデルの%sがループし、直近の %d 行と文が同じ %d 行のまとまりを少なくとも4回繰り返しています",
		"もう一度依頼するか、設定 › モデル › 応答 › ループする応答を止める をオフにしてください",
		"：", "。",
		"モデルのツール呼び出しがループし、直近の %d 文字が空白、タブ、改行だけになっています",
	},
	langKO: {
		"이 응답을 중단했습니다", "추론", "본문", "도구 호출",
		"모델의 %s이 반복에 빠져 최근 %d개 줄과 문장이 같은 %d가지 내용만 반복했습니다(%s)",
		"모델의 %s이 반복에 빠져 최근 %d개 문자가 끊임없이 같은 내용만 반복했습니다(%s)",
		"모델의 %s이 반복에 빠져 최근 %d개 줄과 문장이 같은 %d줄 묶음을 네 번 이상 반복했습니다",
		"다시 요청하거나 설정 › 모델 › 답변 › 반복되는 답변 중단을 꺼 주세요",
		": ", ". ",
		"모델의 도구 호출이 반복에 빠져 최근 %d개 문자가 공백, 탭, 줄바꿈뿐이었습니다",
	},
	langDE: {
		"Diese Antwort wurde angehalten", "Denkvorgang", "Text", "Tool-Aufruf",
		"das Modell war im %s in einer Schleife, die letzten %d Zeilen und Sätze wiederholten dieselben %d Inhalte (%s)",
		"das Modell war im %s in einer Schleife, die letzten %d Zeichen wiederholten sich ohne Unterbrechung (%s)",
		"das Modell war im %s in einer Schleife, die letzten %d Zeilen und Sätze wiederholten mindestens viermal denselben Block aus %d",
		"Frag erneut oder schalte Einstellungen › Modelle › Antworten › Schleifende Antworten beenden aus",
		": ", ". ",
		"das Modell schrieb in einem Tool-Aufruf nur noch Leerraum, die letzten %d Zeichen nichts als Leerzeichen, Tabs und Zeilenumbrüche",
	},
}

// message is what the agent and the logs are told, in the conversation's
// language, and in English for an empty or unknown one.
func (t loopTrip) message(lang string) string {
	n, ok := loopNotices[lang]
	if !ok {
		n = loopNotices[langEN]
	}
	what := n.text
	switch {
	case t.reasoning:
		what = n.reasoning
	case t.tool:
		what = n.tool
	}
	quoted := make([]string, 0, 7)
	for i, u := range t.units {
		if i == 6 {
			quoted = append(quoted, "…")
			break
		}
		quoted = append(quoted, fmt.Sprintf("%q", u))
	}
	why := fmt.Sprintf(n.lines, what, t.window, len(t.units), strings.Join(quoted, " "))
	switch {
	case t.blank:
		why = fmt.Sprintf(n.blank, t.window)
	case t.cycle > 0:
		why = fmt.Sprintf(n.cycle, what, t.window, t.cycle)
	case t.runOn:
		why = fmt.Sprintf(n.runOn, what, t.window, strings.Join(quoted, " "))
	}
	return n.prefix + n.colon + why + n.semi + n.next
}

// loopGuardMessage says whether msg is a reply-loop notice: an older
// peer's English one, or a newer one in any language. Neither is an
// upstream failure.
func loopGuardMessage(msg string) bool {
	for _, needle := range loopNeedles() {
		if strings.Contains(msg, needle) {
			return true
		}
	}
	return false
}

// loopNeedles are what loopGuardMessage finds a notice by, made once: every
// failed reply, and every error event of a stream, is asked whether it is
// one, and making them on each ask was about 120 allocations a request.
var loopNeedles = sync.OnceValue(func() []string {
	needles := []string{"magpie ended this reply"}
	for _, n := range loopNotices {
		// the blank form names no channel, only its count
		before, _, _ := strings.Cut(n.blank, "%d")
		needles = append(needles, n.prefix+n.colon+before)
		for _, form := range []string{n.lines, n.runOn, n.cycle} {
			// the prefix alone can open a vendor's quota error too, so
			// the whole loop sentence up to its count is needed
			before, _, _ := strings.Cut(form, "%d")
			for _, channel := range []string{n.reasoning, n.text, n.tool} {
				needles = append(needles, n.prefix+n.colon+fmt.Sprintf(before, channel))
			}
		}
	}
	return needles
})
