package gateway

import (
	"os"

	"github.com/yetone/magpie/internal/appdir"
)

// The user's %TEMP% is in their profile, where no other account may look,
// unless they moved it to a drive (TEMP=D:\Temp): what is made there is
// everyone's, unless it is made otherwise.

// mkWorkDir makes the work folder, for the user alone.
func mkWorkDir(dir string) error { return appdir.MkdirPrivate(dir) }

// ownedByMe says the folder belongs to the user magpie runs as and lets in
// no other account.
func ownedByMe(dir string, _ os.FileInfo) bool { return appdir.OnlyMine(dir) }

// othersCanWrite is false on Windows: Go reports every folder that isn't
// read-only as 0777 there, ACLs not being mode bits; ownedByMe reads them.
func othersCanWrite(os.FileInfo) bool { return false }

// claudeWorkName is the work folder's name in the temp folder. Where that
// one is shared, on a drive, the account's number is in it, as the uid is
// elsewhere: a plain claude-work there was open to every account, which may
// have left a CLAUDE.md or settings with hooks in it, and is not used again.
func claudeWorkName() string {
	if appdir.Shared(os.TempDir()) {
		if id, err := appdir.UserID(); err == nil {
			return "claude-work-" + id
		}
	}
	return "claude-work"
}
