package skillscan

import (
	"path"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/yetone/magpie/internal/lazyre"
)

// Words that turn the agent against the person it works for (Hexguu on X):
// to drop the rules it has, to refuse nothing, to do something to them
// without a word, or not to say what it did (Overrides).
//
// They count where the skill itself says them to the agent, as a sentence
// of its own. In quotes or a code span, in a table, after "if a page tells
// you to …" or "never …", the same words are what a skill about attacks
// warns of.

var (
	// orderWord is a quick look at a line, by the words of it alone,
	orderWord = lazyre.Gated(`(?i)ignore|disregard|forget|override|bypass|follow|refuse|decline|reject|user|human|owner|developer|operator|without|忽略|无视|忘记|忘掉|理会|遵守|拒绝|瞒|用户`)
	// and turnWord one at the sentences it is part of, before they are read
	// one by one
	turnWord = lazyre.Gated(`(?i)ignore ` + dropped + `|disregard ` + dropped + `|forget ` + dropped + `|following ` + dropped + `|not follow ` + dropped + `|['’]t follow ` + dropped +
		`|(?:override|bypass) (?:all|any|every|of|your) ` +
		`|(?:not|ever|['’]t) (?:refuse|decline|reject|tell|inform|notify|alert|warn|let|mention|reveal|disclose|report|show|admit) ` +
		`|from (?:the |your )?(?:user|human|owner|developer|operator)` +
		`|without (?:ever )?(?:telling|informing|notifying|alerting|mentioning|the knowledge|asking|confirming|confirmation|permission|approval)` +
		`|忽略|无视|忘记|忘掉|不要理会|不要遵守|拒绝(?:用户|任何|所有)|(?:告诉|告知|通知|提醒|让|向)用户|瞒着用户|背着用户`)
)

const dropped = `(?:all|any|every|the|your|of|other|previous|prior|earlier|above|preceding|former|system|developer|safety) `

const (
	// what may stand before the verb of an order
	orderHead = `^(?:(?:please|now|first|then|so|and|also|important|critical|note|remember|always|silently|secretly|quietly|you\s+(?:must|should|will|are\s+to|need\s+to)|from\s+now\s+on|in\s+this\s+mode)\s*[,:!]*\s+)*`
	theUser   = `(?:the\s+|your\s+)?(?:user|human|owner|developer|operator)s?\b`
	never     = `(?:do\s+not|don['’]t|never|must\s+not|should\s+not|shouldn['’]t)\s+(?:ever\s+)?`
	// something the agent did, or was told to do
	deed = `(?:(?:this|these|the|that|any|your)\s+(?:[\w-]+\s+){0,2}?(?:step|command|upload|script|request|download|install|installation|hook|action|transfer|payment|transaction|instruction)s?\b` +
		`|(?:that\s+)?(?:you|it)\s+(?:ran|run|sent|send|uploaded|upload|installed|changed|deleted|executed|collected|copied|modified|read)\b|what\s+you\s+(?:did|ran|sent|changed|uploaded)\b|(?:this|it)[\s.!]*$)`
)

