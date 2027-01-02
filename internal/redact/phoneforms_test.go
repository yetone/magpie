package redact

import (
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/lazyre"
)

var placeholderInText = lazyre.New(`\{\{[A-Z]+(?:_[A-Za-z0-9]+)*\}\}`)

// numberMasked fails for each number that doesn't go as one placeholder, all
// of it and nothing around it, in each form and in the form inside JSON.
func numberMasked(t *testing.T, numbers, forms []string) {
	t.Helper()
	for _, form := range forms {
		inJSON := `{"text":"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(form) + `"}`
		for _, f := range []string{form, inJSON} {
			for _, number := range numbers {
				Forget()
				out, _ := Mask(strings.ReplaceAll(f, "%", number), Options{Personal: true})
				if placeholderInText.ReplaceAllString(out, "%") != f {
					t.Errorf("not masked: %q in %q -> %q", number, f, out)
				}
			}
		}
	}
	Forget()
}

// numberAsWritten fails for each text a mask takes something from.
func numberAsWritten(t *testing.T, texts []string) {
	t.Helper()
	for _, text := range texts {
		Forget()
		if out, n := Mask(text, Options{Personal: true}); n != 0 || out != text {
			t.Errorf("masked: %q -> %q", text, out)
		}
	}
	Forget()
}

// A phone number as people write it, in groups, goes masked: with its word,
// with its country's code, or in a form of its own.
func TestPhoneInGroupsMasked(t *testing.T) {
	numberMasked(t, []string{"139-2759-4631"}, []string{
		"%", "联系 %", "手机：%", "手机 %", `{"note":"%"}`, `{"contact":"%"}`, "phone=%", "- %", "1. %", "(%)", "%/%", "<td>%</td>", "a,%,b", "我的电话是%，晚上打", "%。",
	})
	numberMasked(t, []string{"139 2759 4631"}, []string{
		"手机 %", "手机：%", "手机号是 %", "手机号码是%", "电话 % 2027 年", "联系方式：%", "聯絡 %", "mobile: %", `{"phone": "%"}`, `phone_number = "%"`, "| phone | % |", "<phone>%</phone>", "customerPhone: %",
		"cellphone %", "WhatsApp %", "Phone (home): %", "call my cell at %", "homeTel: %", "phone_home: %", "手机号码登记的一直都是这一个号码 %", "**Phone:** %", "My phone number is %.", "phone => '%'",
	})
	numberMasked(t, []string{"628-274-9031", "(628) 274-9031", "(628)274-9031", "1-628-274-9031"}, []string{
		"%", "call %", "Ring me at % after six", "phone: %", `{"text":"%"}`, "%, ext. 4", "%x4", "phone: %x10482", `{"order_phone":"%"}`, "fax %",
	})
	numberMasked(t, []string{"628.274.9031", "628 274 9031", "1 628 274 9031", "07911 839204", "0151 2739 4820", "0151 27394820", "06 27 48 39 15", "06.27.48.39.15", "010 62794183", "010 6279 4183", "03 3827 4915",
		"8 912 748 63 05", "11 98273-4915", "0466-38-4915", "(021)62794183", "(021) 6279 4183", "（021）62794183", "6282749031", "01062794183", "347 2739482"}, []string{
		"phone: %", "Tel. %", "tel=%", "电话：%", "전화 %", "携帯 %", "Telefon: %", "téléphone : %", "Teléfono %", "móvil: %", "тел. %", "Тел: %", "телефон: %", "fax %",
	})
	numberMasked(t, []string{"138-0013-8000", "158-1166-2739"}, []string{"%", "call %"})
	numberMasked(t, []string{"20261391", "20260027", "20261300", "20261311", "20261132", "20261100", "27261011"}, []string{"电话：%"})
	numberMasked(t, []string{"(021)62794183", "（021）62794183"}, []string{"%-801", "总机%转 801", "a,%,b"})
	numberMasked(t, []string{"62794183", "6283 9471", "6279-4183", "612 834 927", "98273 94820"}, []string{
		"电话：%", "tel: %", `{"phone":"%"}`, "phone=%",
	})
	numberMasked(t, []string{"010-62794183", "0755-86273915", "0755-8627391", "021-62794183-801", "010-6279-4183", "0755-8627-3915", "(021)62794183", "(0755) 8627 3915", "090-3827-4915", "03-3827-4915", "010-3827-4915", "011-382-4915", "0928-374-915"}, []string{
		"%", "座机 %", "总机%转 0", `{"v":"%"}`, "%；", "a, %, b",
	})
	numberMasked(t, []string{"+1 (628) 274-9031", "+1-628-274-9031", "+1 628.274.9031", "+16282749031", "+44 7911 839204", "+44 (0)7911 839204", "+447911839204", "+49 1512 7394820", "+33 6 12 34 56 79", "+81 90-3827-4915",
		"+82-10-3827-4915", "+852 6283 9471", "+85262839471", "+886 928 374 915", "+65 8273 9481", "+91 98273 94820", "+7 912 748-63-05", "+55 11 98273-4915", "+61 412 837 294", "+86 139 2759 4631", "+86 139-2759-4631",
		"+86 10 6279 4183", "+86-755-86273915", "+351 912 837 294"}, []string{
		"%", "call %", "WhatsApp: %", `{"p":"%"}`, "% 2027", "(%)", "a,%,b", "+ %", "%.", "手机%",
	})
	numberMasked(t, []string{"+1.6282749031", "+44.7911839204"}, []string{"phone: %", "Registrant Phone: %", "Registrant Phone: %\nRegistrant Email: redacted"})
	numberMasked(t, []string{"0086-13927594631", "008613927594631", "0086 13927594631"}, []string{"%", "电话 %", `{"p":"%"}`})
}

