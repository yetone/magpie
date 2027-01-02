package provider

// macOS' `security` can wait without end: with the screen or the login
// keychain locked, in the user's Aqua session, it puts SecurityAgent's
// window up on the locked screen and waits for an answer nobody can give
// (#9846, comicchang: over an hour). A read of Claude Code's sign-in ran
// so under logins.json.lock, which every gateway request takes
// (provider.Accounts), and every request after it stood behind the lock
// until it was stopped with 504. So every `security` magpie runs ends
// after a bound (securityRun), and a read of an item that may be asked
// by a request is run apart from its caller (keychainHeld): the caller
// waits a moment for it, and is told it is still going after that.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/proc"
	"github.com/yetone/magpie/internal/settings"
)

// errKeychainOff is a keychain item left alone because MAGPIE_NO_KEYCHAIN
// is set (settings.KeychainOff): neither read nor written, so what it
// holds is unknown, never "not there".
var errKeychainOff = errors.New("MAGPIE_NO_KEYCHAIN is set: magpie leaves the system keychain alone")

// securityRun runs macOS' `security` with args, ended after wait. A run
// stopped so is errKeychainNoAnswer, wrapping what the run itself came
// to, so keychainDenied and keychainItemMissing still read its exit.
// Neither its output nor its arguments go into the error: both can hold
// a credential.
func securityRun(wait time.Duration, combined bool, args ...string) ([]byte, error) {
	if settings.KeychainOff() {
		return nil, errKeychainOff
	}
	ctx, cancel := context.WithTimeout(context.Background(), wait)
	defer cancel()
	cmd := proc.CommandContext(ctx, "security", args...)
	var out []byte
	var err error
	if combined {
		out, err = proc.CombinedOutputOf(cmd)
	} else {
		out, err = proc.OutputOf(cmd)
	}
	if err != nil && ctx.Err() != nil {
		err = fmt.Errorf("%w (%w)", errKeychainNoAnswer, err)
	}
	return out, err
}

// securityAdd writes secret to the keychain's generic password of service
// and account ("" for whichever the item has), ended after wait, and
// answers what `security` printed, the secret taken out. The command goes
// on `security -i`'s standard input (proc.SecurityLine), never on its
// command line, where any process on the machine reads the secret, a
// sign-in's refresh token among them. A secret that line can't carry
// (over ~4KB, or a control byte) goes another way (securityPutLong).
func securityAdd(wait time.Duration, service, account, secret string) ([]byte, error) {
	if settings.KeychainOff() {
		return nil, errKeychainOff
	}
	ctx, cancel := context.WithTimeout(context.Background(), wait)
	defer cancel()
	line, ok := proc.SecurityLine(securityAddArgs(true, service, account, secret)...)
	if !ok {
		return securityPutLong(ctx, service, account, secret)
	}
	return securityLineRun(ctx, line, secret)
}

// securityAddArgs are `security`'s arguments to add a generic password,
// or with update to write over the one there is.
func securityAddArgs(update bool, service, account, secret string) []string {
	args := []string{"add-generic-password"}
	if update {
		args = append(args, "-U")
	}
	args = append(args, "-s", service)
	if account != "" {
		args = append(args, "-a", account)
	}
	args = append(args, "-w", secret)
	if keychainFile != "" {
		args = append(args, keychainFile)
	}
	return args
}

// securityLineRun runs one line of proc.SecurityLine.
func securityLineRun(ctx context.Context, line, secret string) ([]byte, error) {
	cmd := proc.CommandContext(ctx, "security", "-i")
	cmd.Stdin = strings.NewReader(line)
	return securityOutput(ctx, cmd, true, secret)
}

