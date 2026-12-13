package library

import (
	"context"
	"os"
)

type anonKey struct{}

// Anonymous marks ctx's install as asked for by someone other than the
// user at this computer: a gateway key that may write the Library through
// the management API (gui's adminLibraryRoutes). What it fetches is
// fetched as anyone could: GitHub without the user's token, git with none
// of the user's config, credential helpers or askpass. A private
// repository the user's own sign-ins can read is then no more one the key
// can install from, or learn the skills of, than one over SSH.
func Anonymous(ctx context.Context) context.Context {
	return context.WithValue(ctx, anonKey{}, true)
}

func anonymous(ctx context.Context) bool {
	v, _ := ctx.Value(anonKey{}).(bool)
	return v
}

// anonGitEnv is gitEnv for an anonymous fetch. No system or user config
// is read (a credential helper, an http.extraHeader, a url.insteadOf that
// turns https into the user's SSH key), the helpers a git build brings
// along (Xcode's osxkeychain, Git for Windows' manager) are reset, and no
// askpass program (an editor's, which hands out its GitHub sign-in) is
// asked. Proxies set in the environment still apply.
func anonGitEnv(git string) []string {
	return append(gitEnv(git),
		"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull,
		"GIT_ASKPASS=", "SSH_ASKPASS=", "GIT_CONFIG_PARAMETERS=",
		"GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=credential.helper", "GIT_CONFIG_VALUE_0=")
}
