package provider

// A provider the user switched off (Provider.Off) or whose account they
// removed from magpie (Provider.Hidden) is left alone in the background:
// no CLI is asked who is signed in (`claude auth status`, `cursor-agent
// about`, `devin auth status`), no allowance is read, no sign-in renewed,
// no window warmed, no account switched, no daily check-in made and no
// model list fetched. What was last known of it is still shown. Each of
// those ran every minute or so for a Claude switched off, and a request
// made just as a proxy came back up after a restart went out on the
// machine's own address (Riko on Discord).
//
// One read is kept for Codex: the account it is signed in to, while it
// takes magpie's models, for whether the Codex app holds it
// (codexHoldReading), which decides where Codex sends at all. The Codex
// app's model list is not asked of the ChatGPT backend then either
// (gateway's codexDeskAlone): Codex's own last list stands in. It was
// asked every hour with Codex's sign-in, which could renew the token,
// while the user had removed ChatGPT from magpie so that magpie would
// leave the account alone (AI_Pilot_Neo on X).

// leftAlone says whether magpie leaves provider id alone in the
// background: switched off, or its account removed from magpie.
func leftAlone(id string) bool {
	if id == "" {
		return false
	}
	for _, p := range storedFile().Providers {
		if p.ID == id && (p.Off || p.Hidden) {
			return true
		}
	}
	return false
}

// LeftAlone is leftAlone for the gateway: no list is asked for the Codex
// app with Codex's sign-in while magpie leaves Codex alone.
func LeftAlone(id string) bool { return leftAlone(id) }
