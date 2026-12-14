package settings

import "testing"

// Whether magpie downloads Claude Code is this computer's own (Alex on
// Discord: off on a desktop, on in Docker): sync, a Restore or a backup
// never turns it off, or on, at another.
func TestClaudeCodeNoDownloadIsThisComputers(t *testing.T) {
	from := Settings{ClaudeCodeNoDownload: true}
	from.KeepOwn(Settings{})
	if from.ClaudeCodeNoDownload {
		t.Fatal("another computer's switch turned the download off here")
	}
	from = Settings{}
	from.KeepOwn(Settings{ClaudeCodeNoDownload: true})
	if !from.ClaudeCodeNoDownload {
		t.Fatal("this computer's own was lost")
	}
}
