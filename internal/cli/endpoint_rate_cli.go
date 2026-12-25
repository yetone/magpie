package cli

import (
	"github.com/yetone/magpie/internal/provider"
	fmt "github.com/yetone/magpie/internal/termsafe/termfmt"
)

const endpointRateUsage = "magpie provider endpoint-rate <id> [chat|responses|anthropic|gemini [rate|default]]"

// endpointRateCmd shows, or sets, the price rate each of a provider's APIs
// bills at (@iXerol on X: one router's key serves OpenAI's models and
// Google's, each maker's at its own rate, told apart by the API asked):
// an API's own, or the provider's (provider/endpoint_rate.go).
func endpointRateCmd(rest []string) error {
	if len(rest) < 1 || len(rest) > 3 {
		return fmt.Errorf("%s", endpointRateUsage)
	}
	p, err := provider.Find(rest[0])
	if err != nil {
		return err
	}
	if p.Account != nil {
		return fmt.Errorf("%s is a subscription: a price rate of an API's own is for a provider of API keys (the provider's is in its editor)", p.Name)
	}
	eps := p.RateEndpoints()
	if len(rest) > 1 {
		ep, err := provider.ParseEndpoint(rest[1])
		if err != nil {
			return err
		}
		if len(rest) == 3 {
			r, err := provider.ParseEndpointPriceRate(rest[2])
			if err != nil {
				return err
			}
			if err := provider.SetEndpointPriceRate(p.ID, ep, r); err != nil {
				return err
			}
			if p, err = provider.Find(p.ID); err != nil {
				return err
			}
		} else if !containsProtocol(eps, ep) {
			return fmt.Errorf("%s has no %s API", p.Name, ep)
		}
		eps = []provider.Protocol{ep}
	}
	if len(eps) == 0 {
		fmt.Println(muted.Render(p.Name + " has no API of the four"))
		return nil
	}
	for _, ep := range eps {
		r, own := p.EndpointPriceRate(ep)
		switch {
		case own:
			fmt.Println(string(ep), "· ×"+rateText(r))
		case p.PriceRate > 0:
			fmt.Println(string(ep), muted.Render("· ×"+rateText(p.PriceRate)+", the provider's"))
		default:
			fmt.Println(string(ep), muted.Render("· ×1, the provider's (the official price)"))
		}
	}
	return nil
}

func containsProtocol(list []provider.Protocol, p provider.Protocol) bool {
	for _, x := range list {
		if x == p {
			return true
		}
	}
	return false
}
