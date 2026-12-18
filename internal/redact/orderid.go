package redact

import (
	"strings"
	"unicode/utf8"
)

// A bank card's number and a Chinese ID card's have forms an order's or a
// trace's id can have too: 16 to 19 digits that pass Luhn's check, 18
// digits with a date and a check digit in them. Under order_id, traceId or
// 订单号 every one went to the vendor as {{BANK_CARD_…}} or {{ID_CARD_…}},
// and an agent can't look up an order or a trace it can't read (#10679,
// eiyuuzaki2333 on X). So such a number is kept as written only where its
// context names it an order's, a trace's or a like record's id:
//
//   - as a field's value (JSON, k=v, YAML, ：, an XML element), when the
//     field's name has one of orderWords (order_id, traceId, x-request-id,
//     <orderNo>) or orderMarks (订单号, 流水号), or is id, no or number with
//     such a word before it (order id: …);
//   - in a path, when the piece before it is one (/orders/…/items);
//   - in prose, when such a word is right before it (order 6200…,
//     trace-id 6200…, 订单号是 6200…).
//
// It is never kept by the name alone: a name that also says card, bank,
// account or an ID's word (order_card_no, 身份证号, payer_account) keeps it
// masked, as does a bare id, no or number. Secrets are other rules', and
// none of this touches them.

// orderWords are the words of a name that say its value is a record's id.
var orderWords = []string{"order", "orders", "trace", "traces", "span", "request", "req", "requests", "txn", "transaction", "transactions",
	"invoice", "invoices", "ticket", "tickets", "sku", "tracking", "waybill", "shipment", "parcel", "refund", "bill", "receipt", "trade", "serial", "batch", "trx"}

// orderMarks, in a name in Chinese, say the same.
var orderMarks = []string{"订单", "单号", "流水号", "工单", "交易号", "账单号", "批次号", "批号", "退款号", "订單", "單號", "流水號"}

// cardWords, in a name, say its value is a card's or an ID's after all.
var cardWords = []string{"card", "cards", "bank", "account", "acct", "pan", "iban", "idcard", "identity", "passport", "citizen", "ssn", "cert", "certificate", "license", "licence"}

// cardMarks are cardWords in Chinese.
var cardMarks = []string{"卡", "银行", "銀行", "账户", "帳戶", "账号", "帳號", "身份", "证件", "證件", "护照", "護照"}

// orderIDAt says the ID_CARD or BANK_CARD rule's s[a:b] is the number of
// a card or an ID, not a record's id of the same form.
func orderIDAt(s string, a, b int) bool {
	if name, prev, ok := fieldName(s, a); ok {
		if cardName(name) || prev != "" && cardName(prev) {
			return true
		}
		if orderName(name) {
			return false
		}
		return !(bareID(name) && prev != "" && orderName(prev))
	}
	if seg, ok := pathSegment(s, a); ok {
		return !orderName(seg) || cardName(seg)
	}
	return !orderWordBefore(s, a)
}

func orderName(name string) bool { return nameHas(name, orderWords, orderMarks) }

func cardName(name string) bool { return nameHas(name, cardWords, cardMarks) }

// bareID is a name that says only that its value is some id.
func bareID(name string) bool {
	switch strings.ToLower(name) {
	case "id", "no", "no.", "number", "num", "#", "号", "編號", "编号":
		return true
	}
	return false
}

func nameHas(name string, words, marks []string) bool {
	for _, w := range nameWords(name) {
		for _, o := range words {
			if w == o {
				return true
			}
		}
	}
	for _, m := range marks {
		if strings.Contains(name, m) {
			return true
		}
	}
	return false
}

// orderWordBefore says a word of orderWords, or one of orderMarks, is
// right before s[a] in prose, as a whole word, an id, no., # or 号 between
// them allowed: order 6200…, order no. 6200…, trace-id 6200…, 订单号是 6200….
// A card's word between (order card 6200…) is no order's.
func orderWordBefore(s string, a int) bool {
	before := strings.ToLower(strings.TrimRight(s[max(0, a-40):a], " \t(\"'“「_-:#"))
	for _, c := range []string{"是", "为", "為"} {
		before = strings.TrimRight(strings.TrimSuffix(before, c), " \t")
	}
	for _, c := range []string{"id", "no.", "no", "number", "#"} {
		if t, ok := strings.CutSuffix(before, c); ok && !endsInWord(t) {
			before = strings.TrimRight(t, " \t_-#")
			break
		}
	}
	for _, m := range orderMarks {
		if strings.HasSuffix(before, m) {
			return true
		}
	}
	for _, w := range orderWords {
		if t, ok := strings.CutSuffix(before, w); ok && !endsInWord(t) {
			return true
		}
	}
	return false
}

// endsInWord says s ends in a letter, a digit or _, so a word cut from
// its end was only part of one: "recorder" has no order.
func endsInWord(s string) bool {
	r, _ := utf8.DecodeLastRuneInString(s)
	return s != "" && (r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_')
}
