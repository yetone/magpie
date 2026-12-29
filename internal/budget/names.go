package budget

import (
	"strings"

	"github.com/yetone/magpie/internal/usage"
)

// NameMost is the longest name, in bytes, kept of a request or its reply:
// a model's, an effort's. The longest a vendor gives, a Bedrock profile's
// ARN, has under 200.
const NameMost = 512

// Name is s as a record keeps it, cut to NameMost. A cut one is a copy,
// for the body it was read from not to stay with it.
func Name(s string) string { return Cut(s, NameMost) }

// Cut is s cut to its first most bytes, on a whole character, with "…"
// after them; s itself where it fits.
func Cut(s string, most int) string {
	if len(s) <= most {
		return s
	}
	return strings.ToValidUTF8(s[:most], "") + "…"
}

// named is rec with the names its caller or its provider gave cut to a
// name's length. usage.jsonl keeps a row for good, a refused request's
// and each failed try's too, and a caller held to one model could name
// one of a megabyte in every request.
func named(rec usage.Record) usage.Record {
	for _, s := range []*string{&rec.Agent, &rec.Model, &rec.Requested, &rec.Served, &rec.Wire, &rec.Upstream, &rec.Effort,
		&rec.TierServed, &rec.ErrType, &rec.RequestID, &rec.ResponseID, &rec.Stop} {
		*s = Name(*s)
	}
	return rec
}
