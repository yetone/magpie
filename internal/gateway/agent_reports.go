package gateway

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// Agents another computer's magpie reports (#8318, phase 2;
// AGI_on_the_way on X, wangtx-wtx: one gateway for 6 servers and 20 agent
// configs). A magpie that has this one as a Remote magpie, with its
// switch on, posts provider.RemoteAgentReportPath with its gateway key:
// its name, the account it runs as and each connected agent with the
// model it is set to. They are kept in remote-devices.json for the Agents
// page (ReportedDevices); nothing is told back, and nothing on that
// computer is changed from here.
//
//   - Asked as AgentConfigPath is: a gateway key, from this computer too;
//     no web page; a loopback request under this computer's name alone;
//     from another machine only while magpie is shared. A read-only key is
//     refused by readOnlyGuard. A key held to a budget, models or accounts
//     may report: it is told nothing.
//   - A report is kept under the hash of its key's id and a secret the
//     other computer keeps (ReportedDevice.ID), so another computer, with
//     the same key too, can't write over or remove it, and the secret is
//     neither kept nor shown here.
//   - A computer not heard from in reportKeep is dropped; one key keeps
//     reportsPerKey computers at most, and the file reportsMost, the one
//     heard from longest ago going first.

// reportBodyMost is the largest report read.
const reportBodyMost = 64 << 10

const (
	reportKeep    = 30 * 24 * time.Hour
	reportsPerKey = 64
	reportsMost   = 512
	reportAgents  = 64
)

// ReportedDevice is one computer's last report.
type ReportedDevice struct {
	// ID tells the computer apart: its key's and secret's hash
	ID      string                   `json:"id"`
	KeyID   string                   `json:"keyId"`
	KeyName string                   `json:"keyName,omitempty"`
	Device  string                   `json:"device"`
	User    string                   `json:"user,omitempty"`
	OS      string                   `json:"os,omitempty"`
	Version string                   `json:"version,omitempty"`
	At      time.Time                `json:"at"`
	Agents  []provider.ReportedAgent `json:"agents"`
}

type reportsFile struct {
	Devices []ReportedDevice `json:"devices"`
}

func reportsPath() string { return filepath.Join(settings.Dir(), "remote-devices.json") }

// reports is the file's lock in this process and its last good read: a
// file that can't be parsed is never taken for none, and is written over
// from what was read before (each computer tells it all again within
// minutes).
var reports struct {
	sync.Mutex
	last []ReportedDevice
}

// reportID is the name a report is kept under.
func reportID(keyID, secret string) string {
	h := sha256.Sum256([]byte("magpie agent report\x00" + keyID + "\x00" + secret))
	return hex.EncodeToString(h[:10])
}

// readReports reads the file: none is no computers, one that can't be
// read or parsed an error.
func readReports() ([]ReportedDevice, error) {
	b, err := os.ReadFile(reportsPath())
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var f reportsFile
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, err
	}
	return f.Devices, nil
}

// ReportedDevices are the computers that reported in the last reportKeep,
// the one heard from last first; an error when the file can't be read.
func ReportedDevices(now time.Time) ([]ReportedDevice, error) {
	list, err := readReports()
	if err != nil {
		return nil, err
	}
	out := make([]ReportedDevice, 0, len(list))
	for _, d := range list {
		if now.Sub(d.At) < reportKeep {
			out = append(out, d)
		}
	}
	slices.SortStableFunc(out, func(a, b ReportedDevice) int { return b.At.Compare(a.At) })
	return out, nil
}

// cleanReport is s with no control characters, trimmed, at most n runes.
func cleanReport(s string, n int) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == ' ' || r == ' ' {
			return -1
		}
		return r
	}, s)
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > n {
		s = string(r[:n])
	}
	return s
}

