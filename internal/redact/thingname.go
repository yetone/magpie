package redact

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// An app's or a product's name is often a word, capitalized: Cicada,
// Mimi, Phosphor, Parakeet, Muesli. Privacy Filter took each for a
// person's name where nothing was around it, in a list of them or alone,
// and in a Markdown list of apps with a line on each ("1. **Cicada** – a
// minimal note-taking app"), and the vendor answered a chat about
// choosing apps with another app's facts: the history had the names as
// placeholders, the question that followed had them as written, and
// nothing said which placeholder was which app (ylorn. on Discord, 11-06).
//
// One word the model took for a name goes as written where what is
// around it says a thing is meant, and nothing says a person is:
//   - the word before or after it says so: a person's (my colleague Mimi,
//     Hi Mimi, Mimi said, Mimi's Mac, 张伟先生) or a thing's (using
//     Phosphor, switched to Muesli, the Phosphor app, Parakeet 这个软件);
//   - else its sentence: a pronoun, a relation or a title, a word of
//     speech or a greeting say a person, and the name is masked;
//   - else an item of a list whose other items speak of apps, or a text
//     of nothing but two such words or more (Cicada, Mimi, Phosphor) is a
//     list of names with nothing to say whose, and goes as written.
//
// An app's word elsewhere in the sentence says nothing of the name: with
// "Rina uses Windows at home" and "Rina's Mac won't boot" let go, a
// person's first name went out beside a system's. Nor does a text that
// is the word alone ("Rina", a tool's {"recipient":"Rina"}), and nothing
// in a tool call's arguments goes by this (personFits).
//
// What this lets go: a first name in a list of them, or with an app's
// word right beside it. A name of two words or more (John Smith), one in
// a sentence with he, she, said, a greeting or a relation in it, and
// every Chinese name are masked as before.

// thingNamed says the one word at s[a:b] that the model took for a
// person's name names a thing there.
func thingNamed(s string, a, b int) bool {
	if t := strings.TrimLeft(s[b:], "*_`\"'”)"); strings.HasPrefix(t, "'s") || strings.HasPrefix(t, "’s") {
		// a possessive is a person's (Rina's Mac won't boot)
		return false
	}
	cs, ce := clauseAround(s, a, b)
	prev, prev2 := wordsBefore(s[cs:a])
	next := latinAfter(s[b:ce])
	switch {
	case (prev == "like" || prev == "called" || prev == "named") && thingKinds[prev2]:
		return true
	case nameBefore[prev] || nameAfter[next] || endsAny(strings.TrimRight(s[cs:a], " "), zhRoles, true) || startsAny(strings.TrimLeft(s[b:ce], " "), zhTitles):
		return false
	case thingBefore[prev] || (prev == "to" || prev == "from" || prev == "with" || prev == "over") && thingVerbs[prev2] || thingAfter[next] || startsAny(strings.TrimLeft(s[b:ce], " "), zhThingAfter):
		return true
	}
	clause := strings.ToLower(s[cs:a] + " " + s[b:ce])
	if hasWord(clause, personWords) || containsAny(clause, zhPersonWords) {
		return false
	}
	return listOfThings(s, a) || namesOnly(s)
}

// listOfThings says the name at s[a:] starts an item of a list whose
// other items speak of things: "3. **Phosphor** – an RSS reader" under
// "1. **Cicada** – a minimal note-taking app".
func listOfThings(s string, a int) bool {
	ls := strings.LastIndexByte(s[:a], '\n') + 1
	if !listItem(s[ls:a]) {
		return false
	}
	for start := 0; start < len(s); {
		end := strings.IndexByte(s[start:], '\n')
		if end < 0 {
			end = len(s)
		} else {
			end += start
		}
		if start != ls {
			t := strings.TrimLeft(s[start:end], " \t")
			if i := listMarker(t); i > 0 {
				l := strings.ToLower(t[i:])
				if hasWord(l, thingWords) && !hasWord(l, personWords) {
					return true
				}
			}
		}
		start = end + 1
	}
	return false
}

// listItem says before, the start of a line up to a name, is a list's
// marker and markup only: "1. **", "- ", "* ".
func listItem(before string) bool {
	t := strings.TrimLeft(before, " \t")
	i := listMarker(t)
	return i > 0 && strings.Trim(t[i:], " *_`") == ""
}

// listMarker is the length of the list marker t starts with and the
// space after it (1. , 2) , - , * , • ), or 0.
func listMarker(t string) int {
	i := 0
	for i < len(t) && t[i] >= '0' && t[i] <= '9' {
		i++
	}
	switch {
	case i > 0 && i < len(t) && (t[i] == '.' || t[i] == ')'):
		i++
	case i == 0 && (strings.HasPrefix(t, "- ") || strings.HasPrefix(t, "* ")):
		i = 1
	case i == 0 && strings.HasPrefix(t, "• "):
		i = len("•")
	default:
		return 0
	}
	if i < len(t) && t[i] == ' ' {
		return i + 1
	}
	return 0
}

