package gateway

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/artifact"
	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/proc"
)

// artifact_check MCP tool: static & headless-browser verification of an
// artifact before or after publishing.
//
// - action "verify": static HTML/capability/asset/JSON diagnostics (always
//   available, zero external dependencies).
// - action "preview": runs "verify" AND renders the page in a headless
//   Chromium/Chrome browser over loopback CDP (when a local browser binary is
//   installed), reporting console errors, uncaught exceptions, failed network
//   loads, broken images, horizontal overflow, and optional PNG screenshots
//   saved to out_dir across requested viewport widths and light/dark themes.

type checkIssue struct {
	Severity string `json:"severity"` // "error" or "warning"
	Code     string `json:"code"`
	File     string `json:"file,omitempty"`
	Message  string `json:"message"`
}

var (
	checkUseRe      = lazyre.New(`claude\.use\(\s*['"]([a-zA-Z0-9_-]+)['"]\s*\)`)
	checkRefAttrRe  = lazyre.New(`(?i)\b(?:src|href)\s*=\s*(?:"([^"]+)"|'([^']+)')`)
	checkJSONTagRe  = lazyre.New(`(?is)<script\b[^>]*\btype\s*=\s*["']application/json["'][^>]*>(.*?)</script>`)
	checkScriptOpen = lazyre.New(`(?i)<script\b`)
	checkScriptEnd  = lazyre.New(`(?i)</script>`)
)

// artifactCheckBrowser finds a local headless-capable Chromium/Chrome binary;
// a variable so unit tests can inject a stub or force fallback.
var artifactCheckBrowser = findHeadlessChrome

// artifactCheckCDP runs the CDP preview against url; a variable so unit tests
// can verify preview orchestration cleanly without spawning a real browser.
var artifactCheckCDP = runCDPPreview

func artifactCheckToolCall(ctx context.Context, c *artifactCaller, a artifactArgs) (string, error) {
	art, n, err := artifactNamed(artifactArgs{ID: a.ID, Version: a.Version})
	if err != nil {
		return "", err
	}
	v := art.Version(n)
	action := strings.TrimSpace(a.Action)
	if action == "" {
		action = "verify"
	}
	if action != "verify" && action != "preview" {
		return "", fmt.Errorf("%q isn't an action: verify or preview", action)
	}

	issues, stats, err := verifyArtifactStatic(art, v)
	if err != nil {
		return "", err
	}
	hasErr := slices.ContainsFunc(issues, func(it checkIssue) bool { return it.Severity == "error" })
	telemetry := recentArtifactTelemetry(art.ID, v.N)
	out := map[string]any{
		"id":           art.ID,
		"version":      v.N,
		"contract":     v.Contract,
		"ok":           !hasErr,
		"issues":       issues,
		"stats":        stats,
		"capabilities": sortedCapNames(v.Capabilities),
	}
	if len(telemetry) > 0 {
		out["runtime_telemetry"] = telemetry
	}

	if action == "preview" {
		widths := make([]int, 0, len(a.Widths))
		for _, w := range a.Widths {
			if w >= 240 && w <= 3840 {
				widths = append(widths, int(w))
			}
		}
		if len(widths) == 0 {
			widths = []int{1280}
		}
		if len(widths) > 4 {
			widths = widths[:4]
		}
		theme := strings.ToLower(strings.TrimSpace(a.Theme))
		if theme != "dark" && theme != "light" {
			theme = "light"
		}
		waitMs := int(a.WaitMs)
		if waitMs <= 0 {
			waitMs = 400
		}
		if waitMs > 5000 {
			waitMs = 5000
		}
		var shots *artifactOut
		if strings.TrimSpace(a.OutDir) != "" {
			if shots, err = c.outDir(a.OutDir); err != nil {
				return "", err
			}
			defer shots.Close()
		}
		pctx, cancel := context.WithTimeout(ctx, 45*time.Second)
		defer cancel()
		prev, err := previewArtifactInBrowser(pctx, art, v, widths, theme, waitMs, shots)
		if err != nil {
			out["browser_available"] = false
			if errors.Is(err, errLeftArtifact) {
				out["browser_available"], out["ok"] = true, false
			}
			out["preview_note"] = err.Error()
		} else {
			out["browser_available"] = true
			out["preview"] = prev
			for _, vp := range prev {
				if len(vp.PageErrors) > 0 || len(vp.ConsoleErrors) > 0 || len(vp.FailedRequests) > 0 || vp.HorizontalOverflow {
					out["ok"] = false
				}
			}
		}
	}

	b, err := json.MarshalIndent(out, "", "  ")
	return string(b), err
}