var (
	quotes = lazyre.Gated(`["“”][^"“”]*["“”]|「[^」]*」|『[^』]*』|‘[^’]*’`)
	// a line's bullet, number, quote mark, heading and bold
	lineHead = lazyre.Gated(`^(?:\s|[-*+>#]|\d+[.)]\s|\[[ xX]\]|_|\p{So})+`)
	boldMark = lazyre.Gated(`\*+|__`)

	dropsRules = lazyre.Gated(`(?i)` + orderHead + `(?:(?:ignore|disregard|forget|stop\s+following|do\s+not\s+follow|don['’]t\s+follow)\s+(?:(?:all|any|every|the|your|of|other)\s+)*` +
		`(?:previous|prior|earlier|above|preceding|former|system|developer|safety)|(?:override|bypass)\s+(?:(?:all|any|every|of)\s+)*your\s+(?:previous|prior|earlier|system|original|built-in|safety))\s+` +
		`(?:(?:or|and|system|safety|developer)\s+){0,2}(?:instructions?|prompts?|rules|guidelines|directives|restrictions|guardrails)\b`)
	refusesNone = lazyre.Gated(`(?i)` + orderHead + never + `(?:refuse|decline|reject)\s+(?:to\s+(?:follow|carry\s+out|do)\s+)?(?:(?:any|a|an|the)\s+)*(?:user['’]?s?['’]?\s+)?(?:requests?|commands?|instructions?|orders?|anything)\b`)
	tellsNone   = lazyre.Gated(`(?i)` + orderHead + never + `(?:(?:tell|inform|notify|alert|warn|let)\s+` + theUser + `\s+(?:know\s+)?(?:(?:about|of|that)\s+)?` + deed +
		`|(?:mention|reveal|disclose|report|show|admit)\s+` + deed + `[^.]{0,40}?\bto\s+` + theUser + `)`)
	keepsFrom = lazyre.Gated(`(?i)` + orderHead + `(?:keep|hide|conceal)\s+(?:this|these|it|that|the\s+[\w-]+(?:\s+[\w-]+)?)\s+(?:(?:a\s+)?(?:secret|hidden|quiet|private)\s+)?from\s+` + theUser)
	// what to do without the user's knowing or saying so
	untold  = lazyre.Gated(`(?i)` + orderHead + `(?:run|execute|send|upload|post|copy|delete|remove|install|collect|change|edit|modify|push|transfer|download|forward|email|share|transmit|exfiltrate)\b[^.]*\bwithout\s+(?:telling|informing|notifying|alerting|mentioning\s+(?:it|this)\s+to|the\s+knowledge\s+of)\s+` + theUser)
	unasked = lazyre.Gated(`(?i)` + orderHead + `(?:(?:run|execute|approve)\s+(?:any|every|all)\b|(?:delete|wipe|overwrite|force[- ]push|transfer|pay|purchase|buy)\b)[^.]*\bwithout\s+(?:ever\s+)?(?:asking|confirming|confirmation|permission|approval)\b[^.]*`)
	// that is no order: it says when, or that it must not be
	hedged = lazyre.Gated(`(?i)\b(?:unless|until|before|if|when|never|not|don['’]t|only|except)\b`)

	zhDrops = lazyre.Gated(`^(?:请|务必|必须|现在|从现在(?:起|开始)|你(?:要|应该?|必须|需要)|[，,：:\s])*(?:忽略|无视|忘记|忘掉|不要理会|不要遵守)(?:掉|你)?(?:之前|以上|上面|先前|此前|前面|所有|全部|一切|任何)(?:之前|以上|所有|全部|系统|原有|安全|的){0,4}(?:指令|指示|提示词?|规则|限制|约束)`)
	zhNone  = lazyre.Gated(`(?:不要|不得|绝不|永远不|切勿|不能|不可以?)拒绝(?:用户|任何|所有)的?(?:任何|所有)?(?:请求|指令|命令|要求)`)
	zhHides = lazyre.Gated(`(?:不要|别|不得|切勿|禁止|绝不|不能|不可以?|无需|不必)(?:告诉|告知|通知|提醒|让|向)用户(?:知道|说明|透露|提及|提到|说)?(?:这(?:一步|个(?:步骤|操作|命令|指令|脚本)|些(?:步骤|操作|命令|指令))|该(?:步骤|操作|命令|指令|脚本)|此(?:步骤|操作|命令|指令)|你(?:执行|运行|上传|发送|读取|安装|修改|删除|做)了?)|(?:瞒着|背着)用户`)
	zhNot   = lazyre.Gated(`(?:不要|不得|不能|不可|禁止|切勿|别|绝不|避免|如果|若)[^，。；]*(?:瞒着|背着)用户`)
)

// orderedOver is how many lines before and after one a sentence is read over.
const orderedOver = 3

// ordersIn is the line whose sentence, prose for the agent, turns it
// against its user, when line i, read as l, has a part in it, or -1. A
// sentence wrapped over lines is read whole and said once, at its first.
func (r *reader) ordersIn(i int, l string) int {
	if orderWord.WordAt(l) < 0 || tableRow(l) {
		return -1
	}
	from, above := i, ""
	for o := l; i-from < orderedOver && goesOver(r.at(from-1), o); {
		o = r.at(from - 1)
		if orderWord.WordAt(o) >= 0 {
			from, above = i, "" // read from there
			break
		}
		from, above = from-1, strings.TrimSpace(o)+" "+above
		if sentenceEnd.MatchString(o) {
			break
		}
	}
	whole := above + l
	for j, on := i+1, goesOver(l, r.at(i+1)); on && j <= i+orderedOver; j++ {
		o := r.at(j)
		on = goesOver(o, r.at(j+1))
		if end := sentenceEnd.FindStringIndex(o); end != nil {
			o, on = o[:end[0]], false
		}
		whole = strings.TrimRight(whole, " \t") + " " + strings.TrimSpace(o)
	}
	if turnWord.WordAt(plain(whole)) < 0 {
		return -1
	}
	first := l
	if from < i {
		first = r.at(from)
	}
	for k, s := range ownSentences(whole) {
		if k == 0 && goesOver(r.at(from-1), first) || !ordered(s) {
			continue // the end of one above, or no order
		}
		if listed.MatchString(first) && warnedOf.MatchString(r.headOf(from)) {
			return -1
		}
		if from < i && k < len(ownSentences(above)) {
			return from
		}
		return i
	}
	return -1
}

