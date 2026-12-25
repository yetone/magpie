package cli

import (
	"strings"

	"github.com/yetone/magpie/internal/provider"
	fmt "github.com/yetone/magpie/internal/termsafe/termfmt"
)

const keyAccessKeyUsage = "magpie provider key-access-key <id> <key> <access-key-id> <secret|-> | <id> <key> off"

// keyAccessKeyCmd gives one of a Volcengine provider's API keys the
// AccessKey ID and Secret of its own account, which its plan's usage is
// read with where the provider's access key is another account's
// (HeavenZhi on X: keys of several Ark accounts in one provider), or with
// off takes them away.
func keyAccessKeyCmd(rest []string) error {
	if len(rest) != 3 && len(rest) != 4 {
		return fmt.Errorf("%s", keyAccessKeyUsage)
	}
	// a flag (--help) is never taken for an ID or a Secret
	for _, a := range rest {
		if strings.HasPrefix(a, "--") {
			return fmt.Errorf("%s", keyAccessKeyUsage)
		}
	}
	id, key := rest[0], rest[1]
	if len(rest) == 3 {
		if !strings.EqualFold(rest[2], "off") {
			return fmt.Errorf("%s", keyAccessKeyUsage)
		}
		if err := provider.SetKeyAccessKey(id, key, "", "", true); err != nil {
			return err
		}
		fmt.Println(muted.Render("the key's plan is read with the provider's access key"))
		return nil
	}
	secret := rest[3]
	if secret == "-" {
		secret = ""
	}
	if err := provider.SetKeyAccessKey(id, key, rest[2], secret, false); err != nil {
		return err
	}
	fmt.Println(muted.Render("the key's plan is read with its own account's access key"))
	return nil
}