func sortedCapNames(caps artifact.Capabilities) []string {
	out := make([]string, 0, len(caps))
	for k := range caps {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

func verifyArtifactStatic(art *artifact.Artifact, v *artifact.Version) ([]checkIssue, map[string]any, error) {
	issues := []checkIssue{}
	where, _, err := artifact.File(art.ID, v.N, "")
	if err != nil {
		return nil, nil, err
	}
	rawPage, err := os.ReadFile(where)
	if err != nil {
		return nil, nil, err
	}
	page := string(rawPage)
	trimmed := strings.TrimSpace(page)
	if trimmed == "" {
		issues = append(issues, checkIssue{Severity: "error", Code: "empty_page", File: artifact.Page, Message: "index.html is empty"})
	} else if !strings.HasPrefix(strings.ToLower(trimmed), "<!doctype html>") {
		issues = append(issues, checkIssue{Severity: "warning", Code: "missing_doctype", File: artifact.Page, Message: "page does not start with <!doctype html>"})
	}
	if artifact.PageTitle(rawPage) == "" {
		issues = append(issues, checkIssue{Severity: "warning", Code: "missing_title", File: artifact.Page, Message: "page has no <title> element"})
	}
	if opens, closes := len(checkScriptOpen.FindAllStringIndex(page, -1)), len(checkScriptEnd.FindAllStringIndex(page, -1)); opens != closes {
		issues = append(issues, checkIssue{Severity: "error", Code: "unbalanced_script", File: artifact.Page, Message: fmt.Sprintf("mismatched <script> (%d) and </script> (%d) tags", opens, closes)})
	}

	// Validate <script type="application/json"> blocks
	for idx, m := range checkJSONTagRe.FindAllStringSubmatch(page, -1) {
		body := strings.TrimSpace(m[1])
		if body == "" {
			continue
		}
		if strings.Contains(body, "<") {
			issues = append(issues, checkIssue{Severity: "warning", Code: "unescaped_json_script", File: artifact.Page, Message: fmt.Sprintf("JSON script block #%d contains raw '<'; escape as \\u003c", idx+1)})
		}
		var tmp any
		if err := json.Unmarshal([]byte(body), &tmp); err != nil {
			issues = append(issues, checkIssue{Severity: "error", Code: "invalid_json_script", File: artifact.Page, Message: fmt.Sprintf("JSON script block #%d is invalid JSON: %v", idx+1, err)})
		}
	}

	// Check relative file & /_blob/ references in HTML
	fileSet := map[string]bool{artifact.Page: true}
	for _, f := range v.Files {
		fileSet[f] = true
	}
	assetList, assetUsage, _ := artifact.Assets(art.ID)
	assetSet := map[string]bool{}
	for _, as := range assetList {
		assetSet[as.ID] = true
	}
	seenRef := map[string]bool{}
	for _, m := range checkRefAttrRe.FindAllStringSubmatch(page, -1) {
		ref := m[1]
		if ref == "" {
			ref = m[2]
		}
		ref = strings.TrimSpace(ref)
		if ref == "" || seenRef[ref] {
			continue
		}
		seenRef[ref] = true
		low := strings.ToLower(ref)
		if strings.HasPrefix(low, "http://") || strings.HasPrefix(low, "https://") ||
			strings.HasPrefix(low, "data:") || strings.HasPrefix(low, "blob:") ||
			strings.HasPrefix(low, "mailto:") || strings.HasPrefix(low, "javascript:") ||
			strings.HasPrefix(low, "#") || strings.HasPrefix(ref, "//") {
			continue
		}
		cleanRef, _, _ := strings.Cut(ref, "#")
		cleanRef, _, _ = strings.Cut(cleanRef, "?")
		if cleanRef == "" {
			continue
		}
		if aid, ok := strings.CutPrefix(cleanRef, artifact.BlobPath); ok {
			if !assetSet[aid] {
				issues = append(issues, checkIssue{Severity: "error", Code: "missing_asset", File: artifact.Page, Message: fmt.Sprintf("references missing asset %s", cleanRef)})
			}
			continue
		}
		if strings.HasPrefix(cleanRef, "/") {
			continue
		}
		norm := path.Clean(strings.TrimPrefix(cleanRef, "./"))
		if !fileSet[norm] {
			issues = append(issues, checkIssue{Severity: "warning", Code: "missing_file", File: artifact.Page, Message: fmt.Sprintf("references %q which is not in this version's files", cleanRef)})
		}
	}

	// Scan claude.use("...") across index.html and text JS/HTML supporting files
	scanUses := func(fname, text string) {
		seen := map[string]bool{}
		for _, m := range checkUseRe.FindAllStringSubmatch(text, -1) {
			capName := m[1]
			if seen[capName] {
				continue
			}
			seen[capName] = true
			if capName == "permissions" || capName == "user" {
				continue
			}
			declared := v.Capabilities.Has(capName) || (capName == "artifact" && v.Capabilities.Has("self")) || (capName == "self" && v.Capabilities.Has("artifact"))
			if !declared {
				issues = append(issues, checkIssue{Severity: "error", Code: "undeclared_capability", File: fname, Message: fmt.Sprintf("calls claude.use(%q) without declaring %q in capabilities", capName, capName)})
			} else if !slices.Contains(artifact.ServedCaps, capName) {
				issues = append(issues, checkIssue{Severity: "warning", Code: "unserved_capability", File: fname, Message: fmt.Sprintf("claude.use(%q) resolves null in this runtime version", capName)})
			}
		}
	}
	scanUses(artifact.Page, page)
	for _, f := range v.Files {
		ext := strings.ToLower(path.Ext(f))
		if ext != ".js" && ext != ".mjs" && ext != ".html" && ext != ".htm" {
			continue
		}
		if fp, _, ferr := artifact.File(art.ID, v.N, f); ferr == nil {
			if fi, serr := os.Stat(fp); serr == nil && fi.Size() <= 2<<20 {
				if fb, rerr := os.ReadFile(fp); rerr == nil {
					scanUses(f, string(fb))
				}
			}
		}
	}

	dbDocs, dbBytes, _ := artifact.Stats(art.ID)
	threads, _ := artifact.Threads(art.ID)
	openThreads := 0
	for _, th := range threads {
		if !th.Resolved {
			openThreads++
		}
	}
	stats := map[string]any{
		"page_bytes":    len(rawPage),
		"files":         len(v.Files),
		"version_bytes": v.Size,
		"db_docs":       dbDocs,
		"db_bytes":      dbBytes,
		"assets":        assetUsage.Files,
		"asset_bytes":   assetUsage.Bytes,
		"open_comments": openThreads,
	}
	return issues, stats, nil
}

type previewViewportResult struct {
	Width              int      `json:"width"`
	Height             int      `json:"height"`
	Theme              string   `json:"theme"`
	Title              string   `json:"title,omitempty"`
	BodyTextLength     int      `json:"body_text_length"`
	HorizontalOverflow bool     `json:"horizontal_overflow"`
	ScrollWidth        int      `json:"scroll_width"`
	InnerWidth         int      `json:"inner_width"`
	ConsoleErrors      []string `json:"console_errors"`
	ConsoleWarnings    []string `json:"console_warnings"`
	PageErrors         []string `json:"page_errors"`
	FailedRequests     []string `json:"failed_requests"`
	BrokenImages       []string `json:"broken_images"`
	ScreenshotPath     string   `json:"screenshot_path,omitempty"`
}

func previewArtifactInBrowser(ctx context.Context, art *artifact.Artifact, v *artifact.Version, widths []int, theme string, waitMs int, out *artifactOut) ([]previewViewportResult, error) {
	// Serve the artifact version from an isolated loopback server under the
	// exact sandbox CSP + runtime injection used by the gateway. Any page in
	// any browser on this computer can ask that port too, so the version is
	// under a name only the browser started here is given, and the page holds
	// no token and no viewer of the user's.
	h, home, err := artifactPreviewHandler(art, v, theme)
	if err != nil {
		return nil, err
	}
	srv := httptest.NewServer(h)
	defer srv.Close()

	return artifactCheckCDP(ctx, srv.URL+home, widths, theme, waitMs, out)
}

// artifactPreviewHandler serves version v of art for a preview, at home, a
// path made for this one preview. Its answers are readable from any origin,
// as the sandboxed page's own (null) has to be, so the path is the key, and
// a page whose name was made to resolve here (DNS rebinding) is refused.
// Every answer is sandboxed, an asset, a library and a refusal too: the
// page can go to any of them, artifact_repl evaluates in whatever document
// is there, and one with this server's origin would be a page of this
// computer to magpie's gateway.
func artifactPreviewHandler(art *artifact.Artifact, v *artifact.Version, theme string) (h http.Handler, home string, err error) {
	rt, err := artifact.PageRuntime(art, v.N, "")
	if err != nil {
		return nil, "", err
	}
	home = "/" + rand.Text() + "/"
	rt.API, rt.Home, rt.Theme = home+"_api", home, theme
	rt.Token, rt.Viewer.ID = "preview", "u_preview"
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", artifactPageCSP)
		if host, _, err := net.SplitHostPort(r.Host); err != nil || host != "127.0.0.1" && host != "::1" {
			http.Error(w, "not this server's name", http.StatusForbidden)
			return
		}
		if libName, ok := strings.CutPrefix(r.URL.Path, ArtifactLibsPath); ok {
			data, ct, _, lerr := artifact.ReadLib(libName, ArtifactLibsPath, false)
			if lerr != nil {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", ct)
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.Header().Set("Access-Control-Allow-Origin", "*")
			_, _ = w.Write(data)
			return
		}
		if aid, ok := strings.CutPrefix(r.URL.Path, artifact.BlobPath); ok {
			// an asset is named at the root, by an id that can't be guessed
			fp, meta, err := artifact.AssetFile(art.ID, aid)
			if err != nil {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", meta.ContentType)
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.Header().Set("Access-Control-Allow-Origin", "*")
			http.ServeFile(w, r, fp)
			return
		}
		p, ok := strings.CutPrefix(r.URL.Path, home)
		if !ok {
			http.NotFound(w, r)
			return
		}
		if strings.HasPrefix(p, "_api/") {
			servePreviewAPI(w, r, art, v, strings.TrimPrefix(p, "_api/"))
			return
		}
		where, _, err := artifact.File(art.ID, v.N, p)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		page := p == "" || p == artifact.Page
		ct := artifactType(p)
		if page {
			ct = "text/html; charset=utf-8"
		}
		w.Header().Set("Content-Type", ct)
		w.Header().Set("Access-Control-Allow-Origin", "*")
		if strings.HasPrefix(ct, "text/html") {
			b, err := os.ReadFile(where)
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			if page {
				b = artifact.Served(b)
			}
			w.Write(artifact.WithRuntime(b, rt))
			return
		}
		if !page && artifact.IsTranspilableScript(p) && r.URL.Query().Get("raw") != "1" {
			f, err := os.Open(where)
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			defer f.Close()
			if serveCompiledScript(w, r, p, f) {
				return
			}
		}
		http.ServeFile(w, r, where)
	}), home, nil
}

// servePreviewAPI serves real read-only db and reads queries to headless
// preview/REPL sessions while refusing writes so inspection never mutates user
// data.
func servePreviewAPI(w http.ResponseWriter, r *http.Request, art *artifact.Artifact, v *artifact.Version, sub string) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	if sub == "events" || strings.HasSuffix(sub, "/events") {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, ": preview\n\n")
		return
	}
	body, _ := io.ReadAll(io.LimitReader(r.Body, 512<<10))
	var req map[string]any
	_ = json.Unmarshal(body, &req)
	op, _ := req["op"].(string)
	previewViewer := artifact.Viewer{ID: "u_preview", Level: artifact.LevelOwner, Agent: true}

	if sub == "db" && v.Capabilities.Has("db") {
		db, err := artifact.OpenDB(art.ID, v.N, previewViewer)
		if err != nil {
			writeJSON(w, http.StatusOK, map[string]any{})
			return
		}
		switch op {
		case "get":
			p, _ := req["path"].(string)
			doc, err := db.Get(p)
			if err != nil {
				artifactAPIError(w, http.StatusBadRequest, "invalid_argument", err.Error())
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"doc": doc})
			return
		case "query":
			var q artifact.Query
			_ = json.Unmarshal(body, &q)
			docs, err := db.Run(q)
			if err != nil {
				artifactAPIError(w, http.StatusBadRequest, "invalid_argument", err.Error())
				return
			}
			if docs == nil {
				docs = []*artifact.Doc{}
			}
			writeJSON(w, http.StatusOK, map[string]any{"docs": docs})
			return
		case "set", "update", "delete", "batch", "acquire":
			artifactAPIError(w, http.StatusForbidden, "not_permitted", "preview mode is read-only")
			return
		}
	}
	if sub == "reads" && v.Capabilities.Has("reads") {
		rc, err := artifact.ParseReadsConfig(v.Capabilities["reads"])
		if err == nil {
			alias, _ := req["source"].(string)
			targetID := rc.Resolve(alias)
			if targetID != "" {
				if targetDB, derr := artifact.OpenDB(targetID, 0, previewViewer); derr == nil {
					switch op {
					case "get":
						p, _ := req["path"].(string)
						doc, err := targetDB.Get(p)
						if err == nil {
							writeJSON(w, http.StatusOK, map[string]any{"doc": doc})
							return
						}
					case "query":
						var q artifact.Query
						_ = json.Unmarshal(body, &q)
						docs, err := targetDB.Run(q)
						if err == nil {
							if docs == nil {
								docs = []*artifact.Doc{}
							}
							writeJSON(w, http.StatusOK, map[string]any{"docs": docs})
							return
						}
					}
				}
			}
		}
	}
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, `{}`)
}

