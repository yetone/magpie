package provider

import (
	"context"
	"log"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/claudecode"
)

// Claude Code for an account that never ran its sign-in.
//
// A Claude account added by setup-token or imported from a file is never
// signed in through Claude Code, and so nothing downloaded Claude Code for
// it: in magpie's Docker image, which has none, its requests failed with
// "Claude Code is not installed … `magpie claude-code install`", a command
// to type into the container (Alex on Discord). Adding such an account in
// the browser UI, and a request or test for a Claude account, start
// magpie's download instead (downloadClaudeCode: Anthropic's own build,
// checked against its manifest, kept in magpie's cache and kept current by
// claudecode.KeepCurrent). A sign-in that finds Claude Code missing waits
// for the same download, never a second one into the same folder.

// claudeCodeRun is one download of Claude Code.
type claudeCodeRun struct {
	done chan struct{} // closed when it ended
	err  error         // set before done is closed
	at   time.Time     // when it ended
}

var claudeCodeFetch struct {
	sync.Mutex
	run *claudeCodeRun // the last one started
}

// claudeCodeRetry is how long FetchClaudeCode starts no other download
// after one ended: a download that failed (downloads.claude.ai not
// reachable from here) isn't started again for every request. A sign-in
// starts one at once. A var for tests.
var claudeCodeRetry = 10 * time.Minute

// startClaudeCode is the download under way, started when none is. It
// isn't bound by the asker's context: a sign-in given up, or a request
// answered, leaves it to finish for the next.
func startClaudeCode() *claudeCodeRun {
	claudeCodeFetch.Lock()
	defer claudeCodeFetch.Unlock()
	if r := claudeCodeFetch.run; r != nil && !claudeCodeEnded(r) {
		return r
	}
	r := &claudeCodeRun{done: make(chan struct{})}
	claudeCodeFetch.run = r
	// read here, not in the goroutine: a test puts its own back when it
	// ends
	download := downloadClaudeCode
	go func() {
		log.Print("Claude Code: magpie is downloading Anthropic's build for a Claude account")
		err := download(context.Background())
		if err != nil {
			log.Printf("Claude Code: magpie's download failed: %v", err)
		} else {
			log.Print("Claude Code: magpie's download is in place")
		}
		r.err, r.at = err, time.Now()
		close(r.done)
	}()
	return r
}

func claudeCodeEnded(r *claudeCodeRun) bool {
	select {
	case <-r.done:
		return true
	default:
		return false
	}
}

// fetchClaudeCode is Claude Code's installer for its sign-in (cliFor): the
// download under way, or a new one, waited for until ctx ends. A sign-in
// that found Claude Code missing while a download ran may get here after
// it ended: then Claude Code is here, and nothing is downloaded again.
func fetchClaudeCode(ctx context.Context) error {
	if _, ok := findClaudeCLI(); ok {
		return nil
	}
	if claudecode.DownloadOff() {
		return claudecode.ErrDownloadOff
	}
	r := startClaudeCode()
	select {
	case <-r.done:
		return r.err
	case <-ctx.Done():
		return ctx.Err()
	}
}

// FetchClaudeCode starts magpie's download of Claude Code when this
// computer has none magpie can run, and returns at once. fetching is
// whether one is under way now; err is the last one's failure while
// claudeCodeRetry holds another back, or claudecode.ErrDownloadOff when
// the user turned the download off, which starts none. Both are zero
// when Claude Code is here.
func FetchClaudeCode() (fetching bool, err error) {
	if _, ok := findClaudeCLI(); ok {
		return false, nil
	}
	if claudecode.DownloadOff() {
		return false, claudecode.ErrDownloadOff
	}
	claudeCodeFetch.Lock()
	r := claudeCodeFetch.run
	claudeCodeFetch.Unlock()
	if r != nil {
		if !claudeCodeEnded(r) {
			return true, nil
		}
		if time.Since(r.at) < claudeCodeRetry {
			return false, r.err
		}
	}
	startClaudeCode()
	return true, nil
}
