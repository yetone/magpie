package cli

import (
	"bufio"
	"errors"
	"maps"
	"os"
	"slices"
	"strings"
	"sync"

	"golang.org/x/term"

	"github.com/yetone/magpie/internal/backup"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/provider"
	fmt "github.com/yetone/magpie/internal/termsafe/termfmt"
)

// backupCmd writes every provider, setting, profile and agent model, and
// the library, and the usage history, to one file sealed with a passphrase:
// magpie backup [--no-keys] [--no-library] [--no-skills] [--no-mcp]
// [--no-usage] [--sign-ins [--move-sign-ins]] [--agent-settings] [file].
func backupCmd(args []string) error {
	keys, lib, use, signIns, agentFiles, file := true, true, true, false, false, ""
	move := false
	skills, mcp := true, true
	for _, a := range args {
		switch {
		case a == "--no-keys":
			keys = false
		case a == "--no-library":
			lib = false
		case a == "--no-skills":
			skills = false
		case a == "--no-mcp":
			mcp = false
		case a == "--no-usage":
			use = false
		case a == "--sign-ins":
			signIns = true
		case a == "--move-sign-ins":
			signIns, move = true, true
		case a == "--agent-settings":
			agentFiles = true
		case strings.HasPrefix(a, "-"):
			return fmt.Errorf("unknown flag %s (magpie backup [--no-keys] [--no-library] [--no-skills] [--no-mcp] [--no-usage] [--sign-ins [--move-sign-ins]] [--agent-settings] [file])", a)
		case file == "":
			file = a
		default:
			return errors.New("usage: magpie backup [--no-keys] [--no-library] [--no-skills] [--no-mcp] [--no-usage] [--sign-ins [--move-sign-ins]] [--agent-settings] [file]")
		}
	}
	if file == "" {
		file = "magpie" + backup.Ext
	}
	b, err := backup.Collect(keys, version)
	if err != nil {
		return err
	}
	if !lib {
		b.Library = nil
	}
	b.Library = b.Library.Leaving(backup.LibraryOff(&skills, &mcp)...)
	if use {
		if err := backup.WithUsage(&b); err != nil {
			return fmt.Errorf("the usage history couldn't be read, so no backup was made (magpie backup --no-usage leaves it out): %w", err)
		}
	}
	if signIns {
		if err := backup.WithSignIns(&b); err != nil {
			return fmt.Errorf("the sign-ins couldn't be read, so no backup was made: %w", err)
		}
	}
	if agentFiles {
		backup.WithAgentFiles(&b)
	}
	backup.WithPluginsLeft(&b)
	pass, err := passphrase("Passphrase for the backup: ", true)
	if err != nil {
		return err
	}
	var mv *provider.SignInsMove
	if move {
		if mv, err = provider.MoveSignIns(b.SignIns); err != nil {
			return fmt.Errorf("no backup was made: %w", err)
		}
	}
	data, err := backup.Seal(b, pass)
	if err != nil {
		mv.Done(false)
		return err
	}
	if err := edit.WriteAtomic(file, data); err != nil {
		mv.Done(false)
		return err
	}
	os.Chmod(file, 0o600)
	moved, err := mv.Done(true)
	if err != nil {
		// this computer still has them, so the file mustn't
		os.Remove(file)
		return fmt.Errorf("no backup was made: %w", err)
	}
	what := "with their keys"
	if !keys {
		what = "without keys"
	}
	fmt.Printf("%s %s: %d providers %s, %d profiles, %d agent settings",
		green.Render("saved"), file, len(b.Providers), what, len(b.Profiles), len(b.Agents))
	if l := b.Library; l != nil {
		fmt.Print("; library: ")
		var in []string
		if !l.Leaves(library.PartMCP) {
			in = append(in, fmt.Sprintf("%d MCP servers", len(l.MCP)))
		}
		if !l.Leaves(library.PartSkills) {
			in = append(in, fmt.Sprintf("%d skills", len(l.Skills)))
		}
		if len(in) == 0 {
			in = append(in, "no skills or MCP servers")
		}
		fmt.Print(strings.Join(in, ", "))
		if l.Subagents != nil && len(*l.Subagents) > 0 {
			fmt.Printf(", %d subagents", len(*l.Subagents))
		}
		if l.Commands != nil && len(*l.Commands) > 0 {
			fmt.Printf(", %d slash commands", len(*l.Commands))
		}
		if l.Rules != nil && len(*l.Rules) > 0 {
			fmt.Printf(", %d rules", len(*l.Rules))
		}
		if l.Hooks != nil && len(*l.Hooks) > 0 {
			fmt.Printf(", %d hooks", len(*l.Hooks))
		}
	}
	if u := b.Usage; u != nil {
		fmt.Printf("; usage history: %d calls", u.Calls)
	}
	if s := b.SignIns; s != nil {
		fmt.Printf("; %d sign-ins", len(s.Logins)+len(s.Plugins))
	}
	if fs := b.AgentFiles; fs != nil {
		n := 0
		for _, f := range *fs {
			n += len(f.Keys)
		}
		fmt.Printf("; %d agents' own settings (%d keys)", len(*fs), n)
	}
	fmt.Println()
	if b.SignIns != nil {
		fmt.Println(muted.Render("The subscriptions' and plugins' sign-ins are in it, sealed with the passphrase: anyone with the file and the passphrase can use those accounts. Keep the passphrase: without it the file can't be opened."))
		if len(moved) > 0 {
			fmt.Println(muted.Render("Moved into it: the sign-ins of " + strings.Join(moved, ", ") + ". This computer no longer uses them; import the file on one computer only."))
		}
		if stay := slices.Compact(slices.Sorted(maps.Values(b.SignIns.Stay))); len(stay) > 0 {
			fmt.Println(muted.Render("Not in it: the sign-ins of " + strings.Join(stay, ", ") + ". Their sign-in works on one computer at a time, so sign in to them on the other machine, or move them with --move-sign-ins."))
		}
		if local := slices.Compact(slices.Sorted(maps.Values(b.SignIns.Local))); len(local) > 0 {
			fmt.Println(muted.Render(strings.Join(local, ", ") + ": the sign-ins taken from the vendor's app on this computer renew only from that app, so they stay here. On the other machine, sign in to them with the browser or with the app there (magpie accounts add <plugin>)."))
		}
	} else {
		fmt.Println(muted.Render("Subscriptions are not in it: sign in to them on the other machine (or back up with --sign-ins). Keep the passphrase: without it the file can't be opened."))
	}
	if len(b.PluginsLeft) > 0 {
		fmt.Println(muted.Render("Plugins added from a folder or file aren't in the backup: " + strings.Join(backup.ShownNames(b.PluginsLeft), ", ") + ". To use them on another computer, copy them there and add them with magpie plugin add <path>."))
	}
	return nil
}