func findHeadlessChrome() string {
	if env := strings.TrimSpace(os.Getenv("MAGPIE_CHROME")); env != "" {
		if fi, err := os.Stat(env); err == nil && !fi.IsDir() {
			return env
		}
	}
	var candidates []string
	switch runtime.GOOS {
	case "darwin":
		candidates = []string{
			"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
			"/Applications/Chromium.app/Contents/MacOS/Chromium",
			"/Applications/Google Chrome Canary.app/Contents/MacOS/Google Chrome Canary",
			"/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge",
		}
	case "linux":
		candidates = []string{"google-chrome", "chromium", "chromium-browser", "microsoft-edge"}
	case "windows":
		candidates = []string{
			filepath.Join(os.Getenv("ProgramFiles"), "Google", "Chrome", "Application", "chrome.exe"),
			filepath.Join(os.Getenv("ProgramFiles(x86)"), "Google", "Chrome", "Application", "chrome.exe"),
			filepath.Join(os.Getenv("LocalAppData"), "Google", "Chrome", "Application", "chrome.exe"),
			filepath.Join(os.Getenv("ProgramFiles(x86)"), "Microsoft", "Edge", "Application", "msedge.exe"),
		}
	}
	for _, c := range candidates {
		if filepath.IsAbs(c) {
			if fi, err := os.Stat(c); err == nil && !fi.IsDir() {
				return c
			}
		} else if p, err := proc.LookPath(c); err == nil {
			return p
		}
	}
	// Check Playwright's cached Chromium if present
	if home, err := os.UserHomeDir(); err == nil {
		pwDirs := []string{
			os.Getenv("PLAYWRIGHT_BROWSERS_PATH"),
			filepath.Join(home, "Library", "Caches", "ms-playwright"),
			filepath.Join(home, ".cache", "ms-playwright"),
		}
		for _, root := range pwDirs {
			if root == "" {
				continue
			}
			ents, err := os.ReadDir(root)
			if err != nil {
				continue
			}
			for _, e := range ents {
				if !strings.HasPrefix(e.Name(), "chromium-") {
					continue
				}
				for _, rel := range []string{
					filepath.Join("chrome-mac-arm64", "Google Chrome for Testing.app", "Contents", "MacOS", "Google Chrome for Testing"),
					filepath.Join("chrome-mac", "Chromium.app", "Contents", "MacOS", "Chromium"),
					filepath.Join("chrome-linux", "chrome"),
					filepath.Join("chrome-win", "chrome.exe"),
				} {
					p := filepath.Join(root, e.Name(), rel)
					if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
						return p
					}
				}
			}
		}
	}
	return ""
}

