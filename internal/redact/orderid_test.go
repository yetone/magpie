package redact

import (
	"strings"
	"testing"
)

// An order's or a trace's id with a bank card's form (Luhn-valid) or a
// Chinese ID card's (a date and a check digit) went as {{BANK_CARD_…}} or
// {{ID_CARD_…}}, so an agent couldn't look the order up (#10679,
// eiyuuzaki2333 on X). Where the context names it a record's id it goes
// as written; under a card's or an ID's name, or with no such name, it is
// masked still; and a secret under order_id is a secret.
func TestOrderIDKept(t *testing.T) {
	t.Cleanup(Forget)
	o := Options{Secrets: true, Personal: true}
	const card, id = "6200002019121905", "202612199001011237"
	for _, in := range []string{
		`{"order_id":"` + card + `"}`,
		`{"orderId": ` + card + `}`,
		"order_id=" + card + "&page=2",
		"订单号：" + card,
		"订单号是 " + card + "，已发货",
		`{"orderId":"` + id + `"}`,
		`{"traceId":"` + id + `"}`,
		"X-Request-Id: " + id,
		"<orderNo>" + id + "</orderNo>",
		"order " + id + " failed",
		"order no. " + card + " shipped",
		"trace-id " + id,
		"GET /api/orders/" + card + "/items",
		`{"trade_no": "` + card + `", "out_trade_no": "` + id + `"}`,
		"流水号 " + card,
		"order id: " + card,
		"WHERE order_id = " + id,
	} {
		Forget()
		if out, _ := Mask(in, o); out != in {
			t.Errorf("%q went as %q", in, out)
		}
	}

	for _, c := range []struct{ in, kind string }{
		{`{"card_no":"` + card + `"}`, "BANK_CARD"},
		{`{"order_card_number":"` + card + `"}`, "BANK_CARD"},
		{`{"bank_account":"` + card + `"}`, "BANK_CARD"},
		{"银行卡号：" + card, "BANK_CARD"},
		{"pay with card " + card, "BANK_CARD"},
		{card, "BANK_CARD"},
		{`{"id":"` + card + `"}`, "BANK_CARD"},
		{"GET /api/cards/" + card, "BANK_CARD"},
		{"身份证号：" + id, "ID_CARD"},
		{`{"order_idcard":"` + id + `"}`, "ID_CARD"},
		{`{"payer":{"id_number":"` + id + `"}}`, "ID_CARD"},
		{"recorder " + id, "ID_CARD"},
		{"id " + id, "ID_CARD"},
		{"我的身份证是 " + id, "ID_CARD"},
	} {
		Forget()
		out, _ := Mask(c.in, o)
		if strings.Contains(out, card) || strings.Contains(out, id) || !strings.Contains(out, "{{"+c.kind+"_") {
			t.Errorf("%q went as %q, want %s masked", c.in, out, c.kind)
		}
	}

	// a secret under an order's name is a secret's
	Forget()
	const key = "sk-proj-Xq7Rk2mXv9pLw4nBt8Zq81mWx4Lp0vN7cBHb7Yt2Kq9Wm4"
	if out, _ := Mask(`{"order_id":"`+key+`"}`, o); strings.Contains(out, key) {
		t.Errorf("a key under order_id went as %q", out)
	}
}
