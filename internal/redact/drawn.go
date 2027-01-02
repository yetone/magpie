package redact

import (
	"math/bits"
	"strings"

	"github.com/yetone/magpie/internal/lazyre"
)

// A key drawn from letters and digits has no digit now and then: one in
// thirty of twenty characters, one in sixteen of sixteen. Others have none
// ever: Gmail's app passwords and the codes QQ Mail and 163 give for SMTP are
// sixteen small letters. The rules for a named field ask a digit of its value,
// so that token = someVeryLongIdentifierName goes as written, and every one of
// those went to the vendor with it:
//
//	SMTP_PASS=kqzjwxvbnrtplhgd
//	Authorization: Bearer XqZkPwVbNrTjLhGdFsKm
//
// What tells the two apart is which letter follows which. In words, in names
// put together of words and in pinyin it is a few hundred of the pairs; in
// letters that were drawn it is any of them.

// letterPairs is how much likelier each pair of letters, the first by row and
// the second by column, is in drawn letters than in words, in half bits: k is
// as likely, a five bits less, u five more. Counted in web2 (the words BSD
// has), the names in Go's source and in magpie's, and pinyin put together by
// chance; a pair has the share of where it is commonest.
const letterPairs = "" +
	"khggjkglfmkfhffhmfgfijmkij" +
	"hnmoioopgnphppjppjlpjppplp" +
	"fmkmgmlfhphhknfmpikhimppkp" +
	"hlkiflmogpokmmilojhlhmmnmp" +
	"fkffhhjlfnmfhfjhkffgkjigjk" +
	"inmmihpphppjmninpkklkpppop" +
	"gjhifkjiijjhjiijjjhihpkjjg" +
	"fooofpppgppmkogopknlfpppip" +
	"fjfggjijpkkgiffikjffhilkkh" +
	"opppnpppfpppppppppnphppppp" +
	"hpnofpnpjpponojnpoklhppppp" +
	"fnmifmnofpognngmpnijhmnpgp" +
	"fknlgoppgppmlohhpokmkppplp" +
	"giggfkfifjjhiigjijgfjkkjjg" +
	"kkhgmihkjlkggfigkfghfjhkki" +
	"golmgooghpnimohkphjikpppmp" +
	"ppppppppfppppppppppphppppp" +
	"fljjflkmfpjkjkflpihhhlnpip" +
	"gmimfmnfgphjikhiolffhokpjp" +
	"flhkfklffpljjlfjpffihnknip" +
	"fkjjhlkkfllhiffjkhfhppmlli" +
	"inmngmppippolpmmpolooonppp" +
	"hpopippkipppojlppkkplppppp" +
	"lonomoppfpppopokponjhmpopp" +
	"hpmnloopippklmjjpmjlhpoppp" +
	"hpppippflpppppjppppphppppp"

// maxDrawn is the longest value drawnLetters judges.
const maxDrawn = 128

// drawnLetters says v's letters were drawn and are no words: twelve or more,
// whatever digits and signs are between them, with pairs no text has so many
// of. An alphabet's row (abcdefgh) and a few letters over and over (xxxx,
// asdfasdf) are none. Neither is what is longer than maxDrawn: a drawn key of that length
// has a digit, and a run of a megabyte isn't read again from each place in it
// that a key could start at.
func drawnLetters(v string) bool {
	if len(v) > maxDrawn {
		return false
	}
	letters, pairs, own, score, row := 0, 0, 0, 0, 0
	var seen uint32
	var had [26 * 26]bool
	last := -1
	for i := 0; i < len(v); i++ {
		c := int(v[i]|0x20) - 'a'
		if c < 0 || c >= 26 {
			if strings.IndexByte("0123456789-_+/=~!@#%^&*", v[i]) < 0 {
				return false // a text's or code's, no key's
			}
			last = -1
			continue
		}
		letters++
		seen |= 1 << c
		if last >= 0 {
			pairs++
			if at := last*26 + c; !had[at] {
				had[at] = true
				own++
			}
			score += int(letterPairs[last*26+c]) - 'k'
			if row++; c != last+1 {
				row = 0
			}
			if row == 5 {
				return false
			}
		}
		last = c
	}
	switch {
	case letters < 12 || pairs < 10 || 2*own < pairs || bits.OnesCount32(seen) < 6:
		return false
	case letters < 16:
		return score >= -pairs
	}
	return 2*score >= -3*pairs
}

// drawnRules take an app password as Google shows it, in four groups of four
// with a space between them, or the no-break space a copy of its page has:
// SMTP_PASS="kqzj wxvb nrtp lhgd". A value of a field ends at a space, so its
// first four letters were all a rule saw.
var drawnRules = []rule{
	{kind: "PASSWORD", re: lazyre.New(`(?i:pass|passwd|password|passcode|passphrase|pwd|密码|密碼|授权码|授權碼|パスワード|비밀번호)(?:[_-][A-Za-z0-9]{1,12}){0,2}[^A-Za-z]{1,16}(?:(?i:is|was)[^A-Za-z]{1,8})?([a-z]{4}(?:[ \x{a0}][a-z]{4}){3})`),
		fold: []string{"pass", "pwd", "密码", "密碼", "授权码", "授權碼", "パスワード", "비밀번호"}, ahead: 120, bound: alnum, ok: drawnGroups,
		// the name can end a longer one: EMAIL_HOST_PASSWORD
		near: func(string, int) bool { return true }},
}

// drawnGroups says v is an app password in its groups, and no four words.
func drawnGroups(v string) bool {
	return drawnLetters(strings.NewReplacer(" ", "", "\u00a0", "").Replace(v))
}
