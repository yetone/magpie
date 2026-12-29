package imgmask

import (
	"image"
	"strings"
	"unicode"
	"unicode/utf8"
)

// reading is what a reader that reads upright text only read in an image,
// or in a copy of it turned: its lines, and how surely they are words.
type reading struct {
	lines []Line
	sure  float64
}

// everyWay reads img with read, which finds upright text only and makes a
// few wrong characters of any other, saying nothing: as img is, and unless
// that is sure enough, as it is turned in each of the ways the first reading
// leaves to try until one is. Every word is told where it lies in img.
//
// Lines of another reading are kept beside the surest one's, for an image
// may have text both ways, and the surest may have been wrong; but not
// those it has read itself, where it is clearly the surer: they are the
// same text read the wrong way up.
func everyWay(img *image.RGBA, ways func(first reading) []Turn, enough, clear float64, read func(*image.RGBA) (reading, error)) ([]Line, error) {
	var all []reading
	for try := []Turn{0}; len(try) > 0; try = try[1:] {
		way, seen := try[0], img
		if way != 0 {
			seen = upright(img, [4]int{1, 8, 3, 6}[way])
		}
		r, err := read(seen)
		if err != nil {
			return nil, err
		}
		if way != 0 {
			shift := way.Shift(img.Rect.Size())
			for _, l := range r.lines {
				for i := range l {
					l[i].Box, l[i].Turn = way.Down(l[i].Box.Sub(shift)), (l[i].Turn+way)%4
				}
			}
		}
		all = append(all, r)
		if r.sure >= enough {
			break
		}
		if len(all) == 1 {
			try = append(try, ways(r)...)
		}
	}
	best := 0
	for i, r := range all {
		if r.sure > all[best].sure {
			best = i
		}
	}
	lines := all[best].lines
	var its []image.Rectangle // where the surest reading's lines are
	for _, l := range lines {
		its = append(its, l.box())
	}
	for i, r := range all {
		if i == best {
			continue
		}
		for _, l := range r.lines {
			if r.sure+clear > all[best].sure || !l.under(its) {
				lines = append(lines, l)
			}
		}
	}
	return lines, nil
}

// box is where l's words are.
func (l Line) box() (b image.Rectangle) {
	for _, w := range l {
		b = b.Union(w.Box)
	}
	return b
}

// under says most of l is in boxes.
func (l Line) under(boxes []image.Rectangle) bool {
	in, all := 0, 0
	for _, w := range l {
		n := utf8.RuneCountInString(w.Text)
		all += n
		mid := w.Box.Min.Add(w.Box.Max).Div(2)
		for _, b := range boxes {
			if mid.In(b) {
				in += n
				break
			}
		}
	}
	return in*2 > all
}

// onItsSide says l's words stand one under another, or the one there is
// stands up: a line of three characters is wider than it is tall when it
// lies as it is read.
func (l Line) onItsSide() bool {
	n := 0
	for _, w := range l {
		n += utf8.RuneCountInString(w.Text)
	}
	b := l.box()
	return n >= 3 && 2*b.Dy() >= 3*b.Dx()
}

// aside says more of lines is told to run down the image than not.
func aside(lines []Line) bool {
	n := 0
	for _, l := range lines {
		for _, w := range l {
			if c := utf8.RuneCountInString(w.Text); w.Turn == 1 {
				n += c
			} else {
				n -= c
			}
		}
	}
	return n > 0
}

// Words most text has some of, and characters most Chinese, Japanese and
// Korean text has some of. Text read upside down has next to none: what is
// left out are those that look much the same that way up, or like what
// other characters do (passed, sos, mes; 人, 中, 一, 口).
const (
	knownWords = " the and for with from this that you your are was not can have has will all new more about what when which there then here been" +
		" file files name user users key keys api password token secret email mail phone contact address account login sign http https www com org net" +
		" error warning failed success test build run open close save copy paste delete cancel settings search help edit view window tools home" +
		" export import return function const let var class public private string true false null type data value select where insert update" +
		" git github commit branch main master docker server client port host localhost config env install download version release" +
		" date time day today number total price order page next back please thanks hello message chat send code project " +
		"und der die das ist nicht mit für auf ein eine von les des est une pour dans avec que los las por para con como del " +
		"où não uma mais você è che per non sono della "
	knownRunes = "的是不了在我有这你他为们到说时要就可以会和对能过得着那还没用登录密码设置文件请输电话邮箱账户错误" +
		"們到說時會對過還沒錄碼設請輸電話郵帳戶錯誤這為檔案" +
		"のはをがでてたますあなるれいーストルンドラ" +
		"이는을에다하의가은를지고한니습요어기사자"
)

// wordsKnown is how many of those lines have, each counted once.
func wordsKnown(lines []Line) int {
	had := map[string]bool{}
	for _, l := range lines {
		for _, w := range l {
			for _, s := range strings.FieldsFunc(strings.ToLower(w.Text), func(r rune) bool { return !unicode.IsLetter(r) }) {
				if len(s) > 2 && len(s) < 12 && strings.Contains(knownWords, " "+s+" ") {
					had[s] = true
					continue
				}
				for _, r := range s {
					if r >= 0x3000 && strings.ContainsRune(knownRunes, r) {
						had[string(r)] = true
					}
				}
			}
		}
	}
	return len(had)
}
