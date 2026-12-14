package gui

import (
	"encoding/json"
	"net/http"

	"github.com/yetone/magpie/internal/claudecode"
	"github.com/yetone/magpie/internal/settings"
)

// Download Claude Code automatically (Alex on Discord): the Claude
// subscription's Advanced switch, on by default, saved as its opposite
// (settings.ClaudeCodeNoDownload) so a user who never touched it keeps
// the download. Off, magpie downloads no Claude Code and runs only one the
// user installed (claudecode.DownloadOff). The copy magpie downloaded
// before stays until the user deletes it with the editor's button, which
// removes magpie's cache folder and nothing else (claudecode.Remove).
func claudeCodeDownloadRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/settings/claude-code-download", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			On bool `json:"on"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		s, err := settings.LoadChecked()
		if err != nil {
			fail(rw, err)
			return
		}
		s.ClaudeCodeNoDownload = !in.On
		if err := settings.Save(s); err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, settingsState())
	})
	mux.HandleFunc("POST /api/claude-code/remove", func(rw http.ResponseWriter, r *http.Request) {
		if err := claudecode.Remove(); err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, settingsState())
	})
}