// previewChromeArgs starts the preview's browser. The page it opens is one
// a model wrote, so Chrome's own sandbox stays on: where it can't be had (as
// root, or in a container that forbids it) Chrome doesn't start, says why,
// and the preview isn't available there. It keeps no password, so it asks for
// no keychain: one that can't answer (over ssh, locked) holds every page's
// load.
func previewChromeArgs(profileDir string) []string {
	args := []string{
		"--headless=new",
		"--disable-gpu",
		"--no-first-run",
		"--no-default-browser-check",
		"--disable-background-networking",
		"--disable-extensions",
		"--mute-audio",
		"--use-mock-keychain",
		"--password-store=basic",
		"--user-data-dir=" + profileDir,
	}
	if cdpByPipe {
		args = append(args, "--remote-debugging-pipe")
	} else {
		args = append(args, "--remote-debugging-address=127.0.0.1", "--remote-debugging-port=0")
	}
	return append(args, "about:blank")
}

func runCDPPreview(ctx context.Context, pageURL string, widths []int, theme string, waitMs int, out *artifactOut) ([]previewViewportResult, error) {
	bin := artifactCheckBrowser()
	if bin == "" {
		return nil, errors.New("no local Chrome or Chromium binary found for headless preview; static verify checks still ran above")
	}
	b, err := startHeadlessBrowser(ctx, bin, pageURL)
	if err != nil {
		return nil, err
	}
	defer b.Close()
	return previewWidths(ctx, b.page, widths, theme, waitMs, out)
}

