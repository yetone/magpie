package gateway

import (
	"bytes"
	"context"
	"io"
	"log"
	"net/http"

	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/provider"
)

// A Volcengine Ark provider set to Flex (provider.Flex, AMC_Azi on
// Discord) asks Ark's pay as you go at its Flex tier, 在线推理（低优）:
// service_tier "flex" at the top of every Chat, Responses and Messages
// body one of its keys sends to /api/v3 (or /api/compatible), on every
// route that reaches it, relayed or translated. A body that names a tier
// already goes as it came: the agent's own, a gateway key's, or the
// user's extra body's. Its Coding and Agent Plan keys, count_tokens and
// System One are never sent it.

// arkFlexRefused is the unfit entry for a model Ark turned Flex away for
// (a fine-tuned model, one its Flex doesn't serve): arkFlexRefused+model,
// whose next requests go at the default tier at once.
const arkFlexRefused = "ark-flex-refused:"

// arkFlexTry is what a try of forward's did with Flex, kept in its
// context: whether forwardOnce put it in, and whether this try goes
// without it.
type arkFlexTry struct {
	added bool
	off   bool
}

type arkFlexKey struct{}

func arkFlexOf(ctx context.Context) *arkFlexTry {
	t, _ := ctx.Value(arkFlexKey{}).(*arkFlexTry)
	return t
}

// withArkFlex is body with service_tier "flex" when p is set to Flex and
// is asked at Ark's pay as you go on to, the body names no tier of its
// own and Ark hasn't turned Flex away for its model; body as it came
// otherwise. Every other provider's body goes as it came.
func (s *Server) withArkFlex(ctx context.Context, p provider.Provider, to provider.Protocol, path string, body []byte) []byte {
	if !p.Flex || countsTokens(path) || !p.ArkFlexAt(to) {
		return body
	}
	t := arkFlexOf(ctx)
	if t != nil && t.off {
		return body
	}
	if topValue(body, tierField).Exists() {
		return body
	}
	if !s.fits(p.ID, arkFlexRefused+topGet(body, "model").String(), to) {
		return body
	}
	out := withServiceTier(body, provider.ArkFlexTier)
	if t != nil && !bytes.Equal(out, body) {
		t.added = true
	}
	return out
}

// arkFlexRefusal is Ark turning a request away over its tier or a
// parameter it doesn't serve: InvalidParameter.UnsupportedParameter, a
// message naming service_tier or flex.
var arkFlexRefusal = lazyre.New(`(?i)UnsupportedParameter|service[_ ]tier|\bflex\b`)

// retryArkFlex asks a request magpie put Flex in once more at the
// default tier when Ark turned it away with a 400 that names the tier or
// an unsupported parameter. When that one isn't turned away too, Flex
// was what Ark refused, and the model's next requests go at the default
// tier at once; when it is, the first refusal reaches the agent. A 429
// over Flex's own TPM is not asked again at the default tier: Ark says
// to wait, and the user chose Flex.
func (s *Server) retryArkFlex(ctx context.Context, p provider.Provider, to provider.Protocol, path string, body []byte, in http.Header, res *http.Response) (*http.Response, error) {
	t := arkFlexOf(ctx)
	if t == nil || !t.added || !badRequest(res.StatusCode) {
		return res, nil
	}
	b, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	res.Body.Close()
	res.Body = io.NopCloser(bytes.NewReader(b))
	if !arkFlexRefusal.MatchString(string(b)) {
		return res, nil
	}
	t.added, t.off = false, true
	again, err := s.forwardOnce(ctx, p, to, path, body, in)
	if err != nil || badRequest(again.StatusCode) {
		if err == nil {
			again.Body.Close()
		}
		// turned away for something else: the first refusal stands, and
		// the forward's other tries go at Flex as it did
		t.added, t.off = true, false
		res.Body = io.NopCloser(bytes.NewReader(b))
		return res, nil
	}
	model := topGet(body, "model").String()
	log.Printf("gateway: %s turned Flex away for %s (%d); asked at the default tier from now on", p.ID, model, res.StatusCode)
	s.markUnfit(p.ID, arkFlexRefused+model, to)
	return again, nil
}
