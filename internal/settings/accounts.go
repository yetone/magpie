package settings

import (
	"os"
	"strings"

	"github.com/yetone/magpie/internal/filememo"
)

// AccountDiscoveryOff is whether magpie leaves agents' sign-ins unread
// (#1535): NoAccountDiscovery saved, or MAGPIE_NO_ACCOUNTS set to anything
// but "", "0" or "false" for this process alone. The variable only ever
// turns discovery off; it never turns on what the user saved off.
func AccountDiscoveryOff() bool {
	if noAccountsEnv() {
		return true
	}
	fileMu.RLock()
	defer fileMu.RUnlock()
	// the one setting, parsed once for each version of the file: it is
	// asked for each agent and each plugin every time the providers are
	// built, a whole parse of settings.json each (#2502)
	off, err := filememo.Read("settings:no-accounts", Path(), func(b []byte) (bool, error) {
		s, err := parse(b)
		return s.NoAccountDiscovery, err
	})
	if err != nil {
		s, _ := owned()
		return s.NoAccountDiscovery
	}
	return off
}

// AccountDiscoveryOffIn is AccountDiscoveryOff with the settings already
// read, for a caller asking it many times in one look.
func AccountDiscoveryOffIn(s *Settings) bool {
	return noAccountsEnv() || s.NoAccountDiscovery
}

func noAccountsEnv() bool { return envOn("MAGPIE_NO_ACCOUNTS") }

// KeychainOff is whether magpie leaves the system's keychain alone for
// this process: MAGPIE_NO_KEYCHAIN set to anything but "", "0" or
// "false" (#9859, LoneFireBlossom: an instance kept apart to try Codex
// read the host's "Claude Code-credentials" item every ten minutes). No
// item is read, written or deleted: macOS' Keychain through `security`,
// Linux's Secret Service through secret-tool, Windows' Credential
// Manager. A sign-in kept in a file is still read, so Codex's auth.json
// and the Claude accounts magpie keeps in their own folders work as
// before; Claude Code's own sign-in in the Keychain reads as unknown, not
// signed out, so the account it held is neither lapsed nor saved again.
// Discovery as a whole is AccountDiscoveryOff.
func KeychainOff() bool { return envOn("MAGPIE_NO_KEYCHAIN") }

// envOn is an on/off variable set on: anything but "", "0" or "false".
func envOn(name string) bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv(name)))
	return v != "" && v != "0" && v != "false"
}
