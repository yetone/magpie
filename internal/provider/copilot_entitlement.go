package provider

import "strings"

// The plan and access SKU are distinct: education can share the individual
// plan without granting the model choices of a paid Pro subscription.
type copilotEntitlement struct {
	Plan      string `json:"copilot_plan"`
	AccessSKU string `json:"access_type_sku"`
}

func (e copilotEntitlement) label() string {
	if e.AccessSKU == "free_educational_quota" {
		return "Education"
	}
	if e.AccessSKU == "free_limited_copilot" {
		return "Free"
	}
	if name := copilotPlans[strings.ToLower(e.Plan)]; name != "" {
		return name
	}
	if e.Plan != "" {
		return strings.ToUpper(e.Plan[:1]) + e.Plan[1:]
	}
	return ""
}

// tier is the plan as Copilot's /models names plans in a model's
// billing.restricted_to (free, edu, pro, pro_plus, max, business,
// enterprise), "" for one magpie hasn't read or has no name for. A saved
// sign-in keeps the plan as label names it ("Pro+"), a reply from GitHub
// its copilot_plan ("individual_pro"): label reads both alike.
func (e copilotEntitlement) tier() string {
	return copilotTiers[strings.ToLower(e.label())]
}

// copilotTiers is each plan label names, as /models' restricted_to names it.
var copilotTiers = map[string]string{
	"free": "free", "education": "edu", "pro": "pro", "pro+": "pro_plus",
	"max": "max", "business": "business", "enterprise": "enterprise",
}

// copilotTierOf is the plan of the account app signs in, as tier names it:
// the one kept with its sign-in, which each usage reading brings up to
// date; "" for an account kept with none.
func copilotTierOf(app copilotApp) string {
	for _, l := range sharedLogins() {
		if l.Agent == "copilot" && app.User != "" && strings.EqualFold(l.User, app.User) {
			return copilotEntitlement{Plan: l.Plan, AccessSKU: l.AccessSKU}.tier()
		}
	}
	return ""
}

// Refresh only an existing account still using the credential queried. A
// delayed response must not update a replacement login or create an account.
func refreshCopilotEntitlement(app copilotApp, plan, sku string) {
	if plan == "" && sku == "" {
		return
	}
	// Resolve external editor/CLI credentials before taking the shared login lock.
	own, ownOK := copilotLogin(copilotConfigDir())
	// the row to change, and what to; -1 when it says so already
	at := func(ls []savedLogin) (int, string, string) {
		for i, l := range ls {
			if l.Agent != "copilot" || !strings.EqualFold(l.User, app.User) {
				continue
			}
			current, valid := copilotSaved(l)
			if l.own() {
				current, valid = own, ownOK
				valid = valid && strings.EqualFold(CopilotAccountName(firstNonEmpty(current.User, "GitHub"), current.Host), app.User)
			}
			if !valid || current.Token != app.Token {
				continue
			}
			// Missing fields do not erase the last successful entitlement reading.
			p, s := firstNonEmpty(plan, l.Plan), firstNonEmpty(sku, l.AccessSKU)
			if l.Plan == p && l.AccessSKU == s {
				return -1, "", ""
			}
			return i, p, s
		}
		return -1, "", ""
	}
	// every reading asks, and nearly none changes it: looked at first with
	// no lock (loginsMu)
	if i, _, _ := at(sharedLogins()); i < 0 {
		return
	}
	loginsMu.Lock()
	defer loginsMu.Unlock()
	ls := readLogins()
	if i, p, s := at(ls); i >= 0 {
		ls[i].Plan, ls[i].AccessSKU = p, s
		_ = writeLogins(ls)
	}
}
