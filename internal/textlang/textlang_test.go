package textlang

import "testing"

func TestOfEachLanguage(t *testing.T) {
	for _, c := range []struct{ text, want string }{
		{"为什么 parse 会 panic？帮我看看 src/parser.rs", ZH},
		{"為什麼 parse 會 panic？幫我看看這個問題", ZHTW},
		{"parse がパニックするのはなぜですか？見てください", JA},
		{"parse 解析器が落ちる原因を調べて", JA}, // Han beside kana is Japanese
		{"parse가 왜 패닉하나요? 확인해 주세요", KO},
		{"Warum stürzt parse ab? Kannst du das bitte prüfen und es nicht löschen", DE},
		{"why does parse panic? please check it and fix the bug", EN},
		// mixed: a Chinese ask with English code and errors around it
		{"fn parse(s: &str) -> Ast { todo!() } thread 'main' panicked at src/parser.rs:3 not yet implemented\n修一下", ZH},
		// an English ask quoting one Chinese name or a German word isn't that language
		{"rename the 张 field to name, and the Straße column too", EN},
		{"", EN},
		{"   \n ", EN},
		{"🙂 123 {}", EN},
	} {
		if got := Of(c.text); got != c.want {
			t.Errorf("Of(%q) = %s, want %s", c.text, got, c.want)
		}
	}
}

// A text is only in a language when nothing in it says otherwise: any
// doubt is a no, since a wrong yes hides a translation without a word.
func TestOnly(t *testing.T) {
	const (
		zhPlain    = "把网页保存为可搜索的文件，保留原来的排版。"
		zhTerms    = "当用户提到 PDF、DOCX、XLSX 或 PPTX 文件时，使用 Python 和 LibreOffice 转换，支持 OCR、Markdown、HTML 输出。"
		zhStack    = "使用 FastAPI、PostgreSQL 和 Docker Compose 部署 Kubernetes 应用"
		zhBoth     = "生成公文" // the same in both scripts
		twPlain    = "將網頁儲存為可搜尋的檔案，保留原本的排版。"
		twTerms    = "使用 Playwright 測試網頁應用程式，並擷取 Chrome 與 WebKit 的畫面"
		jaPlain    = "ウェブページを検索できるファイルとして保存し、レイアウトをそのまま残します。"
		jaTerms    = "PDF や DOCX を Markdown に変換し、Python で表を抽出する"
		koPlain    = "웹 페이지를 검색할 수 있는 파일로 저장하고 레이아웃을 그대로 둡니다."
		koTerms    = "PDF와 DOCX 파일을 Markdown으로 변환합니다"
		dePlain    = "Speichert Webseiten als durchsuchbare Dateien und lässt das Layout, wie es ist."
		deThree    = "PDF-Dateien schnell zusammenfassen"
		enPlain    = "Save web pages as searchable files and keep their layout."
		enTriggers = "Use when the user says 帮我写一篇文章, 写文章, 写一篇论文 or 改一改我的论文 to draft it"
		zhThenEn   = "把网页转成 PDF。Triggers on: convert webpage, save as pdf, html to pdf"
		zhOfJa     = "把日语（ひらがな、カタカナ）的说明翻译成中文，并保留原文"
		zhShop     = "查询奈雪の茶的门店和菜单"
		jaKanji    = "自動翻訳の設定手順書作成支援"
		frPlain    = "Crée des images à partir du texte des pages"
		svPlain    = "Skapar och redigerar bilder på sidan för användare och öppnar dem"
		nlPlain    = "Maakt en bewerkt bestanden die je met een script wilt openen"
	)
	for _, c := range []struct {
		name, text string
		in         []string // the languages it is already in, as told
	}{
		{"Chinese", zhPlain, []string{"zh"}},
		{"Chinese with many English names", zhTerms, []string{"zh"}},
		{"Chinese, mostly names", zhStack, []string{"zh"}},
		{"Chinese both scripts write alike", zhBoth, []string{"zh"}},
		{"Traditional Chinese", twPlain, []string{"zh-TW"}},
		{"Traditional Chinese with English names", twTerms, []string{"zh-TW"}},
		{"Japanese", jaPlain, []string{"ja"}},
		{"Japanese with English names", jaTerms, []string{"ja"}},
		{"Korean", koPlain, []string{"ko"}},
		{"Korean with English names", koTerms, []string{"ko"}},
		{"German", dePlain, []string{"de"}},
		{"three words of German", deThree, nil},
		{"English", enPlain, nil},
		{"English quoting what a user says in Chinese", enTriggers, nil},
		{"Chinese with English after it", zhThenEn, nil},
		{"Chinese about Japanese", zhOfJa, nil},
		{"Chinese with a kana in a name", zhShop, nil},
		{"Japanese that is nearly all kanji", jaKanji, nil},
		{"French", frPlain, nil},
		{"Swedish", svPlain, nil},
		{"Dutch", nlPlain, nil},
		{"a name", "PDF", nil},
		{"nothing", " \n", nil},
		{"two characters", "周报", nil},
		{"code with a word of Chinese", "npx skills add foo/bar --all 安装", nil},
		{"English with a Chinese name", "WeChat 微信 bot", nil},
	} {
		for _, lang := range []string{EN, ZH, ZHTW, JA, KO, DE, "fr", ""} {
			want := false
			for _, l := range c.in {
				want = want || l == lang
			}
			if got := Only(lang, c.text); got != want {
				t.Errorf("%s: only %q = %v, want %v: %s", c.name, lang, got, want, c.text)
			}
		}
	}
}
