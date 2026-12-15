package agent

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
)

// This computer's agents, told to a Remote magpie (#8318, phase 2;
// AGI_on_the_way on X, wangtx-wtx: one gateway for 6 servers and 20 agent
// configs, and no place that said which server's agent was set to what,
// or whether a change made on a server took). The remote's editor, under
// Advanced, has a switch, off by default and kept on this computer alone
// (reportKey). While it is on, this computer tells that magpie, with the
// key it was added with, its name (the one its calls carry as Via), the
// account magpie runs as, and each connected agent with the model it is
// set to (provider.SendAgentReport): the remote's Agents page lists them.
//
//   - It goes out from here, on the follow loop, so a server behind NAT or
//     in a container needs no port open; the remote is asked nothing back
//     and changes nothing here.
//   - A secret of this computer's own (reportSecret, a file sync and
//     profiles don't carry) names it there, so two computers of one name,
//     or with one key, stay two, and one can't write over the other.
//   - It is told again within reportEvery of a change, else every
//     reportBeat, so the remote's "Reported" says it is still there.
//   - Switching it off tells the remote to forget this computer.

func reportKey(provider string) string { return "remote." + provider + ".reportAgents" }

// reportEvery is how often what would be told is looked at again;
// reportBeat how often it is told when nothing changed.
const (
	reportEvery = time.Minute
	reportBeat  = 5 * time.Minute
)

// ReportsAgents reports, by Remote magpie id, whose switch is on.
func ReportsAgents() map[string]bool {
	out := map[string]bool{}
	const pre, suf = "remote.", ".reportAgents"
	for k, v := range stashShared() {
		if v == "1" && strings.HasPrefix(k, pre) && strings.HasSuffix(k, suf) && len(k) > len(pre)+len(suf) {
			out[k[len(pre):len(k)-len(suf)]] = true
		}
	}
	return out
}

// SetReportAgents turns the switch of the Remote magpie id on or off. On,
// the next report isn't waited for; off, the remote is told to forget this
// computer, without waiting (best effort: a remote that can't be reached
// lets it go after its own time).
func SetReportAgents(id string, on bool) {
	setReportSwitch(id, on)
	if on {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), provider.RemoteAgentReportWait)
		defer cancel()
		if err := forgetReported(ctx, id); err != nil {
			log.Printf("agent: telling %s to forget this computer: %v", id, err)
		}
	}()
}

// StopReportingAgents turns the switch of the Remote magpie id off and
// waits for the remote to be told to forget this computer: the CLI's way,
// which would end before a goroutine did.
func StopReportingAgents(ctx context.Context, id string) error {
	setReportSwitch(id, false)
	return forgetReported(ctx, id)
}

func setReportSwitch(id string, on bool) {
	reported.Lock()
	delete(reported.to, id)
	reported.look = time.Time{}
	reported.Unlock()
	if on {
		stash(map[string]string{reportKey(id): "1"})
	} else {
		forget(reportKey(id))
	}
}

// forgetReported tells the Remote magpie id to forget this computer; a
// computer that never reported has nothing to tell.
func forgetReported(ctx context.Context, id string) error {
	secret, err := reportSecret(false)
	if err != nil || secret == "" {
		return err
	}
	return provider.SendAgentReport(ctx, id, provider.AgentReport{ID: secret, Off: true})
}

// reportSecretPath is where this computer's secret for its reports is
// kept: beside providers.json, in no file sync or a profile carries.
func reportSecretPath() string {
	return filepath.Join(filepath.Dir(provider.Path()), "agent-report-id")
}

var secretMu sync.Mutex

// reportSecret is this computer's secret, made when create is set and there
// is none yet. A file that can't be read is an error, never a new secret:
// one made over it would leave this computer's entry on the remote behind
// and start another.
func reportSecret(create bool) (string, error) {
	secretMu.Lock()
	defer secretMu.Unlock()
	path := reportSecretPath()
	b, err := os.ReadFile(path)
	if err == nil {
		s := strings.TrimSpace(string(b))
		if !validSecret(s) {
			return "", errors.New(path + " doesn't hold this computer's id")
		}
		return s, nil
	}
	if !errors.Is(err, fs.ErrNotExist) || !create {
		if errors.Is(err, fs.ErrNotExist) {
			err = nil
		}
		return "", err
	}
	raw := make32()
	if raw == "" {
		return "", errors.New("no randomness for this computer's id")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", err
	}
	if err := edit.WriteAtomic(path, []byte(raw+"\n")); err != nil {
		return "", err
	}
	os.Chmod(path, 0o600)
	// another magpie on this computer may have made one at the same
	// moment: the one in the file is this computer's
	if b, err := os.ReadFile(path); err == nil && validSecret(strings.TrimSpace(string(b))) {
		return strings.TrimSpace(string(b)), nil
	}
	return "", errors.New("couldn't read back " + path)
}

