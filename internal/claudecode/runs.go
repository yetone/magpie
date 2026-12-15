package claudecode

// The Claude subscription's runs need the helper's tap (preload.go): with
// none, a reply is told whole once it ends, and auto mode's review never
// comes back to the client. Anthropic answers the review on its stream,
// in the message_delta's safeguard_results, which only the tap copies; the
// transcript's message doesn't carry it, so Claude Code as a client finds
// a reply with no result, turns the server's check off for the session
// and classifies locally ("Auto mode server: Disabled (no result came
// back)", 時壹 on Discord). A machine's own Claude Code updates itself
// and is past 2.1.339 by now, so on most machines the run was one that
// loads no tap. ForRuns runs magpie's download in its place, which
// KeepCurrent keeps at a release that loads it.

// ForRuns is the Claude Code the Claude subscription's runs start: the
// machine's own (Own), unless it is known not to load the helper's tap
// and magpie may download one that does; then the one magpie downloaded,
// while it loads the tap. With none downloaded yet, or downloading
// turned off, it is Find's: the user's own, whose replies come whole.
// The interactive Claude Code a user starts, and the sign-in, run Find's.
func ForRuns() string {
	mine := Own()
	if mine == "" || DownloadOff() || !ignoresTap(mine) {
		return Find()
	}
	if p := loadingDownload(); p != "" {
		return p
	}
	return mine
}

// ignoresTap is whether the Claude Code at path is known not to load the
// helper's tap. Only a version read where it is installed, running
// nothing, and newer than lastLoading is asked (loadsPreload runs it
// --version, once per build): one that can't be read is unknown, and not
// run for it, as Own doesn't run one whose version it can't read. A
// version found not to load it is listed (refuse), so Latest names
// lastLoading, not the release the user's own already is.
func ignoresTap(path string) bool {
	v := semverOf(own.read(path))
	if v == "" || !newer(v, lastLoading) {
		return false
	}
	if loads, known := loadsPreload(path); !known || loads {
		return false
	}
	refuse(v)
	return true
}

// loadingDownload is the Claude Code magpie downloaded when it loads the
// tap, "" when there is none such. A download made before builds were
// asked (#9445) is asked here, and listed when it doesn't.
func loadingDownload() string {
	p, v := Downloaded()
	if p == "" || isRefused(v) {
		return ""
	}
	if loads, known := loadsPreload(p); known && !loads {
		refuse(v)
		return ""
	}
	return p
}
