package redact

import (
	"strings"

	"github.com/yetone/magpie/internal/lazyre"
)

// Phone numbers and ID numbers as people write them. The PHONE and ID_CARD
// rules know a Chinese mobile and an ID card with nothing between their
// digits; 139-2759-4631, +1 (628) 274-9031, 010-62794183 and
// 320506 19870423 4515 went to the vendor as written, unless the local model
// was there to find them.
//
// Digits in groups are also a date's, a version's, a table's and an order's,
// so a number is taken only
//   - after a phone's word or field, in the groups some country writes one in
//     (wordedPhone);
//   - after a + and a country's code, with as many digits as that country's
//     numbers have (internationalPhone);
//   - on its own, in the few forms hardly anything else has (plainPhone);
//   - as an ID whose own check digits are right.
//
// 400 and 800 numbers are a company's, and 555 ones nobody's: both are left.

// telWord is a phone's word, or the end of a field's name that has one.
const telWord = `(?i:(?:\b|[^i])phones?|(?:\b|_)(?:tel|telephone|t[eé]l[eé]fon[eo]?|t[eé]l[eé]phone|cell|cellphone|celular|cellulare|mobile?|m[oó]vil|handy|fax|whatsapp|msisdn))` +
	`(?:[ _-]?(?i:numbers?|num|nummer|no|nr)\b|_(?:home|work|office|\d)\b|\b)` +
	`|[a-z](?:Tel|Cell|Mobile|Fax)(?:Number|Num|No)?\b` +
	`|手机|手機|电话|電話|座机|座機|固话|市话|市話|传真|傳真|联系方式|聯絡|联络|携帯|전화|휴대폰|핸드폰|연락처|(?i:телефон|(?:^|[^а-яё])тел[.:])`

// telLabel is a phone's word at the end of a text, with what stands between it
// and its number: a colon, quotes, a few words (is, 号码是, (home)), one = | or
// >. Not a comma or a bracket of JSON's: what is after those is another
// field's.
var telLabel = lazyre.New(`(?:` + telWord + `)[^0-9\r\n+,;，；。{}\[\]|=<>&?]{0,16}?(?:[=|>]{1,2}[ \t"'\\]{0,6})?$`)

var phoneFormRules = []rule{
	// no marker: the words are many, and a number in a phone's groups is
	// rarer than they are in code
	{kind: "PHONE", cat: catPersonal, at: wholeNumber, fix: wordedPhone, spots: runsOf(inDial, 7, dialable(7)), re: lazyre.New(`\(?\d(?:[ .()-]{0,2}\d){6,14}`)},
	{kind: "PHONE", cat: catPersonal, markers: []string{"+"}, at: wholeNumber, fix: internationalPhone,
		spots: runsOf(inDial, len("+4512345678"), plusDigit), re: lazyre.New(`\+[1-9](?:[ .()-]{0,2}\d){9,14}`)},
	{kind: "PHONE", cat: catPersonal, markers: []string{"-"}, ok: plainPhone, at: dashedPhoneAt,
		spots: runsOf(inDial, len("021-6279418"), dashedDigits(10)),
		re: lazyre.New(`1[3-9]\d-\d{4}-\d{4}` + // a Chinese mobile
			`|(?:1-)?[2-9]\d{2}-[2-9]\d{2}-\d{4}|\([2-9]\d{2}\)[ -]?[2-9]\d{2}-\d{4}` + // North America
			`|0[1-9]\d{1,2}-[2-9]\d{6,7}(?:-\d{1,5})?` + // a Chinese landline, its extension
			`|0[1-9]-\d{4}-\d{4}|0[1-9]\d-\d{3,4}-\d{4}|0[1-9]\d{2}-\d{2,4}-\d{4}` + // Japan, Korea, a landline in groups
			`|09\d{2}-\d{3}-\d{3}`)}, // Taiwan
	{kind: "PHONE", cat: catPersonal, markers: []string{"(0"}, may: holds("(0"), ok: plainPhone, at: phoneFormAt,
		re: lazyre.New(`\(0[1-9]\d{1,2}\)[ -]?[2-9]\d{2,3}[ -]?\d{4}`)},
	{kind: "PHONE", cat: catPersonal, markers: []string{"（0"}, may: holds("（0"), ok: plainPhone, at: phoneFormAt,
		re: lazyre.New(`（0[1-9]\d{1,2}）[ -]?[2-9]\d{2,3}[ -]?\d{4}`)},

	{kind: "ID_CARD", cat: catPersonal, bound: alnum + "-", ok: spacedChineseID, at: orderIDAt, spots: runsOf(inSpacedID, len("320506 19870423 4515"), dialable(17)),
		re: lazyre.New(`[1-9]\d{5}[ -](?:19|20)\d{2}[ -]?(?:0[1-9]|1[0-2])(?:0[1-9]|[12]\d|3[01])[ -]\d{3}[\dXx]`)},
	// a Korean resident's number and a Brazilian's CPF
	{kind: "ID_CARD", cat: catPersonal, markers: []string{"-"}, bound: alnum + "-", ok: foreignID, at: orderIDAt, spots: runsOf(inDial, len("870423-1234567"), dashedDigits(11)),
		re: lazyre.New(`\d{2}(?:0[1-9]|1[0-2])(?:0[1-9]|[12]\d|3[01])-[1-8]\d{6}|\d{3}\.\d{3}\.\d{3}-\d{2}`)},
}

