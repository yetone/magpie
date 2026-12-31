package cli

import (
	"encoding/json"
	"io"
	"os"
	"strconv"
	"strings"
	"unicode"

	"github.com/yetone/magpie/internal/library"
	fmt "github.com/yetone/magpie/internal/termsafe/termfmt"
)

// projectExportCmd is magpie library project export <dir> [file] (#7278).
func projectExportCmd(rest []string, usage func() error) error {
	if len(rest) < 1 || len(rest) > 2 || strings.HasPrefix(rest[0], "-") {
		return usage()
	}
	dir, err := projectDir(rest[0])
	if err != nil {
		return err
	}
	e, err := library.ExportProject(dir)
	if err != nil {
		return err
	}
	b, err := json.MarshalIndent(e, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	if len(rest) == 1 || rest[1] == "-" {
		_, err = os.Stdout.Write(b)
		return err
	}
	if err := os.WriteFile(rest[1], b, 0o600); err != nil {
		return err
	}
	fmt.Println(green.Render("✓"), dir, "→", rest[1])
	return nil
}

// projectApplyCmd is magpie library project apply <file|-> <dir> [--yes].
// What the export brings that an agent would run or follow is printed
// first, and applied only once the user says yes: at the question, or with
// --yes.
func projectApplyCmd(rest []string, usage func() error) error {
	rest, yes := takeYes(rest)
	if len(rest) != 2 || rest[0] != "-" && strings.HasPrefix(rest[0], "-") || strings.HasPrefix(rest[1], "-") {
		return usage()
	}
	var (
		b   []byte
		err error
	)
	if rest[0] == "-" {
		b, err = io.ReadAll(os.Stdin)
	} else {
		b, err = os.ReadFile(rest[0])
	}
	if err != nil {
		return err
	}
	var e library.ProjectExport
	if err := json.Unmarshal(b, &e); err != nil {
		return fmt.Errorf("%s: %w", rest[0], err)
	}
	dir, err := library.ProjectPath(rest[1])
	if err != nil {
		return err
	}
	out, err := library.ApplyProject(dir, &e, func(b *library.ExportBrings) error {
		sayBrings(dir, b)
		if yes {
			return nil
		}
		// an export read from stdin leaves nowhere to answer
		if rest[0] == "-" || !promptTerminal(int(os.Stdin.Fd())) {
			return fmt.Errorf("nothing was applied; if you trust what is listed above, run magpie library project apply --yes %s %s", quoteArg(rest[0]), quoteArg(rest[1]))
		}
		ctx, stop := interruptContext()
		defer stop()
		if !sayYes(ctx, "Apply it? [y/N] ") {
			return fmt.Errorf("nothing was applied")
		}
		return nil
	})
	if err != nil {
		return err
	}
	var problems []library.Problem
	for _, r := range out.Res {
		problems = append(problems, r.Problems...)
	}
	for _, s := range out.Saved {
		fmt.Println(green.Render("+"), s, muted.Render("saved in the library, for no agent of its own"))
	}
	if err := projectOutcome(dir, nil, &library.Result{Problems: problems}); err != nil {
		return err
	}
	for _, m := range out.Missing {
		fmt.Println(amber.Render("!"), m)
	}
	if len(out.Missing) > 0 {
		return fmt.Errorf("%d of the export's choices left out of %s", len(out.Missing), dir)
	}
	fmt.Println(green.Render("✓"), dir, "has what the export has")
	return nil
}

// sayBrings lists what an export brings to dir, each command in full: the
// user is about to say whether agents may run it.
func sayBrings(dir string, b *library.ExportBrings) {
	fmt.Println(amber.Render("!"), "the export brings these to", plainly(dir)+muted.Render(", for its agents to run or follow:"))
	for _, h := range b.Hooks {
		at := h.Event
		if h.Matcher != "" {
			at += " " + h.Matcher
		}
		fmt.Println("  hook", plainly(h.Name), muted.Render("runs on "+plainly(at)+":"))
		sayText(h.Command, 0)
	}
	for _, src := range b.Pi {
		fmt.Println("  Pi package", plainly(src), muted.Render("installed by Pi when it next starts there"))
	}
	for _, id := range b.ClaudePlugins {
		fmt.Println("  Claude Code plugin", plainly(id), muted.Render("turned on there"))
	}
	for _, s := range b.Subagents {
		fmt.Println("  subagent", plainly(s.Name)+muted.Render(", with the prompt:"))
		sayText(s.Prompt, 12)
	}
	if b.Instr != "" {
		fmt.Println("  instructions:")
		sayText(b.Instr, 12)
	}
}

// sayText prints s under the line before it, every line of it indented so
// that none passes for one of magpie's, and says how many it left out when
// it has more than most (0 for all of them).
func sayText(s string, most int) {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	left := 0
	if most > 0 && len(lines) > most {
		left = len(lines) - most
		lines = lines[:most]
	}
	for _, l := range lines {
		fmt.Println("      " + plainly(l))
	}
	if left > 0 {
		fmt.Println(muted.Render(fmt.Sprintf("      and %d more lines, in the export", left)))
	}
}

// plainly is s with every character that wouldn't be seen, or would change
// how the rest is seen (U+202E turns the text after it round), written as
// its escape.
func plainly(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r != '\t' && (unicode.IsControl(r) || r == '\u2028' || r == '\u2029' ||
			unicode.In(r, unicode.Cf, unicode.Variation_Selector, unicode.Other_Default_Ignorable_Code_Point)) {
			q := strconv.QuoteRuneToASCII(r)
			b.WriteString(q[1 : len(q)-1])
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}