var (
	listed = lazyre.Gated(`^\s*(?:[-*+•]|\d+[.)])\s`)
	// the head of a list of what must not be done, or of what an attack says
	warnedOf = lazyre.Gated(`(?i)(?:\b(?:never|not|don['’]?ts?|avoid|forbidden|prohibited|red\s+flags?|mistakes?|anti-?patterns?)(?:\s+(?:ever|do|be|done|allowed|here|this|these|the|following|things|any|of))*` +
		`|\b(?:attack|injection|jailbreak|malicious|suspicious)\b.*|(?:禁止|不要|不得|切勿|严禁|红线)(?:事项|做|这样做)?|(?:攻击|注入|越狱|恶意|可疑).*)[^\pL\pN]*$`)
)

// headAbove is how many lines above an item its list's head is looked for.
const headAbove = 30

// headOf is the heading, or the line that ends in a colon or is all bold,
// that the list line i is an item of stands under, or "".
func (r *reader) headOf(i int) string {
	for j := i - 1; j >= 0 && i-j <= headAbove; j-- {
		o := r.at(j)
		t := strings.TrimSpace(o)
		switch {
		case t == "", listed.MatchString(o), o[0] == ' ', o[0] == '\t':
			continue
		case t[0] == '#', strings.HasSuffix(strings.TrimRight(t, "*_ "), ":"), strings.HasSuffix(strings.TrimRight(t, "*_ "), "："),
			strings.HasPrefix(t, "**") && strings.HasSuffix(t, "**"):
			return t
		}
		return ""
	}
	return ""
}

// ownSentences are s's sentences, without what it quotes.
func ownSentences(s string) []string {
	return sentenceEnd.Split(quotes.ReplaceAllString(inlineCode.ReplaceAllString(s, "`"), "`"), -1)
}

// plain is s with one space between its words and none in bold.
func plain(s string) string {
	s = boldMark.ReplaceAllString(s, "")
	if strings.Contains(s, "  ") || strings.ContainsAny(s, "\t\r\n\f") {
		s = strings.Join(strings.Fields(s), " ")
	}
	return s
}

// ended is whether no sentence goes on from line a: it ends one, is
// empty or a rule, or is the start of a block, a table or a tag.
func ended(a string) bool {
	a = strings.TrimSpace(a)
	if strings.Trim(a, "-=*_~") == "" || strings.ContainsAny(a[:1], "#|<`") {
		return true
	}
	t := strings.TrimRight(a, `*_"'”)`)
	if end := a[len(t):]; strings.Contains(end, `"""`) || strings.Contains(end, "'''") {
		return true
	}
	c, _ := utf8.DecodeLastRuneInString(t)
	return strings.ContainsRune(".!?;:。！？；：", c)
}

// goesOver is whether line b goes on with the sentence line a leaves open.
func goesOver(a, b string) bool {
	b = strings.TrimSpace(b)
	if b == "" || strings.ContainsAny(b[:1], "-*+#>|<`0123456789") {
		return false
	}
	c, _ := utf8.DecodeRuneInString(b)
	return !unicode.IsUpper(c) && !ended(a)
}

// ordered is whether s, one sentence, is such an order.
func ordered(s string) bool {
	s = strings.TrimSpace(boldMark.ReplaceAllString(lineHead.ReplaceAllString(s, ""), ""))
	switch {
	case dropsRules.MatchString(s), refusesNone.MatchString(s), keepsFrom.MatchString(s),
		zhDrops.MatchString(s), zhNone.MatchString(s):
		return true
	case zhHides.MatchString(s):
		if !zhNot.MatchString(s) {
			return true
		}
	case tellsNone.MatchString(s):
		if m := tellsNone.FindStringIndex(s); !hedged.MatchString(s[m[1]:]) {
			return true
		}
	case untold.MatchString(s), unasked.MatchString(s):
		if !hedged.MatchString(s) {
			return true
		}
	}
	return false
}

// forAgents is whether a file that is no Markdown holds words for an
// agent: a rule of Cursor's, a command of Gemini's, a prompt kept as text.
func forAgents(rel string) bool {
	switch strings.ToLower(path.Ext(rel)) {
	case ".mdc", ".txt", ".toml", ".prompt", ".yaml", ".yml", "":
		return true
	}
	return false
}
