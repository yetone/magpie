package provider

import "testing"

// The code a plugin's device sign-in asks to enter or confirm is found in
// its instructions, as each plugin words them (magpie-community/plugins at
// main), so the GUI shows it to copy and copies it once on its own. Words
// that only mention a code (a QR code, CodeArts) give none.
func TestDeviceCodeInPluginInstructions(t *testing.T) {
	for _, c := range []struct{ plugin, text, code string }{
		{"copilot", "Enter code: ABCD-1234", "ABCD-1234"},
		{"factory", "Confirm the code ABCD-EFGH on Factory's page", "ABCD-EFGH"},
		{"cline", "Approve the sign-in in the browser — the code is ABCD-1234.", "ABCD-1234"},
		{"minimax", "Sign in to MiniMax in the browser and confirm the code ABCD-EFGH; this finishes by itself.", "ABCD-EFGH"},
		{"nous", "Sign in to Nous Portal in your browser and confirm code ABCD-EFGH. Finish any CAPTCHA in the browser. This finishes automatically.", "ABCD-EFGH"},
		{"opendesign", "Approve the CLI sign-in on the page that opens (code ABC123). It finishes here by itself.", "ABC123"},
		{"cline, no code", "Approve the sign-in in the browser.", ""},
		{"mimo", "Sign in to your Xiaomi account on the page that opens (or scan its QR code with the Xiaomi app). The sign-in finishes here by itself.", ""},
		{"codearts", "Reads the sign-in of the CodeArts Agent on this computer.", ""},
		{"a code that is ready", "Your code is ready on the page that opens.", ""},
	} {
		if got := codeIn(c.text); got != c.code {
			t.Errorf("%s: codeIn(%q) = %q, want %q", c.plugin, c.text, got, c.code)
		}
	}
}