// validReportSecret is 64 hex digits, as the reporting magpie makes.
func validReportSecret(s string) bool {
	if len(s) != 64 {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

func (s *Server) agentReport(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Header.Get("Origin") != "" || r.Header.Get("Sec-Fetch-Site") != "" || r.Header.Get("Sec-Fetch-Mode") != "" {
		log.Printf("refused %s %s: agents are reported by magpie, not web pages (Origin %q)", r.Method, r.URL.Path, r.Header.Get("Origin"))
		adminRefuse(w, http.StatusForbidden, "agent_report_browser_refused", "another computer's agents are reported by its magpie, not by a web page: a request that carries Origin or Sec-Fetch headers is refused, with a key or without")
		return
	}
	who := access.Caller(r.Context())
	if who.KeyID == "" {
		adminRefuse(w, http.StatusUnauthorized, "agent_report_key_required", "reporting a computer's agents needs a gateway key, even from this computer: send it as Authorization: Bearer <key>")
		return
	}
	if local(r) {
		if !ownHost(r.Host) {
			log.Printf("refused %s %s: reached loopback as %q", r.Method, r.URL.Path, r.Host)
			adminRefuse(w, http.StatusForbidden, "agent_report_host_refused", "magpie takes no report of agents that reached this computer under the name "+r.Host+": call it as localhost or 127.0.0.1")
			return
		}
	} else if !sharedWith(r) {
		adminRefuse(w, http.StatusForbidden, "agent_report_not_shared", "magpie takes another machine's agents only when magpie is shared on the local network (Settings → Network and sharing → Share on local network) and the request carries its API key")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, reportBodyMost))
	if err != nil {
		adminRefuse(w, http.StatusRequestEntityTooLarge, "agent_report_too_large", "the report is larger than a computer's agents are")
		return
	}
	var in provider.AgentReport
	if err := json.Unmarshal(body, &in); err != nil {
		adminRefuse(w, http.StatusBadRequest, "agent_report_bad", "the report isn't JSON magpie reads: "+err.Error())
		return
	}
	if !validReportSecret(in.ID) {
		adminRefuse(w, http.StatusBadRequest, "agent_report_bad", "the report has no id of its computer's")
		return
	}
	id := reportID(who.KeyID, in.ID)
	if in.Off {
		if err := keepReport(id, nil, time.Now()); err != nil {
			log.Printf("agent report: %v", err)
			adminRefuse(w, http.StatusInternalServerError, "agent_report_unsaved", "the report couldn't be saved")
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	d := ReportedDevice{ID: id, KeyID: who.KeyID, KeyName: who.KeyName,
		Device: cleanReport(in.Device, 100), User: cleanReport(in.User, 100), OS: cleanReport(in.OS, 20), Version: cleanReport(in.Version, 40),
		Agents: []provider.ReportedAgent{}}
	if d.Device == "" {
		adminRefuse(w, http.StatusBadRequest, "agent_report_bad", "the report doesn't name its computer")
		return
	}
	if len(in.Agents) > reportAgents {
		in.Agents = in.Agents[:reportAgents]
	}
	for _, a := range in.Agents {
		a = provider.ReportedAgent{Agent: cleanReport(a.Agent, 64), Model: cleanReport(a.Model, 200), Remote: a.Remote, Effort: cleanReport(a.Effort, 40)}
		if a.Agent != "" {
			d.Agents = append(d.Agents, a)
		}
	}
	if err := keepReport(id, &d, time.Now()); err != nil {
		log.Printf("agent report: %v", err)
		adminRefuse(w, http.StatusInternalServerError, "agent_report_unsaved", "the report couldn't be saved")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// keepReport writes d as the computer id's report, or forgets it when d
// is nil, and drops what is past reportKeep or over the limits.
func keepReport(id string, d *ReportedDevice, now time.Time) error {
	reports.Lock()
	defer reports.Unlock()
	list, err := readReports()
	if err != nil {
		log.Printf("agent report: %s can't be read (%v): written from the last good read", reportsPath(), err)
		list = slices.Clone(reports.last)
	}
	had := slices.ContainsFunc(list, func(x ReportedDevice) bool { return x.ID == id })
	list = slices.DeleteFunc(list, func(x ReportedDevice) bool { return x.ID == id || now.Sub(x.At) >= reportKeep })
	if d != nil {
		d.At = now
		if !had {
			log.Printf("agent report: %s (%s) reports its agents with gateway key %q", d.Device, d.ID, d.KeyName)
		}
		list = append(list, *d)
		// the one heard from longest ago goes first, of its key and of all
		slices.SortStableFunc(list, func(a, b ReportedDevice) int { return b.At.Compare(a.At) })
		n := 0
		list = slices.DeleteFunc(list, func(x ReportedDevice) bool {
			if x.KeyID != d.KeyID {
				return false
			}
			n++
			return n > reportsPerKey
		})
		if len(list) > reportsMost {
			list = list[:reportsMost]
		}
	} else if !had && err == nil {
		return nil
	}
	b, err := json.MarshalIndent(reportsFile{Devices: list}, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(reportsPath()), 0o700); err != nil {
		return err
	}
	if err := edit.WriteAtomic(reportsPath(), b); err != nil {
		return err
	}
	os.Chmod(reportsPath(), 0o600)
	reports.last = list
	return nil
}
