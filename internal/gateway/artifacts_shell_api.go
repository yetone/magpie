package gateway

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/yetone/magpie/internal/artifact"
)

// The viewer shell's management API (<page>/_api/shell, POST): authenticated
// solely by the artifact's ShellToken (never callable from the sandboxed page).
// Serves the viewer shell's source code inspector, HTML/ZIP export, in-viewer
// rename/pin/archive/folder, duplication, deletion, storage stats,
// db/assets clearing, and the shared link with the comments it takes.

const (
	maxShellSourceFileBytes = 512 << 10
	maxShellZipBytes        = 64 << 20
)

type artifactShellCall struct {
	Token          string         `json:"t"`
	Op             string         `json:"op"`
	Version        int            `json:"version,omitempty"`
	CompareVersion int            `json:"compareVersion,omitempty"`
	Format         string         `json:"format,omitempty"` // "html" | "zip"
	What           string         `json:"what,omitempty"`   // "db" | "assets"
	Path           string         `json:"path,omitempty"`
	Query          string         `json:"q,omitempty"`
	Data           map[string]any `json:"data,omitempty"`
	Title          *string        `json:"title,omitempty"`
	Description    *string        `json:"description,omitempty"`
	Folder         *string        `json:"folder,omitempty"`
	Pinned         *bool          `json:"pinned,omitempty"`
	Archived       *bool          `json:"archived,omitempty"`
}

func safeExportFilename(title, ext string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(title) {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
			b.WriteRune(r)
		case r == ' ':
			b.WriteByte('-')
		}
		if b.Len() >= 60 {
			break
		}
	}
	name := strings.Trim(b.String(), "-_")
	if name == "" {
		name = "artifact"
	}
	return name + "." + ext
}

