package gateway

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/yetone/magpie/internal/artifact"
)

// capsLine says what a version's page may do beyond static HTML, or ""
// when it declares nothing.
func capsLine(v *artifact.Version) string {
	if v == nil || len(v.Capabilities) == 0 {
		return ""
	}
	names := make([]string, 0, len(v.Capabilities))
	for name := range v.Capabilities {
		names = append(names, name)
	}
	sort.Strings(names)
	var unserved []string
	for _, name := range names {
		if !slices.Contains(artifact.ServedCaps, name) {
			unserved = append(unserved, name)
		}
	}
	l := "capabilities: " + strings.Join(names, ", ")
	if len(unserved) > 0 {
		l += " (" + strings.Join(unserved, ", ") + " resolve null here)"
	}
	return l
}

const artifactDataActions = "get, list, query, set, update, str_replace, delete, batch or profiles"

// artifactData is artifact_data: the agent reaching the artifact's store,
// where it reads and writes everything (Viewer.Agent), or simulates a
// viewer's access rules with as_level ("view", "interact", "admin", "owner").
func artifactData(c *artifactCaller, a artifactArgs) (string, error) {
	art, _, err := artifactNamed(artifactArgs{ID: a.ID})
	if err != nil {
		return "", err
	}
	viewer := artifact.Viewer{Agent: true}
	if lvlName := strings.TrimSpace(a.AsLevel); lvlName != "" {
		lvl, ok := artifact.ParseLevel(lvlName)
		if !ok {
			return "", fmt.Errorf("as_level %q isn't a level: use view, interact, admin or owner", a.AsLevel)
		}
		uid := strings.TrimSpace(a.AsUser)
		if uid == "" {
			if local, lerr := artifact.LocalViewer(); lerr == nil {
				uid = local.ID
			}
		}
		viewer = artifact.Viewer{ID: uid, Level: lvl, Agent: false}
		if lvl == artifact.LevelView && slices.Contains([]string{"set", "update", "str_replace", "delete", "batch"}, a.Action) {
			return "", errors.New("nothing can be written at as_level 'view', your own data/users subtree included, so nothing was sent. Omit as_level to write as yourself, or pass 'interact' or 'admin' to check what that level can write")
		}
	}
	db, err := artifact.OpenDB(art.ID, 0, viewer)
	if err != nil {
		return "", err
	}
	show := func(v any) (string, error) {
		b, err := json.MarshalIndent(v, "", "  ")
		return string(b), err
	}
	// a write to a page that doesn't read it yet says so
	note := ""
	if !art.Latest().Capabilities.Has("db") {
		note = "\n(The page doesn't declare db, so it doesn't read this yet: publish it with capabilities {\"db\": {}}.)"
	}
	wrote := func(what string) (string, error) { return what + note, nil }

	var outDir string
	if strings.TrimSpace(a.OutDir) != "" {
		if c == nil || c.away() {
			return "", errors.New("out_dir writes files on magpie's computer and is not available to remote callers")
		}
		outDir, err = resolveWritableDir(c, a.OutDir)
		if err != nil {
			return "", err
		}
	}

	writeOutDocs := func(docs []*artifact.Doc) ([]string, error) {
		written := make([]string, 0, len(docs))
		for _, d := range docs {
			if d == nil {
				continue
			}
			rel := filepath.FromSlash(d.Path) + ".json"
			dst := filepath.Join(outDir, rel)
			if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
				return nil, err
			}
			b, err := json.MarshalIndent(d, "", "  ")
			if err != nil {
				return nil, err
			}
			if err := os.WriteFile(dst, b, 0o600); err != nil {
				return nil, err
			}
			written = append(written, dst)
		}
		return written, nil
	}

	switch a.Action {
	case "profiles":
		local, err := artifact.LocalViewer()
		if err != nil {
			return "", err
		}
		want := map[string]bool{}
		for _, id := range a.UserIDs {
			if id = strings.TrimSpace(id); id != "" {
				want[id] = true
			}
		}
		profiles := map[string]any{}
		if len(want) == 0 || want[local.ID] {
			profiles[local.ID] = map[string]any{
				"id":      local.ID,
				"name":    "",
				"isOwner": true,
				"isMe":    true,
			}
		}
		if ts, terr := artifact.Threads(art.ID); terr == nil {
			for _, th := range ts {
				for _, cm := range th.Comments {
					uid := cm.Author
					if uid == "" || profiles[uid] != nil {
						continue
					}
					if len(want) == 0 || want[uid] {
						profiles[uid] = map[string]any{
							"id":      uid,
							"name":    "",
							"isOwner": uid == local.ID,
							"isMe":    uid == local.ID,
						}
					}
				}
			}
		}
		return show(map[string]any{"profiles": profiles})

	case "get":
		d, err := db.Get(a.Path)
		if err != nil {
			return "", err
		}
		if d == nil {
			return fmt.Sprintf("There is no document at %s.", a.Path) + note, nil
		}
		if outDir != "" {
			files, err := writeOutDocs([]*artifact.Doc{d})
			if err != nil {
				return "", err
			}
			return show(map[string]any{"written": files, "version": d.Version})
		}
		return show(d)

	case "list":
		if strings.Trim(a.Path, "/") == "" {
			cs, err := artifact.Collections(art.ID)
			if err != nil {
				return "", err
			}
			if len(cs) == 0 {
				return "The data is empty." + note, nil
			}
			docs, size, _ := artifact.Stats(art.ID)
			out, err := show(map[string]any{"collections": cs, "documents": docs, "bytes": size})
			return out + note, err
		}
		docs, next, err := db.RunPage(artifact.Query{Collection: a.Path, Limit: int(a.Limit), Cursor: a.Cursor})
		if err != nil {
			return "", err
		}
		if outDir != "" {
			files, err := writeOutDocs(docs)
			if err != nil {
				return "", err
			}
			res := map[string]any{"count": len(docs), "written": files}
			if next != "" {
				res["next_cursor"] = next
			}
			return show(res)
		}
		res := map[string]any{"docs": docs}
		if next != "" {
			res["next_cursor"] = next
		}
		return show(res)

	case "query":
		docs, next, err := db.RunPage(artifact.Query{Collection: a.Path, Where: a.Where, OrderBy: a.OrderBy, Desc: a.Desc, Limit: int(a.Limit), Cursor: a.Cursor})
		if err != nil {
			return "", err
		}
		if outDir != "" {
			files, err := writeOutDocs(docs)
			if err != nil {
				return "", err
			}
			res := map[string]any{"count": len(docs), "written": files}
			if next != "" {
				res["next_cursor"] = next
			}
			return show(res)
		}
		res := map[string]any{"docs": docs}
		if next != "" {
			res["next_cursor"] = next
		}
		return show(res)

	case "set", "update":
		raw := a.Data
		if strings.TrimSpace(a.FilePath) != "" {
			if len(bytes.TrimSpace(raw)) > 0 && string(bytes.TrimSpace(raw)) != "null" {
				return "", errors.New("give data or file_path, not both")
			}
			if c == nil {
				return "", errors.New("file_path requires a local caller")
			}
			b, err := c.readLocal(a.FilePath, 1<<20)
			if err != nil {
				return "", err
			}
			raw = b
		}
		m, err := docBody(raw)
		if err != nil {
			return "", err
		}
		if err := db.Batch([]artifact.Op{{Op: a.Action, Path: a.Path, Data: m, IfVersion: a.IfVersion}}); err != nil {
			return "", err
		}
		return wrote(fmt.Sprintf("Wrote %s; open views of the page show it now.", a.Path))

	case "str_replace":
		if a.OldStr == nil || a.NewStr == nil {
			return "", errors.New("give old_str and new_str")
		}
		d, err := db.Get(a.Path)
		if err != nil {
			return "", err
		}
		if d == nil {
			return "", fmt.Errorf("there is no document at %s", a.Path)
		}
		if a.IfVersion != nil && d.Version != *a.IfVersion {
			return "", &artifact.DBError{Code: "conflict", Message: fmt.Sprintf("%s is at version %d (if_version was %d)", a.Path, d.Version, *a.IfVersion)}
		}
		was, err := json.MarshalIndent(d.Data, "", "  ")
		if err != nil {
			return "", err
		}
		switch n := strings.Count(string(was), *a.OldStr); {
		case *a.OldStr == "" || n == 0:
			return "", fmt.Errorf("old_str isn't in %s's JSON (get shows it)", a.Path)
		case n > 1:
			return "", fmt.Errorf("old_str is in %s's JSON %d times: give more of it, so it is there once", a.Path, n)
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(strings.Replace(string(was), *a.OldStr, *a.NewStr, 1)), &m); err != nil || m == nil {
			return "", fmt.Errorf("with that replaced, %s's body isn't a JSON object", a.Path)
		}
		ver := d.Version
		if err := db.Batch([]artifact.Op{{Op: "set", Path: a.Path, Data: m, IfVersion: &ver}}); err != nil {
			return "", err
		}
		return wrote(fmt.Sprintf("Wrote %s; open views of the page show it now.", a.Path))

	case "delete":
		if err := db.Batch([]artifact.Op{{Op: "delete", Path: a.Path, IfVersion: a.IfVersion}}); err != nil {
			return "", err
		}
		return wrote(fmt.Sprintf("Deleted %s.", a.Path))

	case "batch":
		ops := a.Ops
		if strings.TrimSpace(a.FilePath) != "" {
			if len(ops) > 0 {
				return "", errors.New("give ops or file_path, not both")
			}
			if c == nil {
				return "", errors.New("file_path requires a local caller")
			}
			b, err := c.readLocal(a.FilePath, 16<<20)
			if err != nil {
				return "", err
			}
			if err := json.Unmarshal(b, &ops); err != nil {
				var wrap struct {
					Ops []artifact.Op `json:"ops"`
				}
				if err2 := json.Unmarshal(b, &wrap); err2 != nil || len(wrap.Ops) == 0 {
					return "", fmt.Errorf("%s must contain a JSON array of ops (or {\"ops\": [...]}): %v", a.FilePath, err)
				}
				ops = wrap.Ops
			}
		}
		if len(ops) == 0 {
			return "", errors.New("give ops: the writes, each {op, path, data, if_version?}")
		}
		if err := db.Batch(ops); err != nil {
			return "", err
		}
		return wrote(fmt.Sprintf("Made %d writes; open views of the page show them now.", len(ops)))

	case "":
		return "", errors.New("give action: " + artifactDataActions)
	}
	return "", fmt.Errorf("%q isn't an action: %s", a.Action, artifactDataActions)
}

// docBody is a set's or update's data: a JSON object.
func docBody(raw json.RawMessage) (map[string]any, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || string(raw) == "null" {
		return nil, errors.New("give data: the document's body, a JSON object")
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil || m == nil {
		return nil, errors.New("data is a JSON object: a document's body")
	}
	return m, nil
}