func onlyDigits(v string) string {
	return strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, v)
}

func holds(part string) func(string) bool {
	return func(s string) bool { return strings.Contains(s, part) }
}

// dialable says v has n digits or more.
func dialable(n int) func(string) bool {
	return func(v string) bool { return countDigits(v) >= n }
}

// dashedDigits says v has n digits or more, and a - that isn't its first
// character.
func dashedDigits(n int) func(string) bool {
	return func(v string) bool { return strings.LastIndexByte(v, '-') > 0 && countDigits(v) >= n }
}

// plusDigit says v has a + with a digit right after it, and a phone's digits.
func plusDigit(v string) bool {
	i := strings.IndexByte(v, '+')
	return i >= 0 && countDigits(v[i:]) >= 10
}

// telGroups are the groups of digits in a number of 15 at most: how long each
// is, a digit each (3-4-4 is 344), and where it ends.
type telGroups struct {
	sizes [15]byte
	ends  [15]int
	n     int
}

func telGroupsOf(v string) (g telGroups) {
	n := 0
	for i := 0; i <= len(v); i++ {
		if i < len(v) && v[i] >= '0' && v[i] <= '9' {
			n++
			continue
		}
		if n > 0 {
			g.sizes[g.n], g.ends[g.n] = byte('0'+n), i // 10 and more: a character no shape has
			g.n++
			n = 0
		}
	}
	return g
}

// telShapes are the groups phone numbers are written in, with the area's code
// first: 628-274-9031, 139 2759 4631, 010 62794183, 07911 839204,
// 06 12 34 56 78. Those of telColon are also what a table or a screen's size
// has, and are a phone's only right after a : or =.
const (
	telShapes = " 334 1334 13322 344 433 434 444 424 244 245 254 234 3322 3222 22222 37 38 46 47 48 56 "
	telColon  = " 333 55 44 34 "
)

// wordedPhone takes the number s[a:b] after a phone's word, without the
// groups after it that are none of it: 电话 139 2759 4631 2027 年.
func wordedPhone(s string, a, b int) (int, int, bool) {
	g := telGroupsOf(s[a:b])
	for n := g.n; n > 0; n-- {
		v, sizes := s[a:a+g.ends[n-1]], string(g.sizes[:n])
		if !telShape(s, a, v, sizes) {
			continue
		}
		b = a + len(v)
		return a, b, telLabelBefore(s, a) && !sampleNumber(onlyDigits(v)) && !idWordBefore(s, a, false) && !orderWordBefore(s, a) && !amountOrCount(s, a, b)
	}
	return a, b, false
}

