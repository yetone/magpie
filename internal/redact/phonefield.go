package redact

import (
	"slices"
	"strings"
	"unicode/utf8"
)

// A field takes a phone's number under more names than a phone's: people sign
// in with it (username, account, 账号), and it is their WeChat and Alipay name
// (微信: 138…), what a parcel is sent to (收件人), what a person is listed by
// (张三：138…, 王经理：…), and what a field for any text holds (content, 备注).
// All of these went to the vendor as written, as an id of the same form does.
//
// A name that ends in id, no, count, 号 after an order, or in any word not here
// keeps its number as before: eleven digits under it are an id or a counter.

// fieldPersons are what the name of such a field ends in.
var fieldPersons = []string{"username", "user", "login", "loginname", "account", "acct", "nickname", "nick",
	"wechat", "weixin", "wx", "wxid", "alipay", "receiver", "recipient", "consignee", "addressee", "sender", "shipper", "caller", "callee",
	"customer", "owner", "buyer", "seller", "payer", "payee", "guest", "patient", "passenger", "driver", "courier", "to", "from",
	"text", "content", "message", "msg", "note", "notes", "remark", "remarks", "comment", "query", "q", "keyword", "keywords", "search", "input", "answer", "reply"}

// namedPersons are what stands before name, and before id, in the name of a
// person's field: customer_name, wechatId. A file_name and a user_id are none.
var (
	namedPersons = []string{"user", "login", "account", "nick", "real", "full", "display", "customer", "receiver", "recipient", "consignee", "sender", "buyer", "owner", "wechat", "weixin", "wx"}
	knownByPhone = []string{"wechat", "weixin", "wx", "alipay", "login"}
)

// personEnds are what the name of such a field ends in, in Chinese.
var personEnds = []string{"微信", "微信号", "微信號", "微信id", "微信ID", "支付宝", "支付寶", "账号", "帐号", "賬號", "帳號", "账户", "賬戶", "帐户", "同号", "同號",
	"用户", "用戶", "用户名", "用戶名", "登录名", "登入名", "昵称", "暱稱", "姓名", "名字", "收件人", "收货人", "收貨人", "寄件人", "发件人", "發件人", "接收人", "收款人", "付款人",
	"客户", "客戶", "顾客", "客服", "本人", "负责人", "負責人", "买家", "卖家", "号码", "號碼", "备注", "備註", "内容", "內容", "留言",
	"经理", "經理", "师傅", "師傅", "老师", "老師", "先生", "女士", "小姐", "医生", "律师", "主任", "老板", "店长", "司机", "房东", "中介", "快递", "快递员", "物业", "前台", "家长",
	"爸", "妈", "媽", "老婆", "老公"}

// personField says the field called name, whose value is at s[a], can hold a
// person's phone for what it is called, or for what the object it is in says.
func personField(s string, a int, name string) bool {
	if hasCJK(name) {
		return !strings.ContainsAny(name, "单單编編序批") && slices.ContainsFunc(personEnds, func(w string) bool { return strings.HasSuffix(name, w) }) ||
			chineseName(name)
	}
	words := nameWords(name)
	if len(words) == 0 {
		return false
	}
	last, before := words[len(words)-1], ""
	if len(words) > 1 {
		before = words[len(words)-2]
	}
	switch last {
	case "name":
		return before == "" || slices.Contains(namedPersons, before)
	case "id":
		return slices.Contains(knownByPhone, before)
	case "value", "val", "v":
		return before == "" && phoneBeside(s, a)
	}
	return slices.Contains(fieldPersons, last) || len(words) == 1 && slices.Contains(sayNothing, last) ||
		a > 0 && s[a-1] == '"' && slices.Contains(toolTexts, strings.Join(words, ""))
}

// sayNothing are names a value of any sort stands after, as a log's line has
// them: INFO: 13834465645.
var sayNothing = []string{"info", "warn", "warning", "error", "debug", "fatal", "notice", "stdout", "stderr", "body"}

// toolTexts are the arguments and results of agents' tools that are a text of
// any sort, so one that is a phone alone is a phone: an edit's old and new
// text, a search's pattern, what an MCP server's tool answers.
var toolTexts = []string{"oldstring", "newstring", "oldstr", "newstr", "oldtext", "newtext", "filetext", "insertline", "replacement", "contents",
	"pattern", "regex", "command", "cmd", "prompt", "description", "summary", "question", "title", "label", "line", "output", "result"}

// phoneBeside says a phone's word is just before the value at s[a], in its
// own object or as that object's name: {"name":"phone","value":"…"},
// {"mobile":{"value":"…"}}.
func phoneBeside(s string, a int) bool {
	from := max(0, a-120)
	for from < a && !utf8.RuneStart(s[from]) {
		from++
	}
	near := s[from:a]
	if i := strings.LastIndexAny(near, "}]"); i >= 0 {
		near = near[i:]
	}
	for i := len(near); i > 0; {
		j := nameStart(near, i)
		if j < i && phoneName(near[j:i]) {
			return true
		}
		if j == i {
			_, n := utf8.DecodeLastRuneInString(near[:i])
			j = i - n
		}
		i = j
	}
	return false
}

// noNameEnds are what a word that starts as a surname does ends in when it is
// no one's name: 金额, 余额, 单价, 高度, 时间, 成本.
const noNameEnds = "额額数數量度号號价價值费費差率比间間长長小本入出均计計次点點位码碼序期址径徑目型级級据據"

// chineseName says name is a person's in Chinese, as a list of contacts has
// it: 张三, 欧阳娜娜, 小王, 王总.
func chineseName(name string) bool {
	runes := []rune(name)
	if len(runes) < 2 || len(runes) > 4 || strings.ContainsRune(noNameEnds, runes[len(runes)-1]) {
		return false
	}
	for _, r := range runes {
		if r < 0x4e00 || r > 0x9fff {
			return false
		}
	}
	if len(runes) == 2 && strings.ContainsRune("小老阿", runes[0]) {
		return zhSets().surname[runes[1]]
	}
	if len(runes) == 2 && strings.ContainsRune("总總哥姐工", runes[1]) {
		return zhSets().surname[runes[0]]
	}
	surname := 0
	if slices.ContainsFunc(zhCompound, func(w string) bool { return strings.HasPrefix(name, w) }) {
		surname = 2
	} else if zhSets().surname[runes[0]] {
		surname = 1
	}
	return surname > 0 && len(runes) > surname && len(runes) <= surname+2 && !zhWordShaped(name)
}
