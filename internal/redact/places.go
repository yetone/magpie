package redact

// Place is a value Places found in a text: where it is (bytes Start to
// End) and what was found, as Seen would be told it.
type Place struct {
	Start, End int
	Hit        Hit
}

// Places are the values o would mask, warn of or block in text, with
// where each is, and nothing remembered: no placeholder is kept for the
// replies, and none of them is masked later as a value seen before. Each
// Hit's Placeholder is the one the value would have gone as in text,
// which names it in the request's record.
//
// The local model doesn't read it (o.Model is left out): the text is a
// picture's, read on this computer, and its words come with the reader's
// slips. The rules, the user's own rules and words, the started rule
// packs, and the values masked before find what is there.
func Places(text string, o Options) []Place { return places(text, o, tag) }

// Drawn is Places for text that goes to a vendor as a picture, with each
// value it masks drawn over by what it goes as (internal/imgmask): each
// Hit's Placeholder is what Mask would send the value as in text (a
// placeholder, with Options.Shape a made-up key of its form), and is
// kept for the replies as Mask's is, so Restore puts the value back where
// the model writes it, and a value seen in a picture is masked in text
// later too (known.go). A value warned of is named by the placeholder it
// would have had, and kept for nothing, as in text.
func Drawn(text string, o Options) []Place { return places(text, o, o.put()) }

func places(text string, o Options, put func(kind, v string) string) []Place {
	var out []Place
	o.Model, o.found, o.extra, o.sent, o.Seen, o.modelDone = nil, nil, nil, false, nil, false
	if len(o.ExtraModels) > 0 {
		o = withModel(o, []string{text})
	}
	o.at = func(start, end int, h Hit) { out = append(out, Place{start, end, h}) }
	mask(text, o, put, false)
	return out
}