func telLabelBefore(s string, a int) bool {
	return telLabel.MatchString(s[max(0, a-80):a])
}

// telShape says v, at s[a], is in the groups of a phone number, or is as many
// digits together as one has.
func telShape(s string, a int, v, sizes string) bool {
	digits := countDigits(v)
	if digits < 9 && !(afterColon(s, a) && landlineWord(s, a)) {
		return false
	}
	if len(sizes) == 1 {
		switch digits {
		case 7, 8:
			return !dateDigits(v)
		case 9, 10:
			return v[0] != '1' // a Unix time
		}
		return digits == 11 || digits == 12
	}
	if len(sizes) == 2 && strings.IndexByte(v, '.') >= 0 {
		return false // 139.27594631
	}
	shape := " " + sizes + " "
	if !strings.Contains(telShapes, shape) && !(strings.Contains(telColon, shape) && afterColon(s, a)) {
		return false
	}
	first := strings.TrimPrefix(v, "(")
	switch {
	case sizes[0] == '4' && (first[:2] == "19" || first[:2] == "20"):
		return false // a year's
	case sizes == "22222" || len(sizes) == 2 && sizes != "37" && sizes != "44" && sizes != "55" && sizes != "34":
		return first[0] == '0'
	}
	return true
}

// afterColon says what is at s[a] is right after a : or =.
func afterColon(s string, a int) bool {
	before := strings.TrimRight(s[max(0, a-24):a], " \t\"'\\*`")
	return strings.HasSuffix(before, ":") || strings.HasSuffix(before, "：") || strings.HasSuffix(before, "=")
}

// landlineWord says a word before s[a] is a phone's, not a screen's or a
// table's (mobile: 3840 2160, cell: 1048576), for a number as short as a
// local one.
func landlineWord(s string, a int) bool {
	return cued(s, a, []string{"phone", "tel", "tél", "тел", "fax", "电话", "電話", "座机", "座機", "固话", "市话", "市話", "传真", "傳真", "전화"})
}

// dateDigits says d, eight digits, is a day: 20261011.
func dateDigits(d string) bool {
	return len(d) == 8 && (d[:2] == "19" || d[:2] == "20") && d[4:6] >= "01" && d[4:6] <= "12" && d[6:] >= "01" && d[6:] <= "31"
}

// sampleNumber says d is an example's number, nobody's: eight digits of it go
// up or down by one (1234567890), three digits or fewer make all of it up
// (000-0000-0000), or it is one of North America's 555 numbers.
func sampleNumber(d string) bool {
	up, down, seen := 1, 1, uint16(0)
	for i := range len(d) {
		seen |= 1 << (d[i] - '0')
		if i == 0 {
			continue
		}
		if up++; d[i] != d[i-1]+1 {
			up = 1
		}
		if down++; d[i]+1 != d[i-1] {
			down = 1
		}
		if up == 8 || down == 8 {
			return true
		}
	}
	kinds := 0
	for ; seen != 0; seen &= seen - 1 {
		kinds++
	}
	if len(d) == 11 && d[0] == '1' {
		d = d[1:]
	}
	return kinds <= 3 || len(d) == 7 && d[:3] == "555" || len(d) == 10 && d[0] != '0' && (d[:3] == "555" || d[3:6] == "555")
}

// northAmerican says d, ten digits, can be a person's number there: area and
// exchange start with 2 to 9 and are no service's (911), and the area is no
// free number's.
func northAmerican(d string) bool {
	return len(d) == 10 && d[0] >= '2' && d[3] >= '2' && d[1:3] != "11" && d[4:6] != "11" && !strings.Contains(" 400 500 600 700 800 900 833 844 855 866 877 888 200 300 ", " "+d[:3]+" ")
}