func (s *Server) artifactShellAction(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	body, err := io.ReadAll(io.LimitReader(r.Body, 64<<10+1))
	if err != nil || len(body) > 64<<10 {
		artifactAPIError(w, http.StatusBadRequest, "invalid", "shell call is at most 64 KiB")
		return
	}
	var c artifactShellCall
	if err := json.Unmarshal(body, &c); err != nil {
		artifactAPIError(w, http.StatusBadRequest, "transform_error", "the call isn't JSON: "+err.Error())
		return
	}
	if !artifactViewerOK(r) {
		artifactAPIError(w, http.StatusForbidden, "unavailable", "shell actions are reached from "+artifactViewerWhere())
		return
	}
	id, refVer, ok := ArtifactRef(r.PathValue("ref"))
	if !ok || strings.Contains(r.PathValue("ref"), "/") {
		artifactAPIError(w, http.StatusNotFound, "not_found", "no such artifact here")
		return
	}
	if !artifact.ShellTokenOK(id, c.Token) {
		artifactAPIError(w, http.StatusForbidden, "not_granted", "only the artifact viewer shell may call this route")
		return
	}
	a, err := artifact.Get(id)
	if err != nil {
		artifactAPIError(w, http.StatusNotFound, "unavailable", "the artifact is gone")
		return
	}
	ver := c.Version
	if ver <= 0 {
		ver = refVer
	}
	v := a.Version(ver)
	if v == nil {
		artifactAPIError(w, http.StatusNotFound, "not_found", "no such version")
		return
	}

	switch c.Op {
	case "source":
		type srcFile struct {
			Path      string `json:"path"`
			Size      int64  `json:"size"`
			Binary    bool   `json:"binary,omitempty"`
			Truncated bool   `json:"truncated,omitempty"`
			Content   string `json:"content,omitempty"`
		}
		names := append([]string{artifact.Page}, v.Files...)
		files := make([]srcFile, 0, len(names))
		for _, name := range names {
			reqName := name
			if reqName == artifact.Page {
				reqName = ""
			}
			p, _, ferr := artifact.File(id, v.N, reqName)
			if ferr != nil {
				continue
			}
			fi, serr := os.Stat(p)
			if serr != nil {
				continue
			}
			sf := srcFile{Path: name, Size: fi.Size()}
			if fi.Size() > maxShellSourceFileBytes {
				sf.Truncated = true
				files = append(files, sf)
				continue
			}
			raw, rerr := os.ReadFile(p)
			if rerr != nil {
				continue
			}
			if !utf8.Valid(raw) || bytes.IndexByte(raw, 0) >= 0 {
				sf.Binary = true
			} else {
				sf.Content = string(raw)
			}
			files = append(files, sf)
		}
		h.Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"version": v.N, "files": files})

	case "export":
		format := strings.ToLower(strings.TrimSpace(c.Format))
		if format == "" {
			format = "html"
		}
		switch format {
		case "html":
			p, _, ferr := artifact.File(id, v.N, "")
			if ferr != nil {
				artifactAPIError(w, http.StatusNotFound, "not_found", ferr.Error())
				return
			}
			raw, rerr := os.ReadFile(p)
			if rerr != nil {
				artifactAPIError(w, http.StatusInternalServerError, "unavailable", rerr.Error())
				return
			}
			fname := safeExportFilename(a.Title, "html")
			h.Set("Content-Type", "application/octet-stream")
			h.Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, fname))
			h.Set("X-Magpie-Filename", fname)
			w.Write(raw)
		case "zip":
			var buf bytes.Buffer
			zw := zip.NewWriter(&buf)
			var total int64
			names := append([]string{artifact.Page}, v.Files...)
			for _, name := range names {
				reqName := name
				if reqName == artifact.Page {
					reqName = ""
				}
				p, _, ferr := artifact.File(id, v.N, reqName)
				if ferr != nil {
					continue
				}
				fi, serr := os.Stat(p)
				if serr != nil || !fi.Mode().IsRegular() {
					continue
				}
				if total+fi.Size() > maxShellZipBytes {
					zw.Close()
					artifactAPIError(w, http.StatusRequestEntityTooLarge, "too_large", "ZIP export is at most 64 MiB")
					return
				}
				raw, rerr := os.ReadFile(p)
				if rerr != nil {
					zw.Close()
					artifactAPIError(w, http.StatusInternalServerError, "unavailable", rerr.Error())
					return
				}
				entry, werr := zw.Create(filepath.ToSlash(name))
				if werr != nil {
					zw.Close()
					artifactAPIError(w, http.StatusInternalServerError, "unavailable", werr.Error())
					return
				}
				if _, werr = entry.Write(raw); werr != nil {
					zw.Close()
					artifactAPIError(w, http.StatusInternalServerError, "unavailable", werr.Error())
					return
				}
				total += int64(len(raw))
			}
			if zerr := zw.Close(); zerr != nil {
				artifactAPIError(w, http.StatusInternalServerError, "unavailable", zerr.Error())
				return
			}
			fname := safeExportFilename(a.Title, "zip")
			h.Set("Content-Type", "application/zip")
			h.Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, fname))
			h.Set("X-Magpie-Filename", fname)
			w.Write(buf.Bytes())
		default:
			artifactAPIError(w, http.StatusBadRequest, "invalid", fmt.Sprintf("unknown export format %q", format))
		}

	case "meta":
		updated, merr := artifact.SetMeta(id, artifact.MetaPatch{
			Title:       c.Title,
			Description: c.Description,
			Folder:      c.Folder,
			Pinned:      c.Pinned,
			Archived:    c.Archived,
		})
		if merr != nil {
			code := "unavailable"
			status := http.StatusInternalServerError
			if errors.Is(merr, artifact.ErrInvalid) {
				code, status = "invalid", http.StatusBadRequest
			}
			artifactAPIError(w, status, code, merr.Error())
			return
		}
		h.Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"title":    updated.Title,
			"folder":   updated.Folder,
			"pinned":   updated.Pinned,
			"archived": updated.Archived,
		})

	case "duplicate":
		dup, derr := artifact.Duplicate(id)
		if derr != nil {
			artifactAPIError(w, http.StatusInternalServerError, "unavailable", derr.Error())
			return
		}
		url := ArtifactLocalURL(dup.ID, 0)
		if sv := signedInViewer(r); sv != nil {
			url = sv.At + dup.ID + "/"
		}
		h.Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"id":    dup.ID,
			"title": dup.Title,
			"url":   url,
		})

	case "delete":
		if derr := artifact.Delete(id); derr != nil && !errors.Is(derr, artifact.ErrNotFound) {
			artifactAPIError(w, http.StatusInternalServerError, "unavailable", derr.Error())
			return
		}
		h.Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"deleted": true})

	case "stats":
		st, serr := artifact.StorageStats(id)
		if serr != nil {
			artifactAPIError(w, http.StatusInternalServerError, "unavailable", serr.Error())
			return
		}
		h.Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"title":    a.Title,
			"folder":   a.Folder,
			"pinned":   a.Pinned,
			"archived": a.Archived,
			"versions": len(a.Versions),
			"stats":    st,
		})

	case "clear":
		switch strings.ToLower(strings.TrimSpace(c.What)) {
		case "db":
			if cerr := artifact.ClearData(id); cerr != nil {
				artifactAPIError(w, http.StatusInternalServerError, "unavailable", cerr.Error())
				return
			}
		case "assets":
			if cerr := artifact.ClearAssets(id); cerr != nil {
				artifactAPIError(w, http.StatusInternalServerError, "unavailable", cerr.Error())
				return
			}
		default:
			artifactAPIError(w, http.StatusBadRequest, "invalid", "clear what must be \"db\" or \"assets\"")
			return
		}
		st, _ := artifact.StorageStats(id)
		h.Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"cleared": c.What, "stats": st})

	case "diff":
		fromN := c.CompareVersion
		if fromN <= 0 {
			for i := len(a.Versions) - 1; i >= 0; i-- {
				if a.Versions[i].N < v.N {
					fromN = a.Versions[i].N
					break
				}
			}
		}
		if fromN <= 0 {
			fromN = v.N
		}
		fromV := a.Version(fromN)
		if fromV == nil {
			artifactAPIError(w, http.StatusNotFound, "not_found", "no such compare version")
			return
		}
		nameSet := map[string]bool{artifact.Page: true}
		for _, fn := range fromV.Files {
			nameSet[fn] = true
		}
		for _, fn := range v.Files {
			nameSet[fn] = true
		}
		names := make([]string, 0, len(nameSet))
		for fn := range nameSet {
			if fn != artifact.Page {
				names = append(names, fn)
			}
		}
		slices.Sort(names)
		names = append([]string{artifact.Page}, names...)

		readVerText := func(verNum int, name string) (string, bool, bool) {
			reqName := name
			if reqName == artifact.Page {
				reqName = ""
			}
			p, _, ferr := artifact.File(id, verNum, reqName)
			if ferr != nil {
				return "", false, false
			}
			fi, serr := os.Stat(p)
			if serr != nil || fi.Size() > maxShellSourceFileBytes {
				return "", true, true // exists, too large/binary
			}
			raw, rerr := os.ReadFile(p)
			if rerr != nil {
				return "", false, false
			}
			if !utf8.Valid(raw) || bytes.IndexByte(raw, 0) >= 0 {
				return "", true, true
			}
			return string(raw), true, false
		}

		type versionDiffFile struct {
			Name   string     `json:"name"`
			Status string     `json:"status"` // "added" | "removed" | "modified"
			Much   bool       `json:"much,omitempty"`
			Rows   []draftRow `json:"rows,omitempty"`
		}
		outFiles := []versionDiffFile{}
		for _, name := range names {
			was, hadOld, oldBin := readVerText(fromV.N, name)
			now, hadNew, newBin := readVerText(v.N, name)
			if !hadOld && !hadNew {
				continue
			}
			status := "modified"
			if !hadOld {
				status = "added"
			} else if !hadNew {
				status = "removed"
			}
			if oldBin || newBin {
				outFiles = append(outFiles, versionDiffFile{Name: shownText(name), Status: status, Much: true})
				continue
			}
			if was == now && hadOld == hadNew {
				continue
			}
			rows, ok := diffRows(was, now)
			if ok && len(rows) == 0 && hadOld == hadNew {
				continue
			}
			outFiles = append(outFiles, versionDiffFile{Name: shownText(name), Status: status, Much: !ok, Rows: rows})
		}
		h.Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"fromVersion": fromV.N,
			"toVersion":   v.N,
			"files":       outFiles,
		})

	case "db_browse":
		docs, derr := artifact.DumpDocs(id)
		if derr != nil {
			artifactAPIError(w, http.StatusInternalServerError, "unavailable", derr.Error())
			return
		}
		q := strings.ToLower(strings.TrimSpace(c.Query))
		filtered := make([]artifact.SharedDoc, 0, len(docs))
		for _, d := range docs {
			if q != "" && !strings.Contains(strings.ToLower(d.Path), q) {
				continue
			}
			filtered = append(filtered, d)
		}
		slices.SortFunc(filtered, func(a, b artifact.SharedDoc) int { return strings.Compare(a.Path, b.Path) })
		total := len(filtered)
		if len(filtered) > 500 {
			filtered = filtered[:500]
		}
		h.Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"total": total, "docs": filtered})

	case "db_put":
		if strings.TrimSpace(c.Path) == "" || c.Data == nil {
			artifactAPIError(w, http.StatusBadRequest, "invalid_argument", "path and JSON object data are required")
			return
		}
		db, derr := artifact.OpenDB(id, 0, artifact.Viewer{Agent: true})
		if derr != nil {
			artifactAPIError(w, http.StatusInternalServerError, "unavailable", derr.Error())
			return
		}
		if serr := db.Set(c.Path, c.Data); serr != nil {
			var de *artifact.DBError
			if errors.As(serr, &de) {
				artifactAPIError(w, http.StatusBadRequest, de.Code, de.Message)
				return
			}
			artifactAPIError(w, http.StatusInternalServerError, "unavailable", serr.Error())
			return
		}
		h.Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"ok": true, "path": c.Path})

	case "db_delete":
		if strings.TrimSpace(c.Path) == "" {
			artifactAPIError(w, http.StatusBadRequest, "invalid_argument", "path is required")
			return
		}
		db, derr := artifact.OpenDB(id, 0, artifact.Viewer{Agent: true})
		if derr != nil {
			artifactAPIError(w, http.StatusInternalServerError, "unavailable", derr.Error())
			return
		}
		if serr := db.Delete(c.Path); serr != nil {
			var de *artifact.DBError
			if errors.As(serr, &de) {
				artifactAPIError(w, http.StatusBadRequest, de.Code, de.Message)
				return
			}
			artifactAPIError(w, http.StatusInternalServerError, "unavailable", serr.Error())
			return
		}
		h.Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"ok": true, "path": c.Path})

	case "invite", "invite-on", "invite-off", "link-update", "unshare":
		var lerr error
		switch c.Op {
		case "invite-on":
			_, lerr = artifact.InviteComments(r.Context(), id)
		case "invite-off":
			_, lerr = artifact.StopComments(r.Context(), id)
		case "link-update":
			_, lerr = artifact.UpdateLink(r.Context(), id, c.Version)
		case "unshare":
			lerr = artifact.Unshare(r.Context(), id)
		}
		if lerr != nil {
			artifactLinkError(w, lerr)
			return
		}
		writeJSON(w, http.StatusOK, artifact.LinkInvite(r.Context(), id))

	case "lan", "lan-on", "lan-off":
		var lerr error
		switch c.Op {
		case "lan-on":
			lerr = artifact.ShareLAN(id)
		case "lan-off":
			lerr = artifact.UnshareLAN(id)
		}
		var st artifact.LANState
		if lerr == nil {
			st, lerr = artifact.LANStateOf(r.Context(), id)
		}
		if lerr != nil {
			artifactLinkError(w, lerr)
			return
		}
		writeJSON(w, http.StatusOK, st)

	default:
		artifactAPIError(w, http.StatusBadRequest, "invalid", fmt.Sprintf("unknown shell op %q", c.Op))
	}
}
