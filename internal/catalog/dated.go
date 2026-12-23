package catalog

import (
	"strings"
	"time"
)

// TrimDated is id without the date a snapshot carries after it, as
// OpenAI's list names them: gpt-6-astra-2026-09-14 and
// gpt-6-astra-20260914 are gpt-6-astra. Only the end is looked at: a dash,
// then YYYY-MM-DD or YYYYMMDD in ASCII digits. id comes back as it is
// when it has none. It is the regexp -(\d{4}-\d{2}-\d{2}|\d{8})$ taken off
// with ReplaceAllString, without the copy of id and the regexp run each
// call made, on paths the Providers page takes for every model.
func TrimDated(id string) string {
	n := len(id)
	if n >= 11 && id[n-11] == '-' && asciiDigits(id[n-10:n-6]) && id[n-6] == '-' &&
		asciiDigits(id[n-5:n-3]) && id[n-3] == '-' && asciiDigits(id[n-2:]) {
		return id[:n-11]
	}
	if n >= 9 && id[n-9] == '-' && asciiDigits(id[n-8:]) {
		return id[:n-9]
	}
	return id
}

func asciiDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// Snapshot is id's name and the date of the snapshot it is, when it ends
// in one: deepseek-v4.1-flash-1214 is deepseek-v4.1-flash and 1214. The
// ways vendors date an id: -MMDD, Ark's -YYMMDD (from 2023 to 2039, as
// snapshotDate reads it), -YYYYMMDD and -YYYY-MM-DD, from 2000 on. Only a
// day there is counts: -0000, -0231 and -261301 are no date.
func Snapshot(id string) (name, date string, ok bool) {
	for _, layout := range [...]string{"2006-01-02", "20060102", "060102", "0102"} {
		n := len(id) - len(layout)
		if n < 2 || id[n-1] != '-' {
			continue
		}
		d := id[n:]
		day, err := time.Parse(layout, d)
		if len(layout) == 4 {
			// no year: a leap one's, so -0229 is a day
			day, err = time.Parse("20060102", "2024"+d)
		}
		if err != nil {
			continue
		}
		if y := day.Year(); y < 2000 || y >= 2100 || len(layout) == 6 && (y < 2023 || y > 2039) {
			continue
		}
		return id[:n-1], d, true
	}
	return "", "", false
}

// SnapshotPriced is the price provider (a models.dev id) lists the model
// id is a dated snapshot of at (Snapshot), by the name without the date,
// and that name. For the caller to say when that holds: a snapshot can
// have a price of its own (TestDashedSnapshotIsNotPriced), so PricedBy
// never answers with it.
func SnapshotPriced(provider, id string) (Price, string, bool) {
	b, _ := unmarked(bareID(strings.TrimSpace(id)))
	name, _, ok := Snapshot(b)
	if !ok {
		return Price{}, "", false
	}
	pr, ok := PricedBy([]string{provider}, name)
	return pr, name, ok
}