// plainPhone says v, in one of the forms a phone number has with no word
// before it, is one: not an example, a service's number or a day's.
func plainPhone(v string) bool {
	d := onlyDigits(v)
	if len(d) == 11 && v[0] == '1' && v[1] >= '3' {
		return true // 138-0013-8000, as 13800138000
	}
	if sampleNumber(d) {
		return false
	}
	if d[0] != '0' {
		return northAmerican(strings.TrimPrefix(d, "1"))
	}
	if area, rest, ok := strings.Cut(v, "-"); ok {
		rest, _, _ = strings.Cut(rest, "-")
		if dateDigits(rest) || len(area) == 2 && (rest[:2] == "19" || rest[:2] == "20") {
			return false // 010-20261011, 01-2026-1011
		}
	}
	return true
}

// wholeNumber says the number at s[a:b] is no piece of a longer word or
// number. One with its extension is whole: 628-274-9031x102.
func wholeNumber(s string, a, b int) bool {
	if a > 0 && alnumByte(s[a-1]) {
		return false
	}
	if b < len(s) && s[b]|0x20 == 'x' {
		end := b + 1
		for end < len(s) && s[end] >= '0' && s[end] <= '9' {
			end++
		}
		if n := end - b - 1; n == 0 || n > 6 {
			return false
		}
		b = end
	}
	return b == len(s) || !alnumByte(s[b])
}

// phoneFormAt says the number at s[a:b] is a whole one, and no record's id by
// its field or the word before it.
func phoneFormAt(s string, a, b int) bool {
	return wholeNumber(s, a, b) && !amountOrCount(s, a, b) && orderIDAt(s, a, b)
}

// dashedPhoneAt is phoneFormAt of a number with nothing but dashes in it,
// which a longer id can have too: 139-2759-4631-7.
func dashedPhoneAt(s string, a, b int) bool {
	return !(a > 0 && (s[a-1] == '-' && !startsApart(s, a-1) && !lineNumberEnds(s, a-1) || s[a-1] == '_')) && !(b < len(s) && (s[b] == '-' || s[b] == '_')) && phoneFormAt(s, a, b)
}

// countryDigits are how many digits the numbers of each country's code have
// after it, as code:least-most.
const countryDigits = " 1:10-10 7:10-10 20:9-10 27:9-9 30:10-10 31:9-9 32:8-9 33:9-9 34:9-9 36:8-9 39:9-10 40:9-9 41:9-9 43:10-12 44:10-10 45:8-8 46:7-9 47:8-8 48:9-9 49:10-11" +
	" 51:8-9 52:10-11 53:8-8 54:10-11 55:10-11 56:9-9 57:10-10 58:10-10 60:9-10 61:9-9 62:9-12 63:10-10 64:8-10 65:8-8 66:8-9" +
	" 81:9-10 82:8-10 84:9-10 86:10-11 90:10-10 91:10-10 92:10-10 93:9-9 94:9-9 95:8-10 98:10-10" +
	" 212:9-9 213:8-9 216:8-8 218:9-9 221:9-9 225:10-10 233:9-9 234:10-10 237:9-9 243:9-9 244:9-9 250:9-9 251:9-9 254:9-9 255:9-9 256:9-9 258:9-9 260:9-9 263:9-9" +
	" 351:9-9 352:8-9 353:9-9 354:7-7 355:9-9 356:8-8 357:8-8 358:9-10 359:8-9 370:8-8 371:8-8 372:7-8 373:8-8 374:8-8 375:9-9 380:9-9 381:8-9 382:8-8 385:8-9 386:8-8 387:8-8 389:8-8 420:9-9 421:9-9" +
	" 502:8-8 503:8-8 504:8-8 505:8-8 506:8-8 507:8-8 591:8-8 593:9-9 595:9-9 598:8-8 852:8-8 853:8-8 855:8-9 856:8-10 880:10-10 886:8-9" +
	" 960:7-7 961:7-8 962:9-9 963:9-9 964:10-10 965:8-8 966:9-9 967:9-9 968:8-8 970:9-9 971:8-9 972:8-9 973:8-8 974:8-8 975:8-8 976:8-8 977:8-10 992:9-9 993:8-8 994:9-9 995:9-9 996:9-9 998:9-9 "