func make32() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return ""
	}
	return hex.EncodeToString(b)
}

// validSecret is 64 hex digits, as make32 makes.
func validSecret(s string) bool {
	if len(s) != 64 {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

// reported is what was last told each remote, and when.
var reported struct {
	sync.Mutex
	look time.Time
	to   map[string]reportSent
}

type reportSent struct {
	body []byte
	at   time.Time
	// failed: asked again on the next look rather than the beat
	failed bool
}

// ReportAgents tells each Remote magpie whose switch is on this
// computer's agents, when they changed since it was last told or a
// reportBeat has passed; looked at no more than every reportEvery.
func ReportAgents(ctx context.Context) {
	on := ReportsAgents()
	if len(on) == 0 {
		return
	}
	reported.Lock()
	due := time.Since(reported.look) >= reportEvery
	if due {
		reported.look = time.Now()
	}
	reported.Unlock()
	if !due {
		return
	}
	secret, err := reportSecret(true)
	if err != nil {
		log.Printf("agent: this computer's agents aren't told: %v", err)
		return
	}
	as := DetectedIn(All())
	for id := range on {
		// a remote turned off or removed with its switch on is told
		// nothing, and says nothing of it each minute
		if err := tellAgents(ctx, id, secret, as, false); err != nil && !errors.Is(err, provider.ErrNoRemoteMagpie) {
			log.Printf("agent: telling %s this computer's agents: %v", id, err)
		}
	}
}

// ReportAgentsNow tells the Remote magpie id this computer's agents now,
// and says whether it took them.
func ReportAgentsNow(ctx context.Context, id string) error {
	secret, err := reportSecret(true)
	if err != nil {
		return err
	}
	return tellAgents(ctx, id, secret, DetectedIn(All()), true)
}

// tellAgents tells the remote id this computer's agents as as names them,
// unless always is unset and it was told the same within reportBeat.
func tellAgents(ctx context.Context, id, secret string, as []*Agent, always bool) error {
	r := provider.AgentReport{ID: secret, Device: gateway.HostName(), User: osUser(), OS: runtime.GOOS, Version: gateway.Version, Agents: reportedAgents(as, id)}
	body, _ := json.Marshal(r)
	reported.Lock()
	last := reported.to[id]
	reported.Unlock()
	if !always && !last.failed && bytes.Equal(last.body, body) && time.Since(last.at) < reportBeat {
		return nil
	}
	cctx, cancel := context.WithTimeout(ctx, provider.RemoteAgentReportWait)
	err := provider.SendAgentReport(cctx, id, r)
	cancel()
	reported.Lock()
	if reported.to == nil {
		reported.to = map[string]reportSent{}
	}
	reported.to[id] = reportSent{body: body, at: time.Now(), failed: err != nil}
	reported.Unlock()
	return err
}

// reportedAgents is each agent of as connected to magpie here, with the
// model it is set to as the Remote magpie remote names it, when it is one
// of that magpie's, else as this computer does.
func reportedAgents(as []*Agent, remote string) []provider.ReportedAgent {
	out := []provider.ReportedAgent{}
	pre := remote + "/"
	for _, a := range as {
		if a.Native != nil || a.Disconnected() || !a.Wired() {
			continue
		}
		ra := provider.ReportedAgent{Agent: a.ID}
		vals := a.Values()
		if f := modelField(a); f != nil {
			if v := vals[f.Key]; v != "" && v != magpieID {
				ra.Model = v
				for _, o := range f.Options(vals) {
					if o.Value != v {
						continue
					}
					if o.Ref != "" {
						ra.Model = o.Ref
					}
					break
				}
				if rest, ok := strings.CutPrefix(ra.Model, pre); ok && rest != "" {
					ra.Model, ra.Remote = rest, true
				}
			}
		}
		ra.Effort = vals["effort"]
		out = append(out, ra)
	}
	return out
}

// modelField is a's model field: "model", else the first that lists
// models and isn't the user's own setting.
func modelField(a *Agent) *Field {
	var first *Field
	for i := range a.Fields {
		f := &a.Fields[i]
		if f.Own || f.Options == nil {
			continue
		}
		if f.Key == "model" {
			return f
		}
		if first == nil && !f.Quiet {
			first = f
		}
	}
	return first
}

// osUser is the account magpie runs as, without a Windows domain.
func osUser() string {
	u, err := user.Current()
	if err != nil {
		return ""
	}
	name := u.Username
	if i := strings.LastIndexAny(name, `\/`); i >= 0 {
		name = name[i+1:]
	}
	return name
}
