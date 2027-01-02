package redact

import (
	"strings"
	"testing"
)

func personIn(s string) (out []string) {
	Forget() // a value masked once is masked after any label
	for _, p := range Places(s, Options{Personal: true, Kinds: map[string]bool{"userhost": true}}) {
		out = append(out, p.Hit.Kind+" "+s[p.Start:p.End])
	}
	return out
}

// A person's or a computer's value is masked after its label in bold or in
// italics as after the label alone, in a list and in a quote too. **SSN:**
// 536221847 went to the vendor as written.
func TestBoldPersonal(t *testing.T) {
	for _, c := range []struct{ labels, kind, value string }{
		{"SSN|Social Security Number|social security no.", "SSN", "536221847"},
		{"SSN", "SSN", "536 22 1847"},
		{"Passport|Passport No.|Passport number|护照|护照号|护照号码|護照號碼|パスポート番号", "PASSPORT", "E12345678"},
		{"Date of Birth|Birthday|DOB|birth_date|生日|出生日期|誕生日", "BIRTHDAY", "1987-03-14"},
		{"Date of birth", "BIRTHDAY", "March 14, 1987"},
		{"出生日期", "BIRTHDAY", "1987年3月14日"},
		{"Serial Number|Serial|S/N|序列号|シリアル番号", "SERIAL", "C02XG2JHJGH5"},
		{"Hostname|Host name|Computer name|主机名", "HOSTNAME", "rina-mbp.local"},
		{"Username|User|Login|用户名|ユーザー名", "USERNAME", "rinakato"},
	} {
		for _, label := range strings.Split(c.labels, "|") {
			for _, form := range []string{
				"**L:** V", "**L**: V", "__L:__ V", "*L*: V", "_L_: V", "***L***: V", "**L：** V", "**L**：V", "**L** : V",
				"- **L:** V", "* **L:** V", "1. **L**: V", "> **L:** V", "> - **L:** V", "  - *L*: V",
				"**L:** **V**", "**L**: *V*", "L: **V**", "**L: V**", "- **L**: \"V\"",
				"Here it is:\n\n- **Name:** see below\n- **L:** V\n- **Notes:** *none*\n",
				"- **Name:** see below\r- **L:** V\r- **Notes:** *none*\r",
			} {
				in := strings.NewReplacer("L", label, "V", c.value).Replace(form)
				if got := personIn(in); len(got) != 1 || got[0] != c.kind+" "+c.value {
					t.Errorf("%q: found %q, want %s", in, got, c.kind)
				}
			}
		}
	}
	// the marks stay where they are
	in := "- **Passport:** E12345678\n- **DOB**: *1987-03-14*\n"
	out, n := Mask(in, Options{Personal: true})
	if got := placeholderRe.ReplaceAllString(out, "X"); n != 2 || got != "- **Passport:** X\n- **DOB**: *X*\n" {
		t.Errorf("%d masked: %q", n, out)
	}
	if back := Restore(out, false); back != in {
		t.Errorf("restored %q", back)
	}
}

func TestBoldPersonalLeft(t *testing.T) {
	for _, in := range []string{
		"**Username:** string", "- **user**: required", "- **username** (string): the account to use", "**Hostname:** the server to reach", "- **hostname**: string",
		"**Username:** `$USER`", "**User:** {{ user }}", "**user:** current_user", "**Serial:** 12", "**Serial port:** /dev/ttyUSB0", "**Passport:** required",
		"**Passport** strategies: LOCAL01", "**Born** in 1987", "**Birthday:** soon", "**Released:** 1991-05-06", "**Version:** 536221847", "**SSN:** 000221847",
		"**User:** what should I do next?", "**User:** done", "**Host:** rina-mbp", "Set **hostname**, then rina-mbp.local", "**Name:** rinakato",
		"**User:** 1200\n**Assistant:** noted", "**User:** thanks",
		"- **User access**", "variables of the _Machine_ and\n_User_ scopes.", "- **User Administrators**\n- **Group Administrators**", "To specify one, use the\n**User** parameter.", "  - **User** rinakato", "  **HostName** build-07.local",
	} {
		if got := personIn(in); len(got) != 0 {
			t.Errorf("%q: found %q", in, got)
		}
	}
	// each is asked for by its own category
	for _, in := range []string{"**Hostname:** rina-mbp.local", "**Username:** rinakato"} {
		if out, n := Mask(in, Options{Secrets: true, Personal: true}); n != 0 {
			t.Errorf("%q went as %q", in, out)
		}
	}
	if out, n := Mask("**SSN:** 536221847", Options{Secrets: true}); n != 0 {
		t.Errorf("personal data is off: %q", out)
	}
}

// A page on one line isn't read over again, however many labels it has: lines
// are, each once.
func TestBoldPersonalLongLine(t *testing.T) {
	const one = "- **SSN:** 536221847 "
	on := Options{Personal: true}
	said := func(s string) []span {
		var words textWords
		words.read(s)
		return boldPersonal(s, &words, on)
	}
	if got := said(strings.Repeat(one+"\n", 200)); len(got) != 200 {
		t.Errorf("found %d in 200 lines", len(got))
	}
	if got := said(strings.Repeat(one, 200)); len(got) != 0 {
		t.Errorf("found %d in one long line", len(got))
	}
}
