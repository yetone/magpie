package cli

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/artifact"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/gui"
	"github.com/yetone/magpie/internal/proc"
	fmt "github.com/yetone/magpie/internal/termsafe/termfmt"
)

const artifactsUsage = `usage: magpie artifacts [--json]             the pages agents published (Magpie Artifacts), newest first
       magpie artifacts open <id>[@<n>]       open one in the browser: the newest version, or version n
       magpie artifacts pin|unpin <id>        pin or unpin an artifact at the top of the list
       magpie artifacts rename <id> <title>   rename an artifact
       magpie artifacts folder <id> [name]    assign a folder (omit name to clear)
       magpie artifacts archive|unarchive <id> archive or unarchive an artifact
       magpie artifacts duplicate <id>        make a copy of an artifact's latest version
       magpie artifacts clear <id> db|assets  clear an artifact's stored database or uploaded assets
       magpie artifacts share <id>            share one on usemagpie.ai: anyone with its link opens it,
                                              and each new version shows there too
       magpie artifacts open-shared <id>      open its shared page as its owner
       magpie artifacts unshare <id>          take its shared link down
       magpie artifacts share <id> --lan      share one on the local network, from this computer
       magpie artifacts unshare <id> --lan    stop sharing it there
       magpie artifacts share-access <id>     inspect/update sharing ACL or create an invite link
       magpie artifacts share-site [url|--reset] view or configure a self-hosted share server URL
       magpie artifacts import <url>          import (remix) a shared artifact into local Magpie
       magpie artifacts types                 list built-in artifact template types
       magpie artifacts new <type> [title]    create an artifact from a built-in template
       magpie artifacts delete <id>           delete one with every version, for good`

// artifactsCmd: `magpie artifacts` — Work › Artifacts in a terminal
// (docs/subsystems/artifacts.md): the list, opening, sharing and deleting
// one.
func artifactsCmd(args []string) error {
	return artifactsTo(os.Stdout, args[1:], time.Now())
}

// openArtifact opens an address in the browser; tests stand in.
var openArtifact = proc.OpenBrowser

