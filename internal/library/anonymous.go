package library

import (
	"context"
	"fmt"
	"os"
)

type anonKey struct{}

// Anonymous marks ctx's install or update as asked for by someone other
// than the user at this computer: a gateway key that may write the Library
// through the management API (gui's adminLibraryRoutes). What it fetches is
// fetched as anyone could: GitHub without the user's token, git with none
// of the user's config, credential helpers or askpass, over https or http
// alone. A private repository the user's own sign-ins can read is then no
// more one the key can install from, or learn the skills of, than one over
// SSH. A skill installed so keeps it (Source.Anonymous): it is fetched so
// again by an update the user, or magpie by itself, makes.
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
// asked. Only https and http are spoken: a skill the user added over SSH,
// or from a repository on this computer, isn't fetched by an update made
// so. Proxies set in the environment still apply.
func anonGitEnv(git string) []string {
	return append(gitEnv(git),
		"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull,
		"GIT_ASKPASS=", "SSH_ASKPASS=", "GIT_CONFIG_PARAMETERS=", "GIT_ALLOW_PROTOCOL=https:http",
		"GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=credential.helper", "GIT_CONFIG_VALUE_0=")
}

// repoSaid is a GitHub repository, at a ref when src names one, as an error
// says it.
func repoSaid(src Source) string {
	if src.Ref != "" {
		return src.Repo + " at " + src.Ref
	}
	return "repository " + src.Repo
}

// notPublic is the error of an anonymous fetch of a GitHub repository
// GitHub hands nobody without a sign-in.
func notPublic(src Source) error {
	return fmt.Errorf("GitHub has no public %s: a skill installed or updated through the management API comes only from what anyone can download (install it in magpie to use your own sign-in)", repoSaid(src))
}
