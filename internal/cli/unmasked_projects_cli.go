package cli

import (
	"path/filepath"
	"strings"

	"github.com/yetone/magpie/internal/projectmask"
	"github.com/yetone/magpie/internal/settings"
	fmt "github.com/yetone/magpie/internal/termsafe/termfmt"
)

const unmaskedProjectsUsage = "usage: magpie settings unmasked-projects [list|add <folder>|remove <folder>] [--json]"

// projectRow is one folder as `magpie settings unmasked-projects --json`
// gives it.
type projectRow struct {
	Dir string `json:"dir"`
	// Missing: not on this computer now, so no request is of it
	Missing bool `json:"missing,omitempty"`
}

// unmaskedProjects is `magpie settings unmasked-projects …`: the projects
// whose requests go to vendors as written while masking is on (#10565), the
// list Settings › Privacy & Security has.
func unmaskedProjects(args []string, asJSON bool) error {
	action, dir := "list", ""
	switch {
	case len(args) == 0:
	case len(args) == 1 && (args[0] == "list" || args[0] == "ls"):
	case len(args) == 2 && (args[0] == "add" || args[0] == "remove" || args[0] == "rm"):
		action = args[0]
		var err error
		if dir, err = typedFolder(args[1]); err != nil {
			return fmt.Errorf("%w: nothing was changed", err)
		}
	default:
		return fmt.Errorf("%s: nothing was changed", unmaskedProjectsUsage)
	}
	say := ""
	switch action {
	case "add":
		listed, already, err := projectmask.Add(dir)
		if err != nil {
			return fmt.Errorf("%w: nothing was changed", err)
		}
		say = "is sent unmasked: vendors get this project's requests as written"
		if already {
			say = "was in the list already"
		}
		dir = listed
	case "remove", "rm":
		was, err := projectmask.Remove(dir)
		if err != nil {
			return fmt.Errorf("%w: nothing was changed", err)
		}
		if was == "" {
			return fmt.Errorf("%s isn't in the list: nothing was changed", tilde(dir))
		}
		dir, say = was, "is masked as every other folder is"
	}
	if say != "" && !asJSON {
		fmt.Println(green.Render("✓"), bold.Render(tilde(dir)), say)
		return nil
	}
	s, err := settings.LoadChecked()
	if err != nil {
		return err
	}
	rows := make([]projectRow, len(s.UnmaskedProjects))
	for i, d := range s.UnmaskedProjects {
		rows[i] = projectRow{Dir: d, Missing: projectmask.Of([]string{d}, d) == ""}
	}
	if asJSON {
		return printJSON(rows)
	}
	if len(rows) == 0 {
		fmt.Println(muted.Render("no project is sent unmasked"))
	}
	for _, r := range rows {
		if r.Missing {
			fmt.Println(tilde(r.Dir), muted.Render("(not on this computer now)"))
			continue
		}
		fmt.Println(tilde(r.Dir))
	}
	return nil
}

// typedFolder is a folder as given to a command: ~ is the home folder, and
// one not named whole is in the folder the command runs in.
func typedFolder(raw string) (string, error) {
	if strings.TrimSpace(raw) == "" {
		return "", fmt.Errorf("name a folder")
	}
	dir, err := projectmask.Typed(raw)
	if err != nil {
		return "", err
	}
	return filepath.Abs(dir)
}