func artifactsTo(w io.Writer, args []string, now time.Time) error {
	if len(args) == 0 || args[0] == "list" || args[0] == "ls" || args[0] == "--json" {
		asJSON := false
		for _, a := range args {
			switch a {
			case "list", "ls":
			case "--json":
				asJSON = true
			default:
				return fmt.Errorf("unknown argument %q\n%s", a, artifactsUsage)
			}
		}
		return artifactsListTo(w, asJSON, now)
	}
	switch args[0] {
	case "types":
		for _, t := range artifact.ArtifactTypes() {
			fmt.Fprintf(w, "%-12s %s — %s\n", t.ID, t.Name, t.Description)
		}
		return nil
	case "new":
		if len(args) < 2 {
			return fmt.Errorf("new takes a template type (%s)\n%s", strings.Join(artifact.ArtifactTypeIDs(), ", "), artifactsUsage)
		}
		title := ""
		if len(args) >= 3 {
			title = strings.TrimSpace(strings.Join(args[2:], " "))
		}
		a, err := artifact.CreateFromType(args[1], title, "", "")
		if err != nil {
			return err
		}
		fmt.Fprintf(w, "✓ created %s (%s)\n%s\n", a.Title, args[1], artifactLink(a.ID, 0))
		return nil
	case "import":
		if len(args) < 2 {
			return fmt.Errorf("import takes a shared artifact URL\n%s", artifactsUsage)
		}
		invite := ""
		for i := 2; i < len(args)-1; i++ {
			if args[i] == "--invite" {
				invite = args[i+1]
			}
		}
		a, err := artifact.ImportShared(context.Background(), args[1], invite, "")
		if err != nil {
			return err
		}
		fmt.Fprintf(w, "✓ imported %s\n%s\n", a.Title, artifactLink(a.ID, 0))
		if artifact.CodeStayed(a.Latest()) {
			fmt.Fprintln(w, artifact.CodeStays)
		}
		return nil
	case "share-site":
		if len(args) == 1 {
			fmt.Fprintln(w, artifact.ShareSite())
			return nil
		}
		val := args[1]
		if val == "--reset" || val == "default" {
			val = ""
		}
		next, err := artifact.SetShareSite(val)
		if err != nil {
			return err
		}
		fmt.Fprintf(w, "✓ share site set to %s\n", next)
		return nil
	case "share-access":
		if len(args) < 2 {
			return fmt.Errorf("share-access takes an artifact id\n%s", artifactsUsage)
		}
		id, n, ok := gateway.ArtifactRef(args[1])
		if !ok || n != 0 {
			return fmt.Errorf("%q isn't an artifact id", args[1])
		}
		var patch artifact.ShareAccessPatch
		makeLink := false
		linkRole := "interact"
		maxUses := 1
		hasPatch := false
		for i := 2; i < len(args); i++ {
			switch args[i] {
			case "--access":
				if i+1 < len(args) {
					patch.Access, hasPatch = args[i+1], true
					i++
				}
			case "--default-role":
				if i+1 < len(args) {
					patch.DefaultRole, hasPatch = args[i+1], true
					i++
				}
			case "--invite-email":
				if i+1 < len(args) {
					patch.InviteEmail, hasPatch = args[i+1], true
					i++
				}
			case "--role":
				if i+1 < len(args) {
					patch.InviteRole, linkRole = args[i+1], args[i+1]
					i++
				}
			case "--remove":
				if i+1 < len(args) {
					patch.Remove, hasPatch = args[i+1], true
					i++
				}
			case "--invite-link":
				makeLink = true
			case "--max-uses":
				if i+1 < len(args) {
					fmt.Sscanf(args[i+1], "%d", &maxUses)
					i++
				}
			}
		}
		if makeLink {
			link, err := artifact.CreateShareInviteLink(context.Background(), id, linkRole, maxUses, 0)
			if err != nil {
				return err
			}
			fmt.Fprintf(w, "✓ invite link (%s, max %d uses): %s\n", link.Role, link.MaxUses, link.URL)
			return nil
		}
		var st *artifact.ShareAccessState
		var err error
		if hasPatch {
			st, err = artifact.SetShareAccess(context.Background(), id, patch)
		} else {
			st, err = artifact.GetShareAccess(context.Background(), id)
		}
		if err != nil {
			return err
		}
		b, _ := json.MarshalIndent(st, "", "  ")
		fmt.Fprintln(w, string(b))
		return nil
	case "rename":
		if len(args) < 3 {
			return fmt.Errorf("rename takes an artifact and a new title\n%s", artifactsUsage)
		}
		id, n, ok := gateway.ArtifactRef(args[1])
		if !ok || n != 0 {
			return fmt.Errorf("%q isn't an artifact id", args[1])
		}
		title := strings.TrimSpace(strings.Join(args[2:], " "))
		a, err := artifact.SetMeta(id, artifact.MetaPatch{Title: &title})
		if err != nil {
			return err
		}
		fmt.Fprintf(w, "✓ renamed to %s\n", a.Title)
		return nil
	case "folder":
		if len(args) < 2 {
			return fmt.Errorf("folder takes an artifact and an optional folder name\n%s", artifactsUsage)
		}
		id, n, ok := gateway.ArtifactRef(args[1])
		if !ok || n != 0 {
			return fmt.Errorf("%q isn't an artifact id", args[1])
		}
		folder := ""
		if len(args) >= 3 && args[2] != "--clear" {
			folder = strings.TrimSpace(strings.Join(args[2:], " "))
		}
		a, err := artifact.SetMeta(id, artifact.MetaPatch{Folder: &folder})
		if err != nil {
			return err
		}
		if a.Folder == "" {
			fmt.Fprintf(w, "✓ removed %s from its folder\n", a.Title)
		} else {
			fmt.Fprintf(w, "✓ moved %s to %s\n", a.Title, a.Folder)
		}
		return nil
	case "clear":
		if len(args) != 3 {
			return fmt.Errorf("clear takes an artifact and \"db\" or \"assets\"\n%s", artifactsUsage)
		}
		id, n, ok := gateway.ArtifactRef(args[1])
		if !ok || n != 0 {
			return fmt.Errorf("%q isn't an artifact id", args[1])
		}
		a, err := artifact.Get(id)
		if errors.Is(err, artifact.ErrNotFound) {
			return fmt.Errorf("no artifact %s", id)
		}
		if err != nil {
			return err
		}
		switch strings.ToLower(args[2]) {
		case "db":
			if err := artifact.ClearData(id); err != nil {
				return err
			}
			fmt.Fprintf(w, "✓ cleared database for %s\n", a.Title)
			return nil
		case "assets":
			if err := artifact.ClearAssets(id); err != nil {
				return err
			}
			fmt.Fprintf(w, "✓ cleared assets for %s\n", a.Title)
			return nil
		default:
			return fmt.Errorf("clear takes \"db\" or \"assets\", got %q", args[2])
		}
	case "open", "share", "open-shared", "unshare", "delete", "rm", "remove", "pin", "unpin", "archive", "unarchive", "duplicate":
		lan := false
		if args[0] == "share" || args[0] == "unshare" {
			some := len(args)
			args = slices.DeleteFunc(slices.Clone(args), func(a string) bool { return a == "--lan" })
			lan = len(args) != some
		}
		if len(args) != 2 {
			return fmt.Errorf("%s takes one artifact\n%s", args[0], artifactsUsage)
		}
		id, n, ok := gateway.ArtifactRef(args[1])
		if !ok {
			return fmt.Errorf("%q isn't an artifact: give its id or address, as magpie artifacts lists it", args[1])
		}
		a, err := artifact.Get(id)
		if errors.Is(err, artifact.ErrNotFound) {
			return fmt.Errorf("no artifact %s", id)
		}
		if err != nil {
			return err
		}
		if args[0] == "open" {
			if a.Version(n) == nil {
				return fmt.Errorf("%s has no version %d: it has 1 to %d", a.Title, n, a.Latest().N)
			}
			url := gateway.ArtifactLocalURL(id, n)
			if err := openArtifact(url); err != nil {
				return fmt.Errorf("couldn't open %s: %w", url, err)
			}
			fmt.Fprintln(w, url)
			return nil
		}
		if n != 0 {
			return fmt.Errorf("%s takes the whole artifact, every version: give %s without @%d", args[0], id, n)
		}
		if lan {
			return artifactLANTo(w, a, args[0] == "share")
		}
		switch args[0] {
		case "pin", "unpin":
			v := args[0] == "pin"
			if _, err := artifact.SetMeta(id, artifact.MetaPatch{Pinned: &v}); err != nil {
				return err
			}
			if v {
				fmt.Fprintf(w, "✓ pinned %s\n", a.Title)
			} else {
				fmt.Fprintf(w, "✓ unpinned %s\n", a.Title)
			}
			return nil
		case "archive", "unarchive":
			v := args[0] == "archive"
			if _, err := artifact.SetMeta(id, artifact.MetaPatch{Archived: &v}); err != nil {
				return err
			}
			if v {
				fmt.Fprintf(w, "✓ archived %s\n", a.Title)
			} else {
				fmt.Fprintf(w, "✓ unarchived %s\n", a.Title)
			}
			return nil
		case "duplicate":
			dup, err := artifact.Duplicate(id)
			if err != nil {
				return err
			}
			fmt.Fprintf(w, "✓ duplicated %s as %s\n%s\n", a.Title, dup.Title, artifactLink(dup.ID, 0))
			return nil
		case "share":
			sh, err := artifact.ShareLatest(context.Background(), id)
			if err != nil {
				return err
			}
			fmt.Fprintf(w, "✓ shared %s: anyone with its link opens it, and each new version shows there too\n%s\n", a.Title, sh.URL)
			if sh.Note != "" {
				fmt.Fprintf(w, "! %s\n", sh.Note)
			}
			return nil
		case "open-shared":
			// a one-time code in the link: usemagpie.ai trades it for an
			// owner key the browser keeps
			u, err := artifact.OwnerLink(context.Background(), id)
			if errors.Is(err, artifact.ErrSharedGone) {
				return fmt.Errorf("%s's shared link was taken down on usemagpie.ai", a.Title)
			}
			if err != nil {
				if sh, _ := artifact.Shared(id); sh == nil {
					return fmt.Errorf("%s isn't shared", a.Title)
				}
				return err
			}
			if err := openArtifact(u); err != nil {
				return fmt.Errorf("couldn't open %s: %w", u, err)
			}
			fmt.Fprintf(w, "✓ opened %s's shared page as its owner\n", a.Title)
			return nil
		case "unshare":
			sh, err := artifact.Shared(id)
			if err != nil {
				return err
			}
			if sh == nil {
				if l, err := artifact.LANShared(id); err == nil && l != nil {
					return fmt.Errorf("%s is shared on the local network only: magpie artifacts unshare %s --lan stops that", a.Title, id)
				}
				return fmt.Errorf("%s isn't shared", a.Title)
			}
			if err := artifact.Unshare(context.Background(), id); err != nil {
				return err
			}
			fmt.Fprintf(w, "✓ %s isn't shared any more: %s no longer opens\n", a.Title, sh.URL)
			return nil
		}
		if err := artifact.Delete(id); err != nil {
			return err
		}
		fmt.Fprintf(w, "✓ deleted %s, with its %s\n", a.Title, plural(len(a.Versions), "version"))
		return nil
	}
	return fmt.Errorf("unknown argument %q\n%s", args[0], artifactsUsage)
}