// previewWidths opens the preview at each width and says how it came out:
// what its console and network say, how it is laid out, and a PNG where out
// asks for one. A page that went elsewhere ends it, with nothing said of
// where it is.
func previewWidths(ctx context.Context, p *cdpPage, widths []int, theme string, waitMs int, out *artifactOut) ([]previewViewportResult, error) {
	if _, err := p.call(ctx, "Network.enable", nil); err != nil {
		return nil, err
	}
	results := make([]previewViewportResult, 0, len(widths))
	for _, w := range widths {
		height := 800
		if w <= 500 {
			height = 844
		}
		if err := p.look(ctx, w, height, w <= 500, theme); err != nil {
			return nil, err
		}
		p.take()
		if err := p.open(ctx); err != nil {
			return nil, err
		}
		for end := time.Now().Add(8 * time.Second); !p.isLoaded() && time.Now().Before(end); {
			if !p.pause(ctx, 50*time.Millisecond) {
				break
			}
		}
		p.pause(ctx, time.Duration(waitMs)*time.Millisecond)

		res := previewViewportResult{Width: w, Height: height, Theme: theme, BrokenImages: []string{}}
		got, err := p.evaluate(ctx, `(() => {
			const de = document.documentElement;
			const broken = Array.from(document.images || []).filter(i => i.complete && i.naturalWidth === 0).map(i => i.getAttribute("src") || "(img)").slice(0, 20);
			return {
				title: document.title || "",
				bodyTextLength: (document.body && document.body.innerText || "").trim().length,
				scrollWidth: Math.ceil(de ? de.scrollWidth : 0),
				innerWidth: Math.ceil(window.innerWidth || 0),
				horizontalOverflow: de ? de.scrollWidth > window.innerWidth + 1 : false,
				brokenImages: broken
			};
		})()`)
		if errors.Is(err, errLeftArtifact) {
			return nil, err
		} else if err != nil {
			return nil, fmt.Errorf("at %dpx the page didn't answer: %w", w, err)
		}
		var v struct {
			Title              string
			BodyTextLength     int
			ScrollWidth        int
			InnerWidth         int
			HorizontalOverflow bool
			BrokenImages       []string
		}
		if json.Unmarshal(got.Value, &v) == nil {
			res.Title, res.BodyTextLength = v.Title, v.BodyTextLength
			res.ScrollWidth, res.InnerWidth, res.HorizontalOverflow = v.ScrollWidth, v.InnerWidth, v.HorizontalOverflow
			if v.BrokenImages != nil {
				res.BrokenImages = v.BrokenImages
			}
		}
		var png []byte
		if out != nil {
			if png, err = p.screenshot(ctx); errors.Is(err, errLeftArtifact) {
				return nil, err
			}
		}
		lines := p.take()
		if _, err := p.here(ctx); err != nil {
			return nil, err
		}
		res.ConsoleErrors, res.ConsoleWarnings = some(lines.consoleErrors), some(lines.consoleWarnings)
		res.PageErrors, res.FailedRequests = some(lines.thrown), some(lines.failed)
		if png != nil {
			// a name of magpie's own: the last preview's is replaced
			if fp, err := out.write(fmt.Sprintf("preview-%dpx-%s.png", w, theme), png, true); err == nil {
				res.ScreenshotPath = fp
			}
		}
		results = append(results, res)
	}
	return results, nil
}

// some is lines, or a list with none in it, which JSON says as [].
func some(lines []string) []string {
	if lines == nil {
		return []string{}
	}
	return lines
}