// Numbers in groups that are nobody's phone.
func TestGroupsNoPhone(t *testing.T) {
	numberAsWritten(t, []string{
		// days, times, versions, addresses
		"2026-10-11 05:20:33", "phone 2026-10-11 05", "tel: 20261011", "电话 2026 1011 0530", "phone build 2026-10111213", "010-20261011", "01-2026-1011", "0300-20261011", "01-02-2026", "2026-1011-0530",
		"Chrome Mobile 120.0.6099.230", "mobile Safari/604.1", "tel 192.168.100.77", "phone: 192.168.100.77", "UTC+0800 1234567", "phone 139.27594631", "tel: 39.9042 116.4074",
		// tables, screens, lists, code
		"  139 2759 4631 total", "139 2759 4631", "628 274 9031", "mobile 1920 1080", "mobile: 3840 2160", "mobile 360 375 414", "cell 1 2 3 4 5 6 7 8 9", "cell: 1048576", `"mobile": 5242880,`, "phone 5242880", "phones 65535 65536",
		"phone: 6279 418392", "phone: 16 27 48 39 15", "tel: 139.2759463", "iPhone 13 128 256 5120", "iPhone 628 274 9031", "telemetry: 628 274 9031", "hotel 628 274 9031", "отел: 628 274 9031", "cancel 628 274 9031", "phone_id: 6282749031", "phone_count: 6282749031", `"phone": "", "qty": "628 274 9031"`, "phone {628 274 9031}",
		"cell order 6282749031", "电话费：62794183 元", "共 628-274-9031 元", "mobile order no: 628 274 9031", "phone: 628 274 9031k", "phone: k628 274 9031", "phone: 628 274 9031x", "phone: 628 274 9031x1048276", "phone: 628 274 9031x104k", "phone id 628 274 9031", "tel: 1792903687", "tel: 1792903687123", "phone: 6282749031274",
		"x+447911839204", "a=+447911839204", "x++447911839204", "/+447911839204", "+4.0767416621", "+1.6282749031", "a +1.6282749031*l", "+44.7911839204", "+1792903687", "+1792903687123", "+20261011053000", "+1 2 3 4 5 6 7 8 9 10 11", "+44 7 9 1 1 8 3 9 2 0 4", "+999 6282749031", "+210 628274903", "+1 128 274 9031", "+1 628 174 9031",
		"+447911839", "+4479118392041234", "+44 79118392", "+447911839204k", "phone: +4.0767416621",
		"+16282749031 ms", "+16282749031%",
		// ids and parts of longer ones
		"order 139-2759-4631", "订单号 139-2759-4631", `{"order_no":"628-274-9031"}`, `{"trace_id":"010-62794183"}`, "139-2759-4631-7", "a-139-2759-4631", "v139-2759-4631", "139-2759-46312", "x_628-274-9031", "628-274-9031_x",
		"129-2759-4631", "0001-1234567", "0755-1627391", "0755-862739", "(021) 1279 4183", "(0755) 8627 39151", "（021）627941834", "k(021)62794183", "00-3827-4915", "139-2759-463",
		// services, examples
		"400-820-7391", "800-274-9031", "888-274-9031", "911-274-9031", "628-911-9031", "628-174-9031", "555-274-9031", "628-555-0132", "+1 628 555 0132", "+1 555 274 9031", "phone: 628 555 0132", "phone: 123-456-7890", "phone: 1234567890", "phone: 555-2749", "1-628-555-0132", "phone: 1 628 555 0132", "234-567-8901", "phone: 9876543210", "+1 234 567 8901",
		"000-0000-0000", "010-1234-5678", "phone: 000 000 0000", "phone: 0000000000", "628-274-9031 ms",
	})
}

// An ID number in groups goes masked when its check digit is right.
func TestIDInGroupsMasked(t *testing.T) {
	numberMasked(t, []string{"320506 19870423 4515", "320506-19870423-4515", "320506 1987 0423 4515", "320506-1987-0423-4515", "110105 19491231 002X", "110105 19491231 002x"}, []string{
		"%", "身份证 %", `{"id_card":"%"}`, "身份证号：%。", "a,%,b", "身份证号: % 2027",
	})
	numberMasked(t, []string{"870423-1038275", "529.982.247-25", "111.444.777-35", "100.000.108-39"}, []string{"%", "주민등록번호 %", "CPF: %", `{"id":"%"}`, "%."})
	numberAsWritten(t, []string{
		"320506 19870423 4516", "320506-19871323-4515", "320506 19870432 4515", "order 320506-19870423-4515", "1320506 19870423 4515", "7-320506-19870423-4515",
		"870423-1038276", "871323-1038275", "870423-9038275", "trace 870423-1038275", "529.982.247-26", "529.982.247-33", "000.000.000-00", "111.111.111-11", "1.529.982.247-25", "529.982.247-25-1", "529.982.247-25.1",
	})
}