// clauseAround is the sentence s[a:b] is in: from the end of the one
// before (a full stop and a space, ?, !, ;, a line's end, 。！？；) to the
// end of its own.
func clauseAround(s string, a, b int) (int, int) {
	cs := 0
	for i := a - 1; i >= 0; i-- {
		if c := s[i]; c == '\n' || c == '?' || c == '!' || c == ';' || c == '.' && i+1 < len(s) && s[i+1] == ' ' {
			cs = i + 1
			break
		}
		if r, n := utf8.DecodeLastRuneInString(s[:i+1]); n > 1 && strings.ContainsRune("。！？；", r) {
			cs = i + 1
			break
		}
	}
	ce := len(s)
	for i := b; i < len(s); i++ {
		if c := s[i]; c == '\n' || c == '?' || c == '!' || c == ';' || c == '.' && (i+1 == len(s) || s[i+1] == ' ') {
			ce = i
			break
		}
		if r, n := utf8.DecodeRuneInString(s[i:]); n > 1 && strings.ContainsRune("。！？；", r) {
			ce = i
			break
		}
	}
	return cs, ce
}

// latinWords are the Latin words of s in lower case, in order.
func latinWords(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return r >= utf8.RuneSelf || !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '\'')
	})
}

// wordsBefore are the last word of before and the one before it, leaving
// out an article (the Phosphor app, install the Cicada beta). A Chinese
// letter or anything but spaces and markup right before the name ends
// them: "说 Parakeet" has no Latin word before it.
func wordsBefore(before string) (string, string) {
	t := strings.TrimRight(before, " \t*_`\"'“(")
	if t == "" {
		return "", ""
	}
	if r, _ := utf8.DecodeLastRuneInString(t); !(r < utf8.RuneSelf && (unicode.IsLetter(r) || unicode.IsDigit(r))) {
		return "", ""
	}
	ws := latinWords(t)
	for len(ws) > 0 && articles[ws[len(ws)-1]] {
		ws = ws[:len(ws)-1]
	}
	switch len(ws) {
	case 0:
		return "", ""
	case 1:
		return ws[0], ""
	}
	return ws[len(ws)-1], ws[len(ws)-2]
}

// latinAfter is the first word of after, past spaces and markup: app in
// "Phosphor app", said in "Mimi said". A comma or a dash between says
// nothing of the name ("Cicada, Mimi" are two of a list).
func latinAfter(after string) string {
	t := strings.TrimLeft(after, " \t*_`\"'”)")
	if strings.HasPrefix(t, "'s ") || strings.HasPrefix(t, "’s ") {
		return ""
	}
	if t == "" {
		return ""
	}
	if r, _ := utf8.DecodeRuneInString(t); !(r < utf8.RuneSelf && unicode.IsLetter(r)) {
		return ""
	}
	if ws := latinWords(t); len(ws) > 0 {
		return ws[0]
	}
	return ""
}

// hasWord says one of the Latin words of s is in set.
func hasWord(s string, set map[string]bool) bool {
	for _, w := range latinWords(s) {
		if set[strings.TrimSuffix(w, "'s")] {
			return true
		}
	}
	return false
}

// namesOnly says s is nothing but capitalized words, the ands and ors
// between them and markup: "Cicada, Mimi, Phosphor, Parakeet, Muesli",
// "Muesli", "Cicada 和 Mimi".
//
// It reads s's words in place and stops at the first that isn't a name.
// s is the whole text a name was found in, and it was asked once for each
// name: replacing the six joins and splitting the whole text into words,
// each time, was 3.1 of the 118.7 GB a user's gateway allocated in 12.7
// hours.
func namesOnly(s string) bool {
	n, start := 0, -1
	for i, r := range s {
		if !nameSep(r) {
			if start < 0 {
				start = i
			}
			continue
		}
		if start >= 0 {
			if !nameOrJoin(s[start:i], &n) {
				return false
			}
			start = -1
		}
	}
	if start >= 0 && !nameOrJoin(s[start:], &n) {
		return false
	}
	return n >= 2
}

// nameSep says r is between namesOnly's words: ASCII that is neither a
// letter, a digit nor an apostrophe, or a Chinese and, or or list comma.
func nameSep(r rune) bool {
	if r < utf8.RuneSelf {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '\''
	}
	switch r {
	case '和', '或', '、', '，', '与', '跟':
		return true
	}
	return false
}

