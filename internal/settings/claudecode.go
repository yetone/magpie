package settings

import (
	"os"

	"github.com/yetone/magpie/internal/filememo"
)

// ClaudeCodeDownloadOff is whether magpie leaves Claude Code undownloaded
// (ClaudeCodeNoDownload): it then downloads none, keeps none current and
// runs only one the user installed. A settings file that can't be read,
// with no good generation to read instead, is unknown, and an unknown
// answer downloads nothing: the user may have turned it off, and 240 MB
// they said no to is not undone by a later read.
func ClaudeCodeDownloadOff() bool {
	fileMu.RLock()
	defer fileMu.RUnlock()
	off, err := filememo.Read("settings:claude-code-no-download", Path(), func(b []byte) (bool, error) {
		s, err := parse(b)
		return s.ClaudeCodeNoDownload, err
	})
	if err == nil {
		return off
	}
	if os.IsNotExist(err) {
		return false
	}
	s, err := loadChecked()
	return err != nil || s.ClaudeCodeNoDownload
}
