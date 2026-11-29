package gitaddr

import "testing"

// A token typed as an http(s) address's user name is left out, git+ forms
// and a scheme-less host.tld/… one too; an SSH address keeps its user,
// and what has no user part is given back as it is.
func TestWithoutUser(t *testing.T) {
	for in, want := range map[string]string{
		"https://ghp_abc@gitlab.example.com/team/repo.git":   "https://gitlab.example.com/team/repo.git",
		"HTTPS://ghp_abc@gitlab.example.com/team/repo":       "HTTPS://gitlab.example.com/team/repo",
		"http://me:pw@host.example/x":                        "http://host.example/x",
		"git+https://ghp_abc@git.example.test/team/plug.git": "git+https://git.example.test/team/plug.git",
		"git+https://ghp_abc@git.example.test/x.git#v1.2":    "git+https://git.example.test/x.git#v1.2",
		"git+http://ghp_abc@127.0.0.1:8080/x.git":            "git+http://127.0.0.1:8080/x.git",
		"https://ghp_abc@github.com/owner/repo":              "https://github.com/owner/repo",
		"https://host.example/a@b/c":                         "https://host.example/a@b/c",
		"ghp_abc@gitlab.example.com/team/repo":               "gitlab.example.com/team/repo",
		"git+ssh://git@github.com/owner/repo.git":            "git+ssh://git@github.com/owner/repo.git",
		"ssh://git@github.com/owner/repo.git":                "ssh://git@github.com/owner/repo.git",
		"git@github.com:owner/repo.git":                      "git@github.com:owner/repo.git",
		"git+file:///tmp/repo.git":                           "git+file:///tmp/repo.git",
		"github:owner/repo#main":                             "github:owner/repo#main",
		"@scope/pkg@1.2.3":                                   "@scope/pkg@1.2.3",
		"pkg@latest":                                         "pkg@latest",
		"https://gitlab.example.com/team/repo?ref=a@b":       "https://gitlab.example.com/team/repo?ref=a@b",
	} {
		if got := WithoutUser(in); got != want {
			t.Errorf("WithoutUser(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestHasPassword(t *testing.T) {
	for in, want := range map[string]bool{
		"https://me:ghp_abc@host.example/x":     true,
		"git+https://me:ghp_abc@host.example/x": true,
		"https://ghp_abc@host.example/x":        false,
		"git+ssh://git:pw@host.example/x":       false, // SSH is left alone
		"https://host.example:8443/x":           false,
		"https://host.example/a:b@c":            false,
		"me:pw@host.example/x":                  false,
	} {
		if got := HasPassword(in); got != want {
			t.Errorf("HasPassword(%q) = %v, want %v", in, got, want)
		}
	}
}
