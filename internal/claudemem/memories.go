package claudemem

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/yetone/magpie/internal/memory"
)

// Agent is the name an imported memory's source gives.
const Agent = "claude-mem"

// kinds are claude-mem's observation types as magpie's kinds: what was
// found or is true of the code is a fact, what was done or decided an
// episode ("what happened or was decided, and when"). A type of another
// mode, or one claude-mem adds later, is a fact.
var kinds = map[string]string{
	"decision":       memory.Episode,
	"bugfix":         memory.Episode,
	"feature":        memory.Episode,
	"change":         memory.Episode,
	"refactor":       memory.Episode,
	"discovery":      memory.Fact,
	"gotcha":         memory.Fact,
	"pattern":        memory.Fact,
	"security_alert": memory.Fact,
	"security_note":  memory.Fact,
	"sensitive":      memory.Fact,
}

// Memories are the store's observations and session summaries as magpie
// memories, each waiting to be reviewed (Candidate) as imported, with the
// time claude-mem saved it. A project's memories go to the project its
// sessions' folders are in, else to the one of known whose name is the
// project's when only one is, else everywhere (tagged with the project's
// name). Each has an id made from what claude-mem holds, so a second
// import names the same memories (memory.Import skips them). A row with
// no text is left out. The projects the memories are kept for are
// returned too.
func Memories(s *Store, known map[string]*memory.Project) ([]*memory.Memory, []*memory.Project) {
	scopes := map[string]*memory.Project{}
	var used []*memory.Project
	scopeOf := func(name string) (*memory.Project, bool) {
		if p, ok := scopes[name]; ok {
			return p, p != nil
		}
		p := projectOf(name, s.Folders[name], known)
		scopes[name] = p
		if p != nil {
			used = append(used, p)
		}
		return p, p != nil
	}
	var out []*memory.Memory
	add := func(key, project, kind, session, text string, tags []string, at time.Time) {
		text = cut(strings.TrimSpace(text))
		if text == "" {
			return
		}
		m := &memory.Memory{
			ID:     id(key, text),
			Text:   text,
			Kind:   kind,
			Scope:  memory.Global,
			Origin: memory.FromImported,
			Status: memory.Candidate,
			Tags:   tags,
		}
		if p, ok := scopeOf(project); ok {
			m.Scope = memory.ScopeOf(p)
		} else if project != "" {
			m.Tags = append(m.Tags, project)
		}
		m.Tags = memory.CleanTags(m.Tags)
		m.Created, m.Updated = at, at
		m.Sources = []memory.Source{{Agent: Agent, Session: session, File: s.Path, At: at}}
		out = append(out, m)
	}
	for _, o := range s.Observations {
		kind := kinds[strings.ToLower(o.Type)]
		if kind == "" {
			kind = memory.Fact
		}
		add(rowKey("observation", o.Project, o.Created), projectName(o.Project, o.Merged), kind, o.Session, observationText(o), []string{Agent, o.Type}, o.Created)
	}
	for _, m := range s.Summaries {
		add(rowKey("summary", m.Project, m.Created), projectName(m.Project, m.Merged), memory.Episode, m.Session, summaryText(m), []string{Agent, "summary"}, m.Created)
	}
	return out, used
}

// rowKey is what names a row beside its text: its table, the project it
// was saved under (a later merge doesn't make it another memory) and when.
func rowKey(table, project string, at time.Time) string {
	return table + "\x00" + project + "\x00" + strconv.FormatInt(at.UnixMilli(), 10)
}

// projectName is the project a row is in now: the one it was merged into,
// else its own.
func projectName(project, merged string) string {
	if strings.TrimSpace(merged) != "" {
		return strings.TrimSpace(merged)
	}
	return strings.TrimSpace(project)
}

// projectOf is the magpie project of claude-mem's project name: the one a
// folder its sessions ran in belongs to, the newest folder still there
// first; else the one known project of that name (by its name, or its
// key's last part for an owner/repo slug); else nil.
func projectOf(name string, folders []string, known map[string]*memory.Project) *memory.Project {
	if name == "" || name == "unknown-project" {
		return nil
	}
	for _, d := range folders {
		if fi, err := os.Stat(d); err == nil && fi.IsDir() {
			if p := memory.ProjectOf(d); p != nil {
				return p
			}
		}
	}
	var found *memory.Project
	for key, p := range known {
		if strings.EqualFold(p.Name, name) || strings.EqualFold(key, name) || strings.HasSuffix(strings.ToLower(key), "/"+strings.ToLower(name)) {
			if found != nil {
				return nil
			}
			found = p
		}
	}
	return found
}

// observationText is an observation as one memory: its title, then its
// narrative, else its facts, else its subtitle. A row from before v21 has
// its text only.
func observationText(o Observation) string {
	title := strings.TrimSpace(o.Title)
	var body string
	switch {
	case strings.TrimSpace(o.Narrative) != "":
		body = strings.TrimSpace(o.Narrative)
	case len(o.Facts) > 0:
		body = "- " + strings.Join(o.Facts, "\n- ")
	case strings.TrimSpace(o.Subtitle) != "" && strings.TrimSpace(o.Subtitle) != title:
		body = strings.TrimSpace(o.Subtitle)
	}
	switch {
	case title == "" && body == "":
		return o.Text
	case title == "":
		return body
	case body == "":
		return title
	}
	return title + "\n" + body
}

// summaryText is a session's summary as one memory: what was asked, then
// what was learned and done, then its notes. What was looked into and the
// next steps were of that session only.
func summaryText(m Summary) string {
	var parts []string
	for _, p := range []string{m.Request, m.Learned, m.Completed, m.Notes} {
		if p = strings.TrimSpace(p); p != "" {
			parts = append(parts, p)
		}
	}
	return strings.Join(parts, "\n")
}

// cut keeps a text to memory.MaxText characters.
func cut(s string) string {
	if utf8.RuneCountInString(s) <= memory.MaxText {
		return s
	}
	r := []rune(s)
	return strings.TrimSpace(string(r[:memory.MaxText-1])) + "…"
}

// id is a memory's id made from the row it was read from: the same row
// read again, by this computer or another, is the same memory.
func id(key, text string) string {
	h := sha256.Sum256([]byte("claude-mem\x00" + key + "\x00" + text))
	return "m_cm" + hex.EncodeToString(h[:8])
}