// artifactLANTo shares a on the local network, or stops: what the window's
// share sheet does (docs/subsystems/artifacts.md, "On the local network").
// The magpie whose gateway serves opens the port.
func artifactLANTo(w io.Writer, a *artifact.Artifact, on bool) error {
	if !on {
		l, err := artifact.LANShared(a.ID)
		if err != nil {
			return err
		}
		if l == nil {
			return fmt.Errorf("%s isn't shared on the local network", a.Title)
		}
		if err := artifact.UnshareLAN(a.ID); err != nil {
			return err
		}
		fmt.Fprintf(w, "✓ %s isn't shared on the local network any more\n", a.Title)
		return nil
	}
	was, err := artifact.LANStateOf(context.Background(), a.ID)
	if err != nil {
		return err
	}
	if err := artifact.ShareLAN(a.ID); err != nil {
		return err
	}
	st, err := artifact.LANStateOf(context.Background(), a.ID)
	if err != nil {
		return err
	}
	fmt.Fprintf(w, "✓ shared %s on the local network: anyone there with its link opens it, and each new version shows there too\n", a.Title)
	for _, u := range st.URLs {
		fmt.Fprintln(w, u)
	}
	switch {
	case was.Away:
		fmt.Fprintln(w, "! it was shared on another network: links sent before don't open, send this one")
	case st.Down:
		fmt.Fprintln(w, "! its link can't be opened now: check that magpie's gateway is running")
	case st.Was != 0:
		fmt.Fprintf(w, "! another program took port %d: links sent before don't open, send this one\n", st.Was)
	}
	return nil
}

