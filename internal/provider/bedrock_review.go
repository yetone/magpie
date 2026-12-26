package provider

import (
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/lazyre"
)

// bedrockReviewed are the Claude models Amazon Bedrock answers only for
// an account whose data retention mode in that Region is aws_review, or
// the older provider_data_share: Opus 5.6, Fable 5.2, 5.1 and 5
// (docs.aws.amazon.com/bedrock/latest/userguide/data-retention.html,
// "Models that require human review", read 2026-12-24). At the default
// mode every request for one is a 400, "data retention mode 'default' is
// not available for this model" (the gateway's retentionRefused), and the
// mode is set with the AWS CLI alone. Bedrock Mantle has the same rule and
// a setting of its own: at the default mode its list keeps such a model,
// "status": "unavailable". The id is without its geography.
var bedrockReviewed = lazyre.New(`^anthropic\.claude-(?:opus-5-6|fable-5(?:-[12])?)(?:-\d{8})?(?:-v\d.*)?$`)

// NeedsAWSReview reports whether model, on p, is one Amazon Bedrock
// answers only once the account's data retention mode is changed
// (bedrockReviewed): one magpie doesn't choose for the user over a model
// that answers as the account is. bedrock-runtime and Bedrock Mantle alone:
// every other provider serves these models with no such setting.
func (p *Provider) NeedsAWSReview(model string) bool {
	id := strings.ToLower(model)
	if bare, ok := catalog.Unprofiled(id); ok {
		id = bare
	}
	return bedrockReviewed.MatchString(id) && p.IsBedrock()
}

// BestOf is what Best in family serves of avail, before its cut
// (firstBest): the newest of each family (catalog.BestInFamily). On
// Amazon Bedrock a newest one that needs the account's data retention mode
// changed (NeedsAWSReview) doesn't take the place of the newest of its
// family that needs nothing: both are served, that one first. Opus 5.6,
// once in the built-in list, would have taken away the Opus 5.5 a user
// works with and left one AWS refuses (#11158). A family with none but
// such models has its newest, as ever. One found for Bedrock since
// (newBedrock), which the account may not have either, is served after
// what its family had without it, and takes nobody's place.
func (p *Provider) BestOf(avail []catalog.Model) []catalog.Model {
	found := p.FoundOnBedrock()
	isFound := func(m catalog.Model) bool { return found[p.OwnModelID(m.ID)] }
	best := catalog.BestInFamily(avail)
	if len(found) == 0 || !slices.ContainsFunc(best, isFound) {
		return p.bestReady(best, avail)
	}
	without := slices.DeleteFunc(slices.Clone(avail), isFound)
	had := map[string][]catalog.Model{}
	for _, m := range p.bestReady(catalog.BestInFamily(without), without) {
		f := catalog.FamilyOf(m.ID).Name
		had[f] = append(had[f], m)
	}
	var out []catalog.Model
	for _, m := range best {
		out = append(out, had[catalog.FamilyOf(m.ID).Name]...)
		if isFound(m) {
			out = append(out, m)
		}
	}
	return out
}

// bestReady is best, the newest of each family of avail, with the newest
// that needs no AWS review before one that does (BestOf).
func (p *Provider) bestReady(best, avail []catalog.Model) []catalog.Model {
	review := func(m catalog.Model) bool { return p.NeedsAWSReview(m.ID) }
	if !slices.ContainsFunc(best, review) {
		return best
	}
	ready := map[string]catalog.Model{}
	for _, m := range catalog.BestInFamily(slices.DeleteFunc(slices.Clone(avail), review)) {
		ready[catalog.FamilyOf(m.ID).Name] = m
	}
	out := make([]catalog.Model, 0, len(best)+1)
	for _, m := range best {
		if review(m) {
			if r, ok := ready[catalog.FamilyOf(m.ID).Name]; ok {
				out = append(out, r)
			}
		}
		out = append(out, m)
	}
	return out
}

// newFirst is picks with added, models listed since, put before them, as a
// vendor's list has its new ones. An agent given no model of its own takes
// the first. So on bedrock-runtime they go after, and the first stays the
// one it had: the list magpie gives it isn't newest first, and AWS may
// refuse a new one until the account is changed (NeedsAWSReview). On
// Bedrock Mantle, whose list is its own, only such ones go after.
func (p *Provider) newFirst(added, picks []string) []string {
	if p.onBedrockRuntime() {
		return slices.Concat(picks, added)
	}
	var last []string
	if p.IsBedrock() {
		added = slices.DeleteFunc(slices.Clone(added), func(id string) bool {
			if !p.NeedsAWSReview(id) {
				return false
			}
			last = append(last, id)
			return true
		})
	}
	return slices.Concat(added, picks, last)
}

// onBedrockRuntime reports whether p is Amazon Bedrock's bedrock-runtime,
// not Mantle, which has a model list of its own.
func (p *Provider) onBedrockRuntime() bool { return p.IsBedrock() && !p.IsBedrockMantle() }
