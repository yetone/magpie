package catalog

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