func artifactsListTo(w io.Writer, asJSON bool, now time.Time) error {
	list, err := artifact.List()
	if list == nil {
		return err
	}
	if err != nil {
		// one that can't be read is named, and the rest still listed
		fmt.Fprintln(os.Stderr, "!", err)
	}
	names := map[string]string{}
	for _, g := range agent.All() {
		names[g.ID] = g.Name
	}
	if asJSON {
		type ver struct {
			N     int       `json:"n"`
			At    time.Time `json:"at"`
			Label string    `json:"label,omitempty"`
			Agent string    `json:"agent,omitempty"`
			URL   string    `json:"url"`
		}
		type row struct {
			ID          string    `json:"id"`
			Title       string    `json:"title"`
			Description string    `json:"description,omitempty"`
			Folder      string    `json:"folder,omitempty"`
			Pinned      bool      `json:"pinned,omitempty"`
			Archived    bool      `json:"archived,omitempty"`
			Updated     time.Time `json:"updated"`
			URL         string    `json:"url"`
			Versions    []ver     `json:"versions"` // newest first
			// Shared is its link on usemagpie.ai, at SharedVersion
			Shared        string `json:"shared,omitempty"`
			SharedVersion int    `json:"sharedVersion,omitempty"`
			// LAN is whether it is shared on the local network
			LAN        bool  `json:"lan,omitempty"`
			TotalBytes int64 `json:"totalBytes,omitempty"`
		}
		out := make([]row, 0, len(list))
		for _, a := range list {
			r := row{ID: a.ID, Title: a.Title, Description: a.Description, Folder: a.Folder, Pinned: a.Pinned, Archived: a.Archived, Updated: a.Updated, URL: artifactLink(a.ID, 0)}
			if sh, err := artifact.Shared(a.ID); err == nil && sh != nil {
				r.Shared, r.SharedVersion = sh.URL, sh.Version
			}
			if l, err := artifact.LANShared(a.ID); err == nil && l != nil {
				r.LAN = true
			}
			if st, err := artifact.StorageStats(a.ID); err == nil {
				r.TotalBytes = st.TotalBytes
			}
			for i := len(a.Versions) - 1; i >= 0; i-- {
				v := a.Versions[i]
				r.Versions = append(r.Versions, ver{N: v.N, At: v.At, Label: v.Label, Agent: v.Agent, URL: artifactLink(a.ID, v.N)})
			}
			out = append(out, r)
		}
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(out)
	}
	if len(list) == 0 {
		fmt.Fprintln(w, "Nothing published yet: an agent with Magpie Artifacts publishes a page when one says it better than text.")
		return nil
	}
	for _, a := range list {
		v := a.Latest()
		bits := []string{}
		if v != nil && v.Agent != "" {
			bits = append(bits, nameOf(names, v.Agent))
		}
		bits = append(bits, agoAt(a.Updated, now))
		if len(a.Versions) > 1 {
			bits = append(bits, plural(len(a.Versions), "version"))
		}
		fmt.Fprintf(w, "%s  %s\n  %s\n", a.Title, strings.Join(bits, " · "), artifactLink(a.ID, 0))
		if sh, err := artifact.Shared(a.ID); err == nil && sh != nil {
			fmt.Fprintf(w, "  shared: %s\n", sh.URL)
		}
		if l, err := artifact.LANShared(a.ID); err == nil && l != nil {
			fmt.Fprintln(w, "  shared on the local network")
		}
	}
	return nil
}

// artifactLink is the address `magpie artifacts` lists artifact id's
// page at (version 0: the newest): MAGPIE_WEB_URL's or MAGPIE_PUBLIC_URL's
// as given, as magpie web's answers to agents name it (gui.ArtifactsAt),
// so `docker exec magpie magpie artifacts` lists the addresses a browser
// away opens (#8014); else this computer's. open opens this computer's
// browser, so it keeps this computer's address (ArtifactLocalURL).
func artifactLink(id string, version int) string {
	if at := gui.ArtifactsAt(); at != "" {
		return at + gateway.ArtifactPath(id, version)
	}
	return gateway.ArtifactLocalURL(id, version)
}
