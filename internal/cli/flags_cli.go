package cli

import (
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/claudetui"
	"github.com/yetone/magpie/internal/codexrelay"
	fmt "github.com/yetone/magpie/internal/termsafe/termfmt"
)

// knownFlags is every flag a magpie command takes, by its name before any
// "=". A word past the command that starts with "-" and isn't one of
// them is a typo or a flag of another program, never a name, a key or a
// model to save (#8932: `magpie gateway-key add --readonly` made a
// full-access key named "--readonly", `magpie provider key <id> --bogus`
// saved "--bogus" as the API key). TestKnownFlagsCoverParsers fails when
// a parser compares a word to a flag missing here. Made when a command
// first checks its words: a status line or an MCP server never does.
var knownFlags = sync.OnceValue(func() map[string]bool {
	m := map[string]bool{}
	for _, f := range strings.Fields(`
		--about --access --access-only --account --accounts --add --addr --agent --agent-settings --all
		--amount --as --audience --author --auto --balance --by --cache-reads --cap --card
		--careful --claim --clear --codex --confirm --context --cost --csv --ctx
		--data-after --days --default --default-role --description --effort --efforts --email
		--environment --error --expiring --expiring-remove --file --find --folder
		--follow --for --force --format --from --full --gateway --gone --help --home
		--host --images --invite --invite-email --invite-link --issuer --json --keep-data --keep-files --key --key-env --lan
		--last --levels --limit --lines --local --max-chars --max-output --max-uses --mirror
		--model --models --move-sign-ins --multimodal --name --new --no-agent-settings --no-agents
		--no-backup --no-keys --no-library --no-mcp --no-open --no-plugins --no-provider-picks
		--no-sign-ins --no-skills --no-tls --no-usage --no-web --off --only-picked
		--out --output --over --owner --path --plugins --profile --provider --provider-picks --proxy --quiet
		--read-only --reasoning --reasoning-override --ref --refill --remove --replace --replace-edits
		--repo --reset --reset-at --reset-day --role --seconds --seen --sessions --settings --show-new --sign-ins --stdin
		--stop --stop-at --text --tier --timeout --title --tls-cert --tls-key --to
		--tokens --ttl --unlisted --version --vision --wait --web --window --workspace
		--yes --zone
		-Embedding -a -d -e -f -h -j -key -m -n -o -q -r -v -y`) {
		m[f] = true
	}
	return m
})

// isFlag says whether a word is a flag rather than a value: it starts with
// "-", and is neither "-" alone (stdin, where a command reads it) nor a
// number.
func isFlag(s string) bool {
	if !strings.HasPrefix(s, "-") || s == "-" {
		return false
	}
	_, err := strconv.ParseFloat(s, 64)
	return err != nil
}

// notFlag refuses a flag where a command takes a name, a key or another
// value it saves: a flag magpie knows, typed where the value goes
// (`magpie save --force`), is never saved as one either.
func notFlag(v, what string) error {
	if isFlag(v) {
		return fmt.Errorf("%s is a flag, not %s: nothing was changed", v, what)
	}
	return nil
}

// notFlags is notFlag for each of a value's words.
func notFlags(words []string, what string) error {
	for _, w := range words {
		if err := notFlag(w, what); err != nil {
			return err
		}
	}
	return nil
}

// passesWords says whether the words after a command are another
// program's or a tool's, which take flags of their own: the MCP servers
// and helpers agents start, a tool's own flags, an MCP server's command
// in the library, and a provider's model edits (-id takes one out).
func passesWords(args []string) bool {
	switch args[0] {
	case "mcp", "fast-tools", "claude-mcp-helper", claudetui.Command, claudetui.StatusCommand, codexrelay.Command,
		"statusline", "tool", "tools", agent.DryRunArg:
		return true
	case "library", "lib":
		return len(args) > 2 && args[1] == "mcp" && (args[2] == "add" || args[2] == "here")
	case "provider":
		return len(args) > 1 && slices.Contains([]string{"models", "refresh", "fetch"}, args[1])
	}
	return false
}

// strayFlag is the first word of a command that looks like a flag no
// magpie command takes, "" when there is none. Words after "--" are
// values, and so are the words of a command that passes them on.
func strayFlag(args []string) string {
	if len(args) < 2 || strings.HasPrefix(args[0], "-") || passesWords(args) {
		return ""
	}
	for _, a := range args[1:] {
		if a == "--" {
			return ""
		}
		if !isFlag(a) {
			continue
		}
		name, _, _ := strings.Cut(a, "=")
		if !knownFlags()[name] {
			return a
		}
	}
	return ""
}
