package redact

// Place is a value Places found in a text: where it is (bytes Start to
// End) and what was found, as Seen would be told it.
type Place struct {
	Start, End int
	Hit        Hit
}

// Places are the values o would mask, warn of or block in text, with
// where each is, and nothing remembered: no placeholder is kept for the
// replies, and none of them is masked later as a value seen before. It is
// for text that goes to a vendor some way other than as text, which can't
// carry a placeholder: the words in an image (internal/imgmask), covered
// where they are. Each Hit's Placeholder is the one the value would have
// gone as in text, which names it in the request's record.
//
// The local model doesn't read it (o.Model is left out): the text is a
// picture's, read on this computer, and its words come with the reader's
// slips. The rules, the user's own rules and words, and the values masked
// before find what is there.
func Places(text string, o Options) []Place {
	var out []Place
	o.Model, o.found, o.sent, o.Seen = nil, nil, false, nil
	o.at = func(start, end int, h Hit) { out = append(out, Place{start, end, h}) }
	mask(text, o, tag, false)
	return out
}
