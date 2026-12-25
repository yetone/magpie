package cli

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/groupshare"
	"github.com/yetone/magpie/internal/provider"
	fmt "github.com/yetone/magpie/internal/termsafe/termfmt"
)

// groupShareCmd: `magpie group share <id> [--title …] [--about …] [--by …]
// [--unlisted] [--replace] | --auto on|off | --stop | --text`, the Routing
// page's Share… sheet. --replace puts it over a version another computer
// shared; --auto on takes such a version by itself (groupshare.TakeNewer).
func groupShareCmd(rest []string) error {
	usage := "magpie group share <id> [--title <title>] [--about <text>] [--by <name>] [--unlisted] [--replace] | --auto on|off | --stop | --text\n       magpie group share <link> --stop   (a link a removed group was shared at)"
	var id string
	meta := groupshare.Meta{Public: true}
	stop, text, replace, auto := false, false, false, ""
	for i := 0; i < len(rest); i++ {
		a := rest[i]
		val := func() (string, error) {
			if i+1 >= len(rest) {
				return "", fmt.Errorf("%s needs a value\n%s", a, usage)
			}
			i++
			return rest[i], nil
		}
		var err error
		switch a {
		case "--title":
			meta.Title, err = val()
		case "--about", "--description":
			meta.Description, err = val()
		case "--by", "--author":
			meta.Author, err = val()
		case "--unlisted":
			meta.Public = false
		case "--stop":
			stop = true
		case "--text":
			text = true
		case "--replace":
			replace = true
		case "--auto":
			if auto, err = val(); err == nil && auto != "on" && auto != "off" {
				err = fmt.Errorf("--auto takes on or off, not %q\n%s", auto, usage)
			}
		case "-h", "--help":
			fmt.Println(usage)
			return nil
		default:
			if strings.HasPrefix(a, "-") || id != "" {
				return fmt.Errorf("magpie group share has no %q\n%s", a, usage)
			}
			id = a
		}
		if err != nil {
			return err
		}
	}
	if id == "" {
		return errors.New(usage)
	}
	g, err := findGroup(id)
	if err != nil {
		// a link a removed group was shared at can still be taken down
		if old, ok := groupshare.RetiredLink(id); ok && stop {
			if err := groupshare.Unpublish(context.Background(), old.ID); err != nil {
				return err
			}
			fmt.Println(green.Render("✓"), bold.Render(old.URL), "is no longer shared")
			return nil
		}
		return err
	}
	switch {
	case auto != "":
		if err := groupshare.SetAuto(context.Background(), g.ID, auto == "on"); err != nil {
			return err
		}
		if auto == "off" {
			fmt.Println(green.Render("✓"), "a newer version of", bold.Render(g.Name), "is taken when you review it")
			return nil
		}
		fmt.Println(green.Render("✓"), bold.Render(g.Name), "takes newer versions from your other computers automatically", muted.Render("· changed here meanwhile, it waits for your review"))
		took, err := groupshare.TakeNewer(context.Background())
		if slices.Contains(took, g.ID) {
			fmt.Println("  took version", groupshare.Shared()[g.ID].Version)
		}
		return err
	case text:
		// the group as text, to paste into another magpie: nothing goes
		// to usemagpie.ai
		s, err := provider.ShareGroup(g.ID)
		if err != nil {
			return err
		}
		fmt.Println(s)
		return nil
	case stop:
		if err := groupshare.Unpublish(context.Background(), g.ID); err != nil {
			return err
		}
		fmt.Println(green.Render("✓"), bold.Render(g.Name), "is no longer shared")
		return nil
	}
	if old, ok := groupshare.Shared()[g.ID]; ok {
		was := old.Meta
		was.Title = old.Opens(g).Title // the note is never sent unasked
		meta = mergeMeta(was, meta, rest)
	}
	if strings.TrimSpace(meta.Title) == "" {
		meta.Title = g.Name
	}
	m, err := groupshare.Publish(context.Background(), g.ID, meta)
	var newer *groupshare.NewerError
	if errors.As(err, &newer) {
		if !replace {
			return fmt.Errorf("%w: nothing was sent. Take it with magpie group import %s --over %s, or put yours over it with magpie group share %s --replace", err, newer.URL, g.ID, g.ID)
		}
		m, err = groupshare.PublishOver(context.Background(), g.ID, meta, newer.Version)
	}
	if err != nil {
		return err
	}
	how := "public: listed on usemagpie.ai/groups"
	if !m.Public {
		how = "unlisted: only its link opens it"
	}
	fmt.Println(green.Render("✓"), bold.Render(g.Name), "is shared at", bold.Render(m.URL), muted.Render("· "+how+" · version "+fmt.Sprint(m.Version)))
	fmt.Println(muted.Render("  no key, account or folder goes with it; a provider you added yourself is named custom"))
	if s, err := provider.PublicShare(g.ID); err == nil && len(s.Models)+s.Unnamed > 0 {
		says := "  with it go the names of " + plural(len(s.Models), "model") + " its patterns match"
		if s.Unnamed > 0 {
			says += fmt.Sprintf(", and that there are %d more", s.Unnamed)
		}
		fmt.Println(muted.Render(says))
	}
	if m.Description == "" && g.Note != "" {
		fmt.Println(muted.Render("  its note stays here: --about <text> adds a description, which anyone with the link can read"))
	}
	return nil
}

