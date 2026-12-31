package memory

import (
	"github.com/yetone/magpie/internal/gitdir"
	"github.com/yetone/magpie/internal/gitrepo"
)

// ProjectOf is the project a folder belongs to (gitdir.ProjectOf): nil for
// no folder.
func ProjectOf(dir string) *Project { return gitdir.ProjectOf(dir) }

// RemoteKey is a git remote's address as a project key (gitrepo.RemoteKey).
func RemoteKey(u string) string { return gitrepo.RemoteKey(u) }

// ScopeOf is the scope of a project's memories.
func ScopeOf(p *Project) string {
	if p == nil || p.Key == "" {
		return ""
	}
	return "project:" + p.Key
}
