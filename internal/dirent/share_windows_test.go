package dirent

import "testing"

// A share or a WSL distro is told as it was listed: a question a file there
// is a round trip each.
func TestOnShare(t *testing.T) {
	for dir, want := range map[string]bool{
		`C:\Users\me\.codex\sessions`: false,
		`\\?\C:\Users\me\.codex`:      false,
		`\\.\C:\Users\me`:             false,
		`sessions`:                    false,
		`\\wsl.localhost\Ubuntu\home\me\.codex\sessions`: true,
		`\\wsl$\Ubuntu\home\me`:                          true,
		`\\nas\home\me\.claude\projects`:                 true,
		`\\?\UNC\nas\home\me\.claude\projects`:           true,
		`\\.\UNC\nas\home\me`:                            true,
	} {
		if got := onShare(dir); got != want {
			t.Errorf("onShare(%q) = %v, want %v", dir, got, want)
		}
	}
}