// restoreCmd puts a backup in: magpie restore [--plugins|--no-plugins]
// [--no-agents] [--no-library] [--no-skills] [--no-mcp] [--no-usage]
// [--no-sign-ins] [--no-agent-settings] <file>.
func restoreCmd(args []string) error {
	parts, file := backup.All, ""
	// a key made here may be what another computer sends this one
	parts.KeepKeysHere = true
	skills, mcp := true, true
	installPlugins, askPlugins := false, true
	for _, a := range args {
		switch {
		case a == "--plugins":
			installPlugins, askPlugins = true, false
		case a == "--no-plugins":
			installPlugins, askPlugins = false, false
		case a == "--no-agents":
			parts.Agents = false
		case a == "--no-library":
			parts.Library = false
		case a == "--no-skills":
			skills = false
		case a == "--no-mcp":
			mcp = false
		case a == "--no-usage":
			parts.Usage = false
		case a == "--no-sign-ins":
			parts.SignIns = false
		case a == "--no-agent-settings":
			parts.AgentFiles = false
		case strings.HasPrefix(a, "-"):
			return fmt.Errorf("unknown flag %s (magpie restore [--plugins|--no-plugins] [--no-agents] [--no-library] [--no-skills] [--no-mcp] [--no-usage] [--no-sign-ins] [--no-agent-settings] <file>)", a)
		case file == "":
			file = a
		default:
			return errors.New("usage: magpie restore [--plugins|--no-plugins] [--no-agents] [--no-library] [--no-skills] [--no-mcp] [--no-usage] [--no-sign-ins] [--no-agent-settings] <file>")
		}
	}
	if file == "" {
		return errors.New("usage: magpie restore [--plugins|--no-plugins] [--no-agents] [--no-library] [--no-skills] [--no-mcp] [--no-usage] [--no-sign-ins] [--no-agent-settings] <file>")
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	pass, err := passphrase("Passphrase: ", false)
	if err != nil {
		return err
	}
	b, err := backup.Open(data, pass)
	if err != nil {
		return err
	}
	b.Library = b.Library.Leaving(backup.LibraryOff(&skills, &mcp)...)
	if specs := b.NewPlugins(); installPlugins || askPlugins && restorePlugins(specs) {
		parts.Plugins = specs
	}
	r, err := backup.Restore(b, parts)
	if err != nil {
		return err
	}
	fmt.Printf("%s providers: %d added, %d replaced", green.Render("restored"), r.Added, r.Replaced)
	if r.Settings {
		fmt.Print("; settings")
	}
	fmt.Printf("; %d profiles; %d agent settings changed", r.Profiles, r.Agents)
	if r.Library {
		fmt.Print("; library")
	}
	if r.Usage != nil {
		fmt.Printf("; usage history: %d calls added", *r.Usage)
	}
	if s := r.SignIns; s != nil {
		fmt.Printf("; sign-ins: %d added, %d updated, %d kept as they are here", s.Added, s.Updated, s.Kept)
		if s.Codex {
			fmt.Print(" (Codex signed in)")
		}
	}
	if a := r.AgentFiles; a != nil && len(a.Written) > 0 {
		fmt.Printf("; agents' own settings: %s", strings.Join(a.Written, ", "))
	}
	fmt.Println()
	if a := r.AgentFiles; a != nil {
		if a.Backup != "" {
			fmt.Println(muted.Render("The agents' settings files as they were are in " + a.Backup))
		}
		for _, p := range a.Problems {
			fmt.Println(muted.Render(fmt.Sprintf("%s's settings: %s", p.Agent, p.Error)))
		}
	}
	if len(r.NeedKey) > 0 {
		fmt.Println(muted.Render("Needs a key (magpie provider key <id>): " + strings.Join(r.NeedKey, ", ")))
	}
	if s := r.SignIns; s != nil && len(s.Stay) > 0 {
		fmt.Println(muted.Render("Not in the backup: the sign-ins of " + strings.Join(s.Stay, ", ") + ". Their sign-in works on one computer at a time, so they are still signed in on the computer the backup was made on. To use them here, back up there with --move-sign-ins, or sign in to them here (magpie accounts add <plugin>)."))
	}
	if s := r.SignIns; s != nil && len(s.Local) > 0 {
		fmt.Println(muted.Render(strings.Join(s.Local, ", ") + ": the sign-ins taken from the vendor's app on the computer the backup was made on renew only from that app, so they don't last here. Sign in to them here with the browser or with the app on this computer (magpie accounts add <plugin>)."))
	}
	if len(r.SignIn) > 0 {
		fmt.Println(muted.Render("The backup's settings use these, not signed in on this computer (a backup carries settings, not sign-ins; to use one here: magpie accounts add <id>): " + strings.Join(r.SignIn, ", ")))
	}
	if len(r.Plugins) > 0 {
		fmt.Println(muted.Render("Plugins added: " + strings.Join(r.Plugins, ", ")))
	}
	for _, spec := range slices.Sorted(maps.Keys(r.PluginErrors)) {
		fmt.Println(muted.Render(fmt.Sprintf("Couldn't add the plugin %s: %s", spec, r.PluginErrors[spec])))
	}
	if len(r.PluginsSkipped) > 0 {
		fmt.Println(muted.Render("Plugins not installed: " + strings.Join(r.PluginsSkipped, ", ") + ". To install them, run it again with --plugins, or add one with magpie plugin add <plugin>."))
	}
	if len(r.PluginsLeft) > 0 {
		fmt.Println(muted.Render("Plugins added from a folder or file aren't in the backup: " + strings.Join(r.PluginsLeft, ", ") + ". To use them here, copy them from the other computer and add them with magpie plugin add <path>."))
	}
	for _, p := range r.LibraryProblems {
		fmt.Println(muted.Render(fmt.Sprintf("Library: %s couldn't get %s: %s", p.Agent, p.What, p.Error)))
	}
	if len(r.Skipped) > 0 {
		fmt.Println(muted.Render("Left as they are (agent not here, or its model can't be reached yet): " + strings.Join(r.Skipped, ", ")))
	}
	return nil
}

// restorePlugins names the plugins of a backup that aren't here and asks
// once whether to install them. With no terminal to ask on none is, and
// the restore says how (--plugins).
func restorePlugins(specs []string) bool {
	if len(specs) == 0 || !promptTerminal(int(os.Stdin.Fd())) {
		return false
	}
	fmt.Println("Plugins in the backup that aren't on this computer yet:")
	for _, s := range specs {
		fmt.Println("  · " + s)
	}
	fmt.Print("Install them? [Y/n] ")
	line, err := stdin().ReadString('\n')
	a := strings.ToLower(strings.TrimSpace(line))
	return err == nil && (a == "" || a == "y" || a == "yes")
}

// passphrase reads one from the terminal without echo, asked twice when
// it is being set; piped in, it is the next line of stdin.
func passphrase(prompt string, confirm bool) (string, error) {
	return secret("passphrase", prompt, confirm)
}

// stdin is read through one reader, so a second secret piped in is the
// second line and not lost to the first one's buffer. The reader is made
// over os.Stdin as it is when first read, never at package init: package
// variables are set before any init runs, and on Windows the desktop
// build's init (console_windows.go) only then swaps in the terminal's
// CONIN$. A reader made earlier keeps the invalid handle, and every
// prompt fails with "read /dev/stdin: The handle is invalid".
var (
	stdinMu   sync.Mutex
	stdinFile *os.File
	stdinBuf  *bufio.Reader
)

func stdin() *bufio.Reader {
	stdinMu.Lock()
	defer stdinMu.Unlock()
	if stdinBuf == nil || stdinFile != os.Stdin {
		stdinFile, stdinBuf = os.Stdin, bufio.NewReader(os.Stdin)
	}
	return stdinBuf
}

// secret reads what (a passphrase, a password) as passphrase does; piped
// in, it is the next line of stdin.
func secret(what, prompt string, confirm bool) (string, error) {
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) {
		line, err := stdin().ReadString('\n')
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			if err != nil {
				return "", fmt.Errorf("no %s on stdin: %w", what, err)
			}
			return "", fmt.Errorf("the %s is empty", what)
		}
		return line, nil
	}
	read := func(p string) (string, error) {
		fmt.Fprint(os.Stderr, p)
		b, err := term.ReadPassword(fd)
		fmt.Fprintln(os.Stderr)
		return string(b), err
	}
	pass, err := read(prompt)
	if err != nil {
		return "", err
	}
	if pass == "" {
		return "", fmt.Errorf("the %s is empty", what)
	}
	if confirm {
		again, err := read("Again: ")
		if err != nil {
			return "", err
		}
		if again != pass {
			return "", fmt.Errorf("the %ss differ", what)
		}
	}
	return pass, nil
}
