package claudecode

import (
	"context"
	"fmt"
	"log"
	"os"
	"time"
)

// When KeepCurrent first looks, and how often after that; vars for tests.
var (
	keepFirst = time.Minute
	keepEvery = 6 * time.Hour
)

// keep is what KeepCurrent reads of the machine; tests stand in for it.
var keep = struct {
	own    func() string
	latest func(context.Context) (Release, error)
}{
	own:    Own,
	latest: Latest,
}

// KeepCurrent keeps the Claude Code magpie downloaded at Claude Code's
// newest release while magpie serves: a minute after it starts and every six
// hours after. Every run magpie starts sets DISABLE_AUTOUPDATER, so nothing
// else updates it, and a container's download (in /config/cache, on the
// volume) would otherwise stay at the version first installed, image
// update after image update (alextjy on Discord). It does nothing when
// magpie downloaded none, when the machine has a Claude Code of its own
// that loads the helper's tap (that one is run, and updates itself), when
// DISABLE_AUTOUPDATER is set for magpie: Claude Code's own way of holding
// a version, or when the user turned magpie's download off (DownloadOff).
// A machine whose own Claude Code doesn't load the tap (2.1.339 and
// later) has one downloaded, which the subscription's runs start
// (ForRuns), even when magpie downloaded none before. The second download,
// for the models Anthropic serves to newer versions only (newer.go), is
// removed once nothing needs it.
func KeepCurrent(ctx context.Context) {
	t := time.NewTimer(keepFirst)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if said, err := keepOnce(ctx); err != nil {
			log.Printf("Claude Code: keeping magpie's download current: %v", err)
		} else if said != "" {
			log.Print(said)
		}
		t.Reset(keepEvery)
	}
}

// keepOnce updates magpie's download when a newer release is out, and says
// what it did ("" for nothing). The version an earlier look replaced goes
// first: no run has been started on it since then. A download that doesn't
// load the helper's tap (preload.go: Claude Code 2.1.339 and later, #9445)
// is listed and replaced by the newest that does, and a newer release that
// doesn't is listed, removed and never downloaded again.
func keepOnce(ctx context.Context) (string, error) {
	if DownloadOff() {
		return "", nil
	}
	path, v := Downloaded()
	mine := keep.own()
	tidyNewer(mine, v)
	if os.Getenv("DISABLE_AUTOUPDATER") != "" {
		return "", nil
	}
	if mine != "" {
		if !ignoresTap(mine) {
			return "", nil
		}
		if path == "" {
			return keepFor(ctx, mine)
		}
	} else if path == "" {
		return "", nil
	}
	prune(v)
	bad := false
	if loads, known := loadsPreload(path); known && !loads {
		refuse(v)
		bad = true
	}
	lctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	r, err := keep.latest(lctx)
	cancel()
	if err != nil {
		return "", err
	}
	if r.Version == v || !bad && !newer(r.Version, v) {
		return "", nil
	}
	// no bound on the whole: a slow download still moving finishes, and
	// one that stops sending is ended by downloadStall (#5572). The old
	// version stays until the next look: a run being started now may have
	// been handed its path
	if _, err := installLoading(ctx, r, nil); err != nil {
		return "", fmt.Errorf("Claude Code %s: %w", r.Version, err)
	}
	_, now := Downloaded()
	switch {
	case bad && now == v:
		return fmt.Sprintf("Claude Code: magpie's download %s doesn't load magpie's tap (#9445), and no release that does could be had, so its replies come whole", v), nil
	case bad:
		return fmt.Sprintf("Claude Code: magpie's download %s doesn't load magpie's tap (#9445), so its replies came whole and safeguards weren't set; it was replaced by %s", v, now), nil
	case now != r.Version:
		return fmt.Sprintf("Claude Code: %s doesn't load magpie's tap (#9445), so magpie's download stays at %s", r.Version, now), nil
	}
	return fmt.Sprintf("Claude Code: magpie's download updated from %s to %s", v, r.Version), nil
}

// keepFor downloads a Claude Code that loads the helper's tap for the
// subscription's runs, as the machine's own at mine doesn't (ForRuns), and
// says so.
func keepFor(ctx context.Context, mine string) (string, error) {
	lctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	r, err := keep.latest(lctx)
	cancel()
	if err != nil {
		return "", err
	}
	if _, err := installLoading(ctx, r, nil); err != nil {
		return "", fmt.Errorf("Claude Code %s: %w", r.Version, err)
	}
	if p := loadingDownload(); p != "" {
		_, now := Downloaded()
		return fmt.Sprintf("Claude Code: this machine's own (%s) doesn't load magpie's tap (#9445), so the Claude subscription's replies came whole and auto mode's review never came back; magpie downloaded %s, which its runs start", mine, now), nil
	}
	return fmt.Sprintf("Claude Code: this machine's own (%s) doesn't load magpie's tap (#9445), and no release that does could be had, so the Claude subscription's replies come whole", mine), nil
}