// nameOrJoin says w is a join (listJoins, any case) or a capitalized
// ASCII word, which it counts in n, and that n is 20 or fewer. A word
// that isn't ASCII is no join either: no letter lowers into one.
func nameOrJoin(w string, n *int) bool {
	if !isASCII(w) {
		return false
	}
	switch len(w) {
	case 2, 3, 6:
		var low [6]byte
		for i := 0; i < len(w); i++ {
			c := w[i]
			if 'A' <= c && c <= 'Z' {
				c += 'a' - 'A'
			}
			low[i] = c
		}
		if listJoins[string(low[:len(w)])] {
			return true
		}
	}
	if w[0] < 'A' || w[0] > 'Z' {
		return false
	}
	*n++
	return *n <= 20
}

func wordSet(ws ...string) map[string]bool {
	m := make(map[string]bool, len(ws))
	for _, w := range ws {
		m[w] = true
	}
	return m
}

var (
	articles  = wordSet("the", "a", "an")
	listJoins = wordSet("and", "or", "vs", "versus", "nor")

	// nameBefore and nameAfter say the name next to them is a person's
	nameBefore = wordSet("colleague", "coworker", "co-worker", "teammate", "friend", "boss", "manager", "wife", "husband",
		"mom", "mum", "dad", "mother", "father", "son", "daughter", "brother", "sister", "aunt", "uncle", "cousin",
		"grandma", "grandpa", "boyfriend", "girlfriend", "fiance", "fiancee", "teacher", "student", "client", "customer",
		"mr", "mrs", "ms", "miss", "dr", "prof", "dear", "hi", "hello", "hey", "thanks", "thank", "cc", "ask", "tell",
		"told", "asked", "email", "emailed", "call", "called", "text", "texted", "meet", "met", "named", "by")
	nameAfter = wordSet("said", "says", "told", "tells", "asked", "asks", "wrote", "writes", "replied", "thinks", "thought",
		"wants", "wanted", "likes", "liked", "loves", "prefers", "recommends", "recommended", "suggested", "mentioned",
		"emailed", "texted", "called", "messaged", "lives", "works", "worked", "jr", "sr")

	// thingBefore and thingAfter say the name next to them is a thing's.
	// Words both may do (Mimi has, sync with Mimi, I like Mimi) are left to
	// the sentence
	thingBefore = wordSet("use", "uses", "using", "used", "install", "installed", "installing", "uninstall", "download",
		"downloaded", "downloading", "open", "opened", "launch", "launched", "buy", "bought", "try", "tried", "trying",
		"app", "apps", "tool", "tools", "vs", "versus")
	thingVerbs = wordSet("switch", "switched", "switching", "move", "moved", "moving", "migrate", "migrated", "migrating",
		"upgrade", "upgraded", "compare", "compared", "comparing", "import", "imported", "export", "exported")
	thingAfter = wordSet("app", "apps", "application", "beta", "pro", "plus", "premium", "vs", "versus", "supports",
		"syncs", "costs", "lets", "offers", "runs", "crashes", "crashed", "integrates", "exports", "imports")
	// thingKinds before like, called or named make the name after them a
	// thing's: apps like Cicada, an app called Mimi
	thingKinds = wordSet("app", "apps", "application", "applications", "tool", "tools", "software", "editors", "clients",
		"plugin", "plugins", "extension", "extensions", "alternatives", "options")

	// personWords in a name's sentence say a person is meant
	personWords = wordSet("he", "she", "him", "her", "his", "hers", "himself", "herself",
		"colleague", "colleagues", "coworker", "teammate", "friend", "boss", "manager", "wife", "husband", "mom", "mum",
		"dad", "mother", "father", "son", "daughter", "brother", "sister", "boyfriend", "girlfriend", "teacher",
		"client", "customer", "mr", "mrs", "ms", "dr", "dear", "hi", "hello", "hey", "thanks", "regards", "cc",
		"said", "says", "told", "tells", "asked", "emailed", "texted", "birthday", "married")
	// thingWords in a list's other items say its items are things
	thingWords = wordSet("app", "apps", "application", "applications", "software", "tool", "tools", "utility", "utilities",
		"plugin", "plugins", "extension", "extensions", "launcher", "widget", "widgets",
		"macos", "ios", "ipados", "android", "mac", "iphone", "ipad", "windows", "linux", "download",
		"install", "installed", "pricing", "subscription", "one-time", "trial", "license",
		"open-source", "features", "alternative", "alternatives", "vs", "versus", "icloud", "reader", "player",
		"browser", "note-taking", "markdown", "rss")
	// and Chinese ones, found inside the text (it has no spaces)
	zhPersonWords = []string{"他", "她", "同事", "朋友", "老板", "先生", "女士", "老师", "说", "告诉"}
	zhThingAfter  = []string{"这个软件", "这个应用", "这个工具", "这款", "应用", "软件", "客户端", "插件"}
)