// mergeMeta is what a group shared already is shared again with: the
// words it had, but for those flags named anew.
func mergeMeta(old, now groupshare.Meta, args []string) groupshare.Meta {
	named := func(fs ...string) bool {
		for _, a := range args {
			for _, f := range fs {
				if a == f {
					return true
				}
			}
		}
		return false
	}
	if !named("--about", "--description") {
		now.Description = old.Description
	}
	if !named("--by", "--author") {
		now.Author = old.Author
	}
	if !named("--title") {
		now.Title = old.Title
	}
	if !named("--unlisted") {
		now.Public = old.Public
	}
	return now
}

// groupTokenCmd: `magpie group token <id> [--out <file>]`: the management
// token of the link group <id> is shared at, for another computer of the
// user's (groupManage), the Routing page's Copy management token. It goes
// to stdout alone, or to a new file only the user reads; what it can do is
// said on stderr.
func groupTokenCmd(rest []string) error {
	usage := "magpie group token <id> [--out <file>]"
	var id, out string
	for i := 0; i < len(rest); i++ {
		switch a := rest[i]; a {
		case "--out":
			if i+1 >= len(rest) {
				return errors.New(usage)
			}
			i++
			out = rest[i]
		case "-h", "--help":
			fmt.Println(usage)
			return nil
		default:
			if strings.HasPrefix(a, "-") || id != "" {
				return fmt.Errorf("magpie group token has no %q\n%s", a, usage)
			}
			id = a
		}
	}
	if id == "" {
		return errors.New(usage)
	}
	g, err := findGroup(id)
	if err != nil {
		return err
	}
	tok, err := groupshare.Token(g.ID)
	if err != nil {
		return err
	}
	from := ""
	if out == "" {
		fmt.Println(tok)
	} else {
		// never over a file there: another's mode would stay, and so may
		// who else reads it
		f, err := os.OpenFile(out, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			return err
		}
		_, err = f.WriteString(tok + "\n")
		if err = errors.Join(err, f.Close()); err != nil {
			_ = os.Remove(out)
			return err
		}
		from = " < " + filepath.Base(out)
	}
	fmt.Fprintln(os.Stderr, muted.Render("  anyone who has it can change or take down the share. On the other computer: magpie group import -"+from))
	return nil
}

// groupManage has this computer manage the share tok is the management
// token of: with group into, with a group added from the share (add), or,
// told neither, with the group it belongs to here, when there is no doubt
// which that is.
func groupManage(tok, into string, add bool) error {
	ctx := context.Background()
	switch {
	case into != "":
		g, err := findGroup(into)
		if err != nil {
			return err
		}
		into = g.ID
	case !add:
		p, err := groupshare.Check(ctx, tok)
		if err != nil {
			return err
		}
		gid, sure := groupshare.Belongs(p)
		if gid != "" && !sure {
			return fmt.Errorf("group %s here has the share's id and not its content, so say which it is: --to %s keeps yours as the group of this share, --add adds the share's as another", gid, gid)
		}
		into = gid
	}
	var res *provider.Imported
	m, err := groupshare.Manage(ctx, tok, into, func(p groupshare.Page) (string, error) {
		s, err := p.Shared()
		if err != nil {
			return "", err
		}
		s, _ = groupshare.Worded(s, &p, false)
		r, err := importShared(s, false)
		res = &r
		return r.ID, err
	})
	if err != nil {
		return err
	}
	if res != nil {
		saidImported(*res)
		into = res.ID
	}
	g, err := findGroup(into)
	if err != nil {
		return err
	}
	fmt.Println(green.Render("✓"), "this computer manages", bold.Render(m.URL), "with", bold.Render(g.Name), muted.Render("· magpie group share "+g.ID+" updates it, --stop takes it down"))
	return nil
}