// internationalPhone takes the number s[a:b] after a + as far as the digits
// its country's numbers have: +44 7911 839204, +44 (0)7911 839204,
// +1 (628) 274-9031. A + between two numbers is a sum's, and the line of a
// diff that adds 1792903687 has no country's digits.
func internationalPhone(s string, a, b int) (int, int, bool) {
	if a > 0 && (alnumByte(s[a-1]) || strings.IndexByte("/_.", s[a-1]) >= 0 || s[a-1] == '+' && !startsApart(s, a-1) ||
		s[a-1] == '=' && a-1-nameStart(s, a-1) < len("to")) {
		return a, b, false
	}
	v := strings.Replace(s[a:b], "(0)", "   ", 1)
	d := onlyDigits(v)
	least, most, code := 0, 0, ""
	for n := 1; n <= 3; n++ {
		if _, after, ok := strings.Cut(countryDigits, " "+d[:n]+":"); ok {
			lens, _, _ := strings.Cut(after, " ")
			lo, hi, _ := strings.Cut(lens, "-")
			least, most, code = telCount(lo), telCount(hi), d[:n]
			break
		}
	}
	if code == "" || !strings.HasPrefix(v[1:], code) {
		return a, b, false // +4.0767416621
	}
	n, end := 0, 0
	for i := range len(v) {
		if v[i] < '0' || v[i] > '9' {
			continue
		}
		// a number ends where a group does
		if n++; (i+1 == len(v) || v[i+1] < '0' || v[i+1] > '9') && n >= len(code)+least && n <= len(code)+most {
			end = i + 1
		}
	}
	if end == 0 {
		return a, b, false
	}
	v = v[:end]
	if strings.Trim(v, "+0123456789") == "." && !telLabelBefore(s, a) {
		return a, b, false // +1.6282749031 is a decimal, or a phone in whois
	}
	national := onlyDigits(v)[len(code):]
	if sampleNumber(national) || code == "1" && !northAmerican(national) || singleDigits(v) {
		return a, b, false
	}
	return a, a + end, !amountOrCount(s, a, a+end)
}

func telCount(v string) int {
	n := 0
	for i := range len(v) {
		n = n*10 + int(v[i]-'0')
	}
	return n
}

// singleDigits says v's groups are mostly single digits: +1 2 3 4 5 6 7 8.
func singleDigits(v string) bool {
	g := telGroupsOf(v)
	return strings.Count(string(g.sizes[:g.n]), "1") > 2
}

// spacedChineseID is chineseID of an ID written in groups.
func spacedChineseID(v string) bool {
	return chineseID(strings.NewReplacer(" ", "", "-", "").Replace(v))
}

// foreignID says a Korean resident's number or a CPF has the check digits
// its others give.
func foreignID(v string) bool {
	d := onlyDigits(v)
	sum := func(weights string) int {
		n := 0
		for i := range len(weights) {
			n += int(d[i]-'0') * int(weights[i]-'0')
		}
		return n
	}
	if len(d) == 13 {
		return int(d[12]-'0') == (11-sum("234567892345")%11)%10
	}
	if strings.Trim(d, d[:1]) == "" {
		return false // 000.000.000-00
	}
	check := func(weights string) int { return (sum(weights) * 10 % 11) % 10 }
	// 10 and 11 are the characters after 9
	return int(d[9]-'0') == check(":98765432") && int(d[10]-'0') == check(";:98765432")
}
