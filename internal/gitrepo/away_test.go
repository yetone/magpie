package gitrepo

import (
	"testing"

	"github.com/yetone/magpie/internal/gitrepo/repotest"
)

// A folder someone else made can hold a .git that names a folder on their
// computer. On Windows that isn't opened, and what the folder's repository is
// stays unknown.
func TestNoRepositoryOnAStrangersComputer(t *testing.T) {
	home(t, "")
	main, led := repotest.LedAway(t, t.TempDir(), "https://github.com/acme/app.git")
	for name, dir := range led {
		t.Run(name, func(t *testing.T) {
			repotest.Judged(t, false)
			if _, _, err := Root(dir); err != nil {
				t.Fatalf("elsewhere than on Windows: %v", err)
			}
			repotest.Judged(t, true)
			if root, git, err := Root(dir); err == nil {
				t.Errorf("Root = %q %q, looked at", root, git)
			}
		})
	}
	repotest.Judged(t, true)
	if _, _, err := Root(main); err != nil {
		t.Errorf("the repository itself: %v", err)
	}
}