// groupImportCmd: `magpie group import <link|text|-> [--over <id>]`: a
// group shared on usemagpie.ai, or as text, added as a group of the
// user's; --over replaces group <id> with it (the author's newer version).
// Given a share's management token (groupTokenCmd), this computer manages
// that share, with group --to or one added (--add); the token is read from
// stdin, or asked for unseen, and refused as an argument.
func groupImportCmd(rest []string) error {
	usage := "magpie group import <usemagpie.ai/g/… link | shared text | -> [--over <id>]\n       magpie group import [-] --to <id> | --add   (a share's management token, from stdin)"
	var src, into, to string
	add := false
	for i := 0; i < len(rest); i++ {
		switch a := rest[i]; a {
		case "--to":
			if i+1 >= len(rest) {
				return errors.New(usage)
			}
			i++
			to = rest[i]
		case "--add":
			add = true
		case "--over":
			if i+1 >= len(rest) {
				return errors.New(usage)
			}
			i++
			into = rest[i]
		case "-h", "--help":
			fmt.Println(usage)
			return nil
		default:
			// a flag it doesn't know is never taken as the text
			if strings.HasPrefix(a, "-") && a != "-" {
				return fmt.Errorf("magpie group import has no %q\n%s", a, usage)
			}
			if src != "" {
				src += " "
			}
			src += a
		}
	}
	if groupshare.IsToken(src) {
		return errors.New("a management token is a secret, and the shell keeps what is typed in its history: give it on stdin (magpie group import - < file), or leave it out with --to <id> or --add and magpie asks for it")
	}
	manage := to != "" || add
	switch {
	case src == "" && manage:
		var err error
		if src, err = secret("management token", "Management token: ", false); err != nil {
			return err
		}
	case src == "-":
		b, err := io.ReadAll(io.LimitReader(os.Stdin, 1<<20))
		if err != nil {
			return err
		}
		src = string(b)
	}
	if strings.TrimSpace(src) == "" || to != "" && add || manage && into != "" {
		return errors.New(usage)
	}
	if groupshare.IsToken(src) {
		if into != "" {
			return errors.New("--over replaces a group with a shared one; a management token goes with --to <id>, or --add")
		}
		return groupManage(src, to, add)
	}
	if manage {
		return errors.New("--to and --add go with a share's management token (magpie group token <id> on the computer that shared it), and this isn't one")
	}
	ctx := context.Background()
	var page *groupshare.Page
	var s provider.SharedGroup
	if id := groupshare.LinkID(src); id != "" {
		p, err := groupshare.Fetch(ctx, id)
		if err != nil {
			return err
		}
		if s, err = p.Shared(); err != nil {
			return err
		}
		page = &p
	} else {
		var err error
		if s, err = provider.ReadShared(src); err != nil {
			return err
		}
	}
	over := false
	if into != "" {
		g, err := findGroup(into)
		if err != nil {
			return err
		}
		s.Group.ID, over = g.ID, true
	}
	s, own := groupshare.Worded(s, page, over)
	res, err := importShared(s, over)
	if err != nil {
		return err
	}
	if page != nil {
		if err := groupshare.Imported(res.ID, *page, own); err != nil {
			return err
		}
	}
	saidImported(res)
	g, err := findGroup(res.ID)
	if err != nil {
		return err
	}
	return showGroup(g)
}

// importShared imports s, its patterns of a provider that isn't here taken
// from the one here that is clearly it (provider.WithPatterns), over, as
// the group it replaces has them.
func importShared(s provider.SharedGroup, over bool) (provider.Imported, error) {
	var kept map[string]string
	if over {
		kept = groupshare.Patterns(s.Group.ID)
	}
	res, err := provider.ImportShared(s, provider.WithPatterns(s, nil, kept, over), over)
	if err == nil {
		err = groupshare.KeepPatterns(res.ID, res.Patterns)
	}
	return res, err
}

// saidImported says what importing a shared group made, and what of it
// was left out.
func saidImported(res provider.Imported) {
	verb := "added"
	if res.Replaced {
		verb = "replaced"
	}
	fmt.Println(green.Render("✓"), verb, bold.Render(res.Name), muted.Render("· agents pick it as group/"+res.ID))
	for _, i := range res.Instead {
		fmt.Println(muted.Render("  " + i))
	}
	for _, p := range res.NoMatch {
		says := "matches nothing in your magpie now"
		if as := provider.PatternOf(p, "<provider>"); as != p {
			says += ": add its provider, or take the same models of one you have with magpie group set " + res.ID + " " + quoteArg("models+="+as) + " " + quoteArg("models-="+p)
		}
		fmt.Println(amber.Render("!"), p, says)
	}
	if len(res.Missing) > 0 {
		fmt.Println(amber.Render("!"), "left out, not in your magpie:", strings.Join(res.Missing, ", "))
	}
	if res.Rules > 0 {
		fmt.Println(amber.Render("!"), res.Rules, "rules left out with them")
	}
	if res.Classifier != "" {
		fmt.Println(amber.Render("!"), "classifies with", res.Classifier+": magpie picked it, as you can't ask the one the group names. Change it with magpie group set "+res.ID+" classifier=<model>")
	}
}
