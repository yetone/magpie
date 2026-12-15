package gui

import (
	"encoding/json"
	"net/http"

	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/stats"
)

// The window's privacy notice (coldin04, Lovislexus and niyezaimenglima on
// X): once, to every user, new or upgraded, a quiet card says what magpie
// sends about this computer, with Settings › Privacy's two switches over
// it (noStats, noUsageStats; internal/stats is what they govern). It never
// changes what is sent. pnote.js draws it when /api/state says
// privacyNotice; Got it saves PrivacyNoticeSeen, so it is never shown
// again, a restart included.

// privacyNotice reports whether the window shows the notice: not
// dismissed yet, and something is sent. A build from source sends nothing
// (stats.Sends: not a release), and neither does a magpie the user turned
// the stats off in, by the switch or DO_NOT_TRACK / MAGPIE_NO_STATS; those
// never see it. That is also what keeps it out of the GUI tests: their
// pages answer /api/state without the field, and a test binary is no
// release.
func privacyNotice(s settings.Settings) bool {
	return !s.PrivacyNoticeSeen && stats.Sends(Version)
}

// privacyNoticeRoutes serves the notice's switches and its Got it: the
// same settings as Privacy's rows, each changed alone, under the settings
// file's lock (settings.Edit), and the notice dismissed for good.
func privacyNoticeRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/settings/privacy-notice", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			NoStats      *bool `json:"noStats"`
			NoUsageStats *bool `json:"noUsageStats"`
			Seen         bool  `json:"seen"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(rw, err)
			return
		}
		var now settings.Settings
		err := settings.Edit(func(s *settings.Settings) error {
			if in.NoStats != nil {
				s.NoStats = *in.NoStats
			}
			if in.NoUsageStats != nil {
				s.NoUsageStats = *in.NoUsageStats
			}
			if in.Seen {
				s.PrivacyNoticeSeen = true
			}
			now = *s
			return nil
		})
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, map[string]bool{"noStats": now.NoStats, "noUsageStats": now.NoUsageStats, "privacyNoticeSeen": now.PrivacyNoticeSeen})
	})
}