// securityOutput runs cmd, a `security` that ctx ends, and answers what it
// printed without secret. `security -i` (byLine) exits 0 whatever its
// command came to, and names a failed one on its standard error.
func securityOutput(ctx context.Context, cmd *exec.Cmd, byLine bool, secret string) ([]byte, error) {
	var out, errOut bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errOut
	err := proc.RunOf(cmd)
	if err == nil && byLine && strings.TrimSpace(errOut.String()) != "" {
		err = errors.New("security -i: " + strings.TrimSpace(errOut.String()))
	}
	if err != nil && ctx.Err() != nil {
		err = fmt.Errorf("%w (%w)", errKeychainNoAnswer, err)
	}
	printed := append(out.Bytes(), errOut.Bytes()...)
	if secret != "" {
		printed = bytes.ReplaceAll(printed, []byte(secret), []byte("…"))
	}
	return printed, err
}

// keychainRuns are the reads of keychain items run apart from their
// callers (keychainHeld), by what is run and for whose home, whose login
// keychain `security` reads: one at a time for each, as two would put up
// two prompts. Without the home a test took a read an earlier one had
// left waiting, in another home, for its own (#9878).
var keychainRuns = struct {
	sync.Mutex
	m map[string]*keychainRun
}{m: map[string]*keychainRun{}}

// keychainRun is one such read. out and err are set before done is
// closed; ended is when it ended.
type keychainRun struct {
	done  chan struct{}
	start time.Time
	ended time.Time
	out   []byte
	err   error
}

func (r *keychainRun) over() bool {
	select {
	case <-r.done:
		return true
	default:
		return false
	}
}

// keychainHeld is `security args`, run apart from its caller and ended
// after wait. The caller waits for it until keychainHold after it began:
// one with no prompt is done well within that. After that it is told
// errKeychainWaiting while the run goes on, for the user to answer a
// prompt; what the run gives is handed to the next caller once it has
// ended. A run that got no answer (errKeychainNoAnswer: a locked screen,
// a prompt nobody answered) is not started again for keychainDeniedTTL:
// each would wait as long, and put the prompt up again.
func keychainHeld(wait time.Duration, args ...string) ([]byte, error) {
	if settings.KeychainOff() {
		return nil, errKeychainOff
	}
	home, _ := os.UserHomeDir()
	key := home + "\x00" + strings.Join(args, "\x00")
	keychainRuns.Lock()
	r := keychainRuns.m[key]
	if r != nil && r.over() {
		switch {
		case errors.Is(r.err, errKeychainNoAnswer) && time.Since(r.ended) < keychainDeniedTTL:
			keychainRuns.Unlock()
			return nil, r.err
		case time.Since(r.ended) >= keychainAsk:
			// answered so long ago that the item may have changed since
			r = nil
		}
	}
	if r == nil {
		r = &keychainRun{done: make(chan struct{}), start: time.Now()}
		keychainRuns.m[key] = r
		go r.run(wait, args)
	}
	keychainRuns.Unlock()
	hold := time.NewTimer(max(0, keychainHold-time.Since(r.start)))
	defer hold.Stop()
	select {
	case <-r.done:
	case <-hold.C:
		if !r.over() {
			return nil, errKeychainWaiting
		}
	}
	keychainRuns.Lock()
	// taken: the next caller reads the item again; one that got no
	// answer stays, so that it isn't asked again at once
	if keychainRuns.m[key] == r && !errors.Is(r.err, errKeychainNoAnswer) {
		delete(keychainRuns.m, key)
	}
	keychainRuns.Unlock()
	return r.out, r.err
}

func (r *keychainRun) run(wait time.Duration, args []string) {
	out, err := securityRun(wait, false, args...)
	keychainRuns.Lock()
	r.out, r.err, r.ended = out, err, time.Now()
	keychainRuns.Unlock()
	close(r.done)
}

// forgetKeychainRuns drops each read answered and not handed out yet, so
// the next caller reads the item afresh. One that got no answer is kept
// for its keychainDeniedTTL, as forgetCodexKeychain keeps one: accounts
// are read afresh after many things, and each read would wait as long
// on a locked screen. A run still going goes on.
func forgetKeychainRuns() {
	keychainRuns.Lock()
	defer keychainRuns.Unlock()
	for k, r := range keychainRuns.m {
		if r.over() && !errors.Is(r.err, errKeychainNoAnswer) {
			delete(keychainRuns.m, k)
		}
	}
}
