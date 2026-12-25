package cli

import (
	"cmp"
	"encoding/json"
	"io"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/budget"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/oidc"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	fmt "github.com/yetone/magpie/internal/termsafe/termfmt"
)

func gatewayKeys(args []string) error { return gatewayKeysTo(os.Stdout, args) }

func gatewayKeysTo(out io.Writer, args []string) error {
	args = args[1:]
	if len(args) == 0 {
		args = []string{"list"}
	}
	action := args[0]
	if action == "limit" {
		access.MigrateLegacyLANKeyBestEffort()
		return gatewayKeyLimit(out, args[1:])
	}
	if action == "models" {
		access.MigrateLegacyLANKeyBestEffort()
		return gatewayKeyModels(out, args[1:])
	}
	if action == "aliases" {
		access.MigrateLegacyLANKeyBestEffort()
		return gatewayKeyAliases(out, args[1:])
	}
	if action == "accounts" {
		access.MigrateLegacyLANKeyBestEffort()
		return gatewayKeyAccounts(out, args[1:])
	}
	if action == "groups" || action == "group" {
		return gatewayKeyGroups(out, args[1:])
	}
	if action == "key-group" {
		access.MigrateLegacyLANKeyBestEffort()
		return gatewayKeyGroup(out, args[1:])
	}
	if action == "quotas" {
		access.MigrateLegacyLANKeyBestEffort()
		return gatewayKeyQuotas(out, args[1:])
	}
	if action == "kinds" {
		access.MigrateLegacyLANKeyBestEffort()
		return gatewayKeyKinds(out, args[1:])
	}
	if action == "concurrency" {
		access.MigrateLegacyLANKeyBestEffort()
		return gatewayKeyConcurrency(out, args[1:])
	}
	if action == "sessions" {
		access.MigrateLegacyLANKeyBestEffort()
		return gatewayKeySessions(out, args[1:])
	}
	if action == "skydive" {
		access.MigrateLegacyLANKeyBestEffort()
		return gatewayKeySkydive(out, args[1:])
	}
	if action == "tier" {
		access.MigrateLegacyLANKeyBestEffort()
		return gatewayKeyTier(out, args[1:])
	}
	if action == "levels" {
		access.MigrateLegacyLANKeyBestEffort()
		return gatewayKeyLevels(out, args[1:])
	}
	if action == "routing" {
		access.MigrateLegacyLANKeyBestEffort()
		return gatewayKeyRouting(out, args[1:])
	}
	if action == "redact" || action == "masking" {
		access.MigrateLegacyLANKeyBestEffort()
		return gatewayKeyRedact(out, args[1:])
	}
	if action == "mcp" {
		access.MigrateLegacyLANKeyBestEffort()
		return gatewayKeyMCP(out, args[1:])
	}
	if action == "access" {
		access.MigrateLegacyLANKeyBestEffort()
		return gatewayKeyAccess(out, args[1:])
	}
	if action == "admin" {
		access.MigrateLegacyLANKeyBestEffort()
		return gatewayKeyAdmin(out, args[1:])
	}
	if action == "memory" {
		access.MigrateLegacyLANKeyBestEffort()
		return gatewayKeyMemory(out, args[1:])
	}
	if action == "usage" {
		access.MigrateLegacyLANKeyBestEffort()
		return gatewayKeyUsage(out, args[1:])
	}
	if action == "library" {
		access.MigrateLegacyLANKeyBestEffort()
		return gatewayKeyLibrary(out, args[1:])
	}
	if action == "move" {
		access.MigrateLegacyLANKeyBestEffort()
		return gatewayKeyMove(out, args[1:])
	}
	if action == "issue" {
		access.MigrateLegacyLANKeyBestEffort()
		return gatewayKeyIssue(out, args[1:])
	}
	if action == "issuer" {
		access.MigrateLegacyLANKeyBestEffort()
		return gatewayKeyIssuer(out, args[1:])
	}
	if action == "oidc" {
		access.MigrateLegacyLANKeyBestEffort()
		return gatewayKeyOIDC(out, args[1:])
	}
	// add <name> --read-only: a key that reads stats and uses no model
	// (Steven on Discord: a desk display)
	readOnly := false
	if action == "add" {
		if i := slices.Index(args[1:], "--read-only"); i >= 0 {
			readOnly = true
			args = slices.Delete(slices.Clone(args), 1+i, 2+i)
		}
	}
	// add <name> --key <value>: the key keeps a value its clients already
	// send (love1sbug on X); rotate <id> --key <value> gives a key one
	// (isaac_bai on Discord); "--key -" reads it from stdin, out of the
	// shell's history
	var own string
	if (action == "add" || action == "rotate") && len(args) == 4 && args[2] == "--key" {
		own = args[3]
		if err := notFlag(own, "a key"); err != nil {
			return err
		}
		if own == "-" {
			b, err := io.ReadAll(io.LimitReader(os.Stdin, 4096))
			if err != nil {
				return err
			}
			own = strings.TrimSpace(string(b))
			if own == "" {
				return fmt.Errorf("no key came on stdin")
			}
		}
		args = args[:2]
	}
	if (action == "list" && len(args) != 1) || (action != "list" && len(args) != 2) {
		return fmt.Errorf("usage: magpie gateway-key list | add <name> [--key <value> | --key -] [--read-only] | rotate <id> [--key <value> | --key -] | remove <id> | limit <id> [list | off | reset [<n>] | remove <n> | [add] day|week|month|total|<N>d|<N>h|account [--reset-day <1-31> [--reset-at HH:MM] [--zone <IANA zone>]] [--account <provider>/<account> --window <name> [--stop-at <percent>]] [--tokens N] [--cost USD] [--cache-reads] [--model <provider>/<model>|<provider>/* ...]] | models <id> [all | none | <provider>/<model>|<provider>/*|re:<regexp> ...] | aliases <id> [none | <name>=<provider>/<model> ...] | accounts <id> [all | <provider>/<account>|<provider>/<key id> ...] | quotas <id> [on | off] | kinds <id> [all | chat] | concurrency <id> [<n> | off] | sessions <id> [<n> | off] | skydive <id> [<minutes> | off] | key-group <id> [<name> | none] | tier <id> [follow | standard | fast | ultrafast] | levels <id> [<lowest>|any <highest>|any | any] | routing <id> [follow | smart | order | drain | pace-drain | rotate | usage | pace | weight | free | fast | cheap | expiring | free-cheap | fit | <plugin>/<name>] | redact <id> [follow | on | off] | mcp <id> [all | none | <server>|<server>/<tool> ...] | access <id> [read-only | full] | usage <id> [on | off] | move <id> <place> | issue --ttl <duration> [--name <name>] [--models a,b] [--accounts a,b] [--tokens N] [--cost USD] [--read-only] [--from <id>] | issuer <id> [on | off] | oidc [list | add --key <id> --repo owner/name … | remove <rule id>]")
	}
	switch action {
	case "list", "add", "rotate", "remove":
	default:
		return fmt.Errorf("unknown gateway-key command %q", action)
	}
	access.MigrateLegacyLANKeyBestEffort()
	if action == "list" {
		keys, err := access.List()
		if err != nil {
			return err
		}
		w := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
		fmt.Fprintln(w, "ID\tNAME\tSTATE\tGATEWAY KEY\tLIMIT\tMODELS\tACCOUNTS\tACCESS")
		now := time.Now()
		// an account is shown by who is signed in, kept by its stable id (#905)
		names := provider.AccountNames()
		for _, k := range keys {
			state := "enabled"
			switch {
			case k.Off:
				state = "disabled"
			case !k.Expires.IsZero() && !now.Before(k.Expires):
				state = "expired"
			case !k.Expires.IsZero():
				state = "until " + k.Expires.Local().Format("01-02 15:04")
			}
			if k.Issuer != "" {
				state += " (issued by " + k.Issuer + ")"
			} else if k.Issues {
				state += ", issues keys"
			}
			// a key that names accounts and no model may use only its
			// accounts' providers' models (access.HeldModels)
			models := "all"
			if ms := access.HeldModels(k.Models, access.ExpandGroups(k.Accounts)); slices.Equal(ms, []string{access.NoModels}) {
				models = "none" // MCP servers only
			} else if len(ms) > 0 {
				models = strings.Join(ms, ",")
			}
			accounts := "all"
			if len(k.Accounts) > 0 {
				// a column: no space after each comma, as before
				accounts = strings.ReplaceAll(access.AccountsShown(names, k.Accounts), ", ", ",")
			}
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", k.ID, strings.Map(func(r rune) rune {
				if r < 32 || r == 127 {
					return ' '
				}
				return r
			}, k.Name), state, k.Masked, limitWords(k, now), models, accounts, accessWord(k))
		}
		return w.Flush()
	}
	in := access.Change{Key: args[1]}
	if action == "rotate" {
		in.Secret = own
	}
	if action == "add" {
		if strings.HasPrefix(args[1], "-") {
			return fmt.Errorf("usage: magpie gateway-key add <name> [--key <value> | --key -] [--read-only]")
		}
		in = access.Change{Name: args[1], Secret: own, ReadOnly: readOnly}
	}
	secret, err := access.Update(action+"-key", in)
	if err != nil {
		return err
	}
	if secret != "" {
		_, err = fmt.Fprintln(out, secret)
	} else {
		_, err = fmt.Fprintln(out, "Gateway key removed")
	}
	return err
}

// gatewayKeyLimit shows or sets a key's limits (#585, several since #2227):
//
//	magpie gateway-key limit <id> [list]                what it has used of each limit
//	magpie gateway-key limit <id> off                   no limit
//	magpie gateway-key limit <id> day|week|month|total|<N>d|<N>h|account [--reset-day <1-31> [--reset-at HH:MM] [--zone <IANA zone>]] [--account <provider>/<account> --window <name> [--stop-at <percent>]] [--tokens N] [--cost USD] [--cache-reads]
//	                                                    its only limit, or the one of several with that window
//	magpie gateway-key limit <id> add <window> [--tokens N] [--cost USD] [--cache-reads] [--model openai/*]
//	                                                    one more limit; a request passes only while every one has something left
//	magpie gateway-key limit <id> remove <n>            take off the nth limit
//	magpie gateway-key limit <id> reset [<n>]           count from 0 again, every limit or the nth; a new N-day or N-hour cycle from now (#1509)
//
// --reset-day (a month limit's) renews the month on that day rather than
// the 1st (OoopsHh on X), at --reset-at (00:00 when not given) in --zone
// (Settings' time zone when not given), as a provider key's spend cap
// with its own reset does: day 29 to 31 is a shorter month's last day.
//
// --model (again, or a comma list) makes a limit count only those models'
// calls, "<provider>/<model>" or "<provider>/*" (zola_xynb on X): a cap for
// one model or provider under one key, the key's other models served once
// it is spent.
//
// --stop-at (an account limit's) stops the key once the account's window
// is that much used, as last read (pppuuu on Discord), whatever the key
// spent itself; with no reading of it the key is refused too.
func gatewayKeyLimit(out io.Writer, args []string) error {
	usage := fmt.Errorf("usage: magpie gateway-key limit <id> [off | reset [<n>] | remove <n> | [add] day|week|month|total|<N>d|<N>h|account [--reset-day <1-31> [--reset-at HH:MM] [--zone <IANA zone>]] [--account <provider>/<account> --window <name> [--stop-at <percent>]] [--tokens N] [--cost USD] [--cache-reads] [--model <provider>/<model>|<provider>/* ...]]")
	if len(args) == 0 {
		return usage
	}
	id := args[0]
	if len(args) > 1 {
		keys, err := access.List()
		if err != nil {
			return err
		}
		i := slices.IndexFunc(keys, func(k access.Key) bool { return k.ID == id })
		if i < 0 {
			return fmt.Errorf("Key not found")
		}
		have := keys[i].Limits()
		// nth reads a limit's number as the list shows it, from 1
		nth := func(v string) (*int, error) {
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 || n > len(have) {
				if len(have) == 0 {
					return nil, fmt.Errorf("%s has no limit", keys[i].Name)
				}
				return nil, fmt.Errorf("a limit's number is 1 to %d, as `magpie gateway-key limit %s` lists them: %q", len(have), id, v)
			}
			n--
			return &n, nil
		}
		switch args[1] {
		case "list":
			if len(args) > 2 {
				return usage
			}
		case "reset":
			in := access.Change{Key: id}
			if len(args) > 3 {
				return usage
			}
			if len(args) == 3 {
				if in.Index, err = nth(args[2]); err != nil {
					return err
				}
			}
			if _, err := access.Update("reset-limit-key", in); err != nil {
				return err
			}
		case "off":
			if len(args) > 2 {
				return usage
			}
			if _, err := access.Update("limit-key", access.Change{Key: id}); err != nil {
				return err
			}
		case "remove":
			if len(args) != 3 {
				return usage
			}
			n, err := nth(args[2])
			if err != nil {
				return err
			}
			if _, err := access.Update("limit-key", access.Change{Key: id, Index: n}); err != nil {
				return err
			}
		case "add":
			if len(args) < 3 {
				return usage
			}
			lim, err := parseKeyLimit(args[2], args[3:], usage)
			if err != nil {
				return err
			}
			n := len(have)
			if _, err := access.Update("limit-key", access.Change{Key: id, Limit: lim, Index: &n}); err != nil {
				return err
			}
		default:
			lim, err := parseKeyLimit(args[1], args[2:], usage)
			if err != nil {
				return err
			}
			in := access.Change{Key: id, Limit: lim}
			// of several, the one counted in the same window is set; the
			// only one is replaced, as before #2227
			if len(have) > 1 {
				v, _ := lim.Valid()
				n := slices.IndexFunc(have, func(l *access.Limit) bool {
					return v != nil && l.Period == v.Period && l.Days == v.Days && l.Hours == v.Hours && sameMonthly(l.Monthly, v.Monthly) && l.Scope() == v.Scope() &&
						strings.EqualFold(l.Account, v.Account) && strings.EqualFold(l.AccountWindow, v.AccountWindow)
				})
				if n < 0 {
					return fmt.Errorf("%s has %d limits and none %s%s: add one with `magpie gateway-key limit %s add %s ...`, or take one off with `remove <n>`", keys[i].Name, len(have), perPhrase(v), onModels(v), id, args[1])
				}
				in.Index = &n
			}
			if _, err := access.Update("limit-key", in); err != nil {
				return err
			}
		}
	}
	keys, err := access.List()
	if err != nil {
		return err
	}
	i := slices.IndexFunc(keys, func(k access.Key) bool { return k.ID == id })
	if i < 0 {
		return fmt.Errorf("Key not found")
	}
	k, now := keys[i], time.Now()
	all := budget.All(k, now)
	if len(all) == 0 {
		_, err = fmt.Fprintf(out, "%s: no limit\n", k.Name)
		return err
	}
	w := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	fmt.Fprintf(w, "Key\t%s (%s)\n", k.Name, k.ID)
	for n, st := range all {
		if len(all) > 1 {
			fmt.Fprintf(w, "\t\n")
			fmt.Fprintf(w, "Limit %d\t%s, all must have something left\n", n+1, perPhrase(statusLimit(st)))
		}
		if len(st.Models) > 0 {
			fmt.Fprintf(w, "Models\t%s: only their calls count, and only requests for them are refused once it is spent\n", strings.Join(st.Models, ", "))
		}
		ends := st.Reset.Format("2006-01-02 15:04")
		if st.ResetUnknown {
			ends = "when the account's window resets (not readable now; counted from the earliest it can have begun)"
		}
		fmt.Fprintf(w, "Window\tthis %s, %s – %s (local time)\n", statusLimit(st).Per(), st.Start.Format("2006-01-02 15:04"), ends)
		if st.Unread != "" {
			// what a magpie serving the gateway holds the key to meanwhile,
			// the sum it read before, isn't known here
			fmt.Fprintf(w, "Used\tunknown: %s\n", st.Unread)
			if st.TokenLimit > 0 {
				fmt.Fprintf(w, "Tokens\t? used of %d\n", st.TokenLimit)
			}
			if st.CostLimit > 0 {
				fmt.Fprintf(w, "Cost\t? used of $%.2f\n", st.CostLimit)
			}
		} else if st.TokenLimit > 0 {
			counted := "input, output and cache writes"
			if st.CacheReads {
				counted += ", and cache reads"
			}
			fmt.Fprintf(w, "Tokens\t%d used of %d, %d left (%s)\n", st.Tokens, st.TokenLimit, st.TokensLeft, counted)
		} else {
			fmt.Fprintf(w, "Tokens\t%d used, no cap\n", st.Tokens)
		}
		unpriced := ""
		if st.Unpriced > 0 {
			unpriced = fmt.Sprintf(", %d calls without a known price not in it", st.Unpriced)
		}
		if st.Unread != "" {
			// said above
		} else if st.CostLimit > 0 {
			fmt.Fprintf(w, "Cost\t$%.2f used of $%.2f, $%.2f left (estimate at Usage prices%s)\n", st.Cost, st.CostLimit, st.CostLeft, unpriced)
		} else {
			fmt.Fprintf(w, "Cost\t$%.2f used, no cap (estimate%s)\n", st.Cost, unpriced)
		}
		if st.UsedPct > 0 {
			if st.AccountUsedUnknown {
				fmt.Fprintf(w, "Stop\tat %d%% of the account's window, whose use can't be read now (refused until it can)\n", st.UsedPct)
			} else {
				fmt.Fprintf(w, "Stop\tat %d%% of the account's window, %.0f%% used as last read\n", st.UsedPct, st.AccountUsed)
			}
		}
		state := "open"
		if st.Spent {
			until := st.Reset.Format("2006-01-02 15:04")
			if st.Period == "total" {
				until = "the limit is reset or raised"
			} else if st.ResetUnknown {
				until = "the account's window resets"
			}
			if st.Stopped && st.AccountUsedUnknown {
				until = "the account's window can be read"
			}
			state = "spent: requests are refused until " + until
			if len(st.Models) > 0 {
				state = "spent: requests for these models are refused until " + until
			}
		}
		fmt.Fprintf(w, "State\t%s\n", state)
	}
	return w.Flush()
}

// perPhrase is a limit's window as the CLI says it: "per week", "every 5
// hours".
func perPhrase(l *access.Limit) string {
	if l == nil {
		return ""
	}
	switch l.Period {
	case "days":
		return fmt.Sprintf("every %d days", l.Days)
	case "hours":
		return fmt.Sprintf("every %d hours", l.Hours)
	}
	if l.Period == "total" {
		return "in total"
	}
	if l.Period == "account" {
		return "per " + l.Per()
	}
	if l.Period == "month" && l.Monthly != nil {
		return "per month from " + monthlyPhrase(l.Monthly)
	}
	return "per " + l.Period
}

// monthlyPhrase is a month's own reset as the CLI says it: "day 15 at
// 09:30 (Asia/Shanghai)"; with no zone, Settings' time zone's.
func monthlyPhrase(r *access.MonthlyReset) string {
	zone := r.Zone
	if zone == "" {
		zone = "magpie's time zone"
	}
	return fmt.Sprintf("day %d at %02d:%02d (%s)", r.Day, r.Hour, r.Minute, zone)
}

// sameMonthly: a and b renew a month at the same time, the 1st when both
// are nil.
func sameMonthly(a, b *access.MonthlyReset) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// statusLimit is the window of the limit st is the status of.
func statusLimit(st budget.Status) *access.Limit {
	return &access.Limit{Period: st.Period, Days: st.Days, Hours: st.Hours, Monthly: st.Monthly, Account: st.Account, AccountWindow: st.AccountWindow}
}

// onModels is " on <models>" for a limit of some models, "" for one of the
// whole key.
func onModels(l *access.Limit) string {
	if !l.Scoped() {
		return ""
	}
	return " on " + strings.Join(l.Models, ", ")
}

// parseKeyLimit reads a limit as typed: its window, then --tokens,
// --cost and --cache-reads, and for an account's window --stop-at.
func parseKeyLimit(window string, rest []string, usage error) (*access.Limit, error) {
	lim := &access.Limit{Period: window}
	if window == "day" || window == "week" || window == "month" || window == "total" || window == "account" {
		// a period by its name: month ends in an h, and is no count of hours
	} else if n, ok := strings.CutSuffix(window, "d"); ok {
		days, err := strconv.Atoi(n)
		if err != nil || days < 1 || days > access.MaxDays {
			return nil, fmt.Errorf("an N-day cycle is a whole number of days from 1 to %d, like 10d: %q", access.MaxDays, window)
		}
		lim = &access.Limit{Period: "days", Days: days}
	} else if n, ok := strings.CutSuffix(window, "h"); ok {
		// every N hours (#2102), a subscription's 5-hour window's pace
		hours, err := strconv.Atoi(n)
		if err != nil || hours < 1 || hours > access.MaxHours {
			return nil, fmt.Errorf("an N-hour cycle is a whole number of hours from 1 to %d, like 5h: %q", access.MaxHours, window)
		}
		lim = &access.Limit{Period: "hours", Hours: hours}
	} else if !slices.Contains(access.Periods, lim.Period) || lim.Period == "days" || lim.Period == "hours" {
		return nil, fmt.Errorf("a limit's period is day, week, month, total, <N>d (every N days), <N>h (every N hours) or account (an account's window), not %q", lim.Period)
	}
	for i := 0; i < len(rest); i++ {
		flag, val, has := strings.Cut(rest[i], "=")
		next := func() (string, error) {
			if has {
				return val, nil
			}
			if i+1 >= len(rest) {
				return "", fmt.Errorf("%s needs a value", flag)
			}
			i++
			return rest[i], nil
		}
		switch flag {
		case "--tokens":
			v, err := next()
			if err != nil {
				return nil, err
			}
			n, err := parseTokens(v)
			if err != nil || n < 0 {
				return nil, fmt.Errorf("--tokens is a count, like 1000000 or 2m: %q", v)
			}
			lim.Tokens = int64(n)
		case "--cost":
			v, err := next()
			if err != nil {
				return nil, err
			}
			if lim.Cost, err = strconv.ParseFloat(strings.TrimPrefix(v, "$"), 64); err != nil {
				return nil, fmt.Errorf("--cost is US dollars, like 5 or 2.50: %q", v)
			}
		case "--cache-reads":
			lim.CacheReads = true
		case "--stop-at":
			// the account's window's share used at which the key stops
			// (pppuuu on Discord): 80 or 80%
			v, err := next()
			if err != nil {
				return nil, err
			}
			n, err := strconv.Atoi(strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(v), "%")))
			if err != nil || n < 1 || n > 100 {
				return nil, fmt.Errorf("--stop-at is a whole percent of the account's window from 1 to 100, like 80: %q", v)
			}
			if lim.Period != "account" {
				return nil, fmt.Errorf("--stop-at is for an account limit: limit <id> account --account <provider>/<account> --window <name> --stop-at 80")
			}
			lim.UsedPct = n
		case "--account", "--window":
			v, err := next()
			if err != nil {
				return nil, err
			}
			if lim.Period != "account" {
				return nil, fmt.Errorf("%s is for an account limit: limit <id> account --account <provider>/<account> --window <name>", flag)
			}
			if flag == "--account" {
				lim.Account = v
			} else {
				lim.AccountWindow = v
			}
		case "--reset-day", "--reset-at", "--zone":
			// a month of its own (OoopsHh on X): from day 15 at 09:30
			v, err := next()
			if err != nil {
				return nil, err
			}
			if lim.Period != "month" {
				return nil, fmt.Errorf("%s is for a month limit: limit <id> month --reset-day 15 [--reset-at 09:30] [--zone Asia/Shanghai]", flag)
			}
			if lim.Monthly == nil {
				lim.Monthly = &access.MonthlyReset{}
			}
			switch flag {
			case "--reset-day":
				d, err := strconv.Atoi(strings.TrimSpace(v))
				if err != nil || d < 1 || d > 31 {
					return nil, fmt.Errorf("--reset-day is a day of the month from 1 to 31 (29 to 31 is a shorter month's last day): %q", v)
				}
				lim.Monthly.Day = d
			case "--reset-at":
				hh, mm, ok := strings.Cut(strings.TrimSpace(v), ":")
				h, herr := strconv.Atoi(hh)
				m, merr := strconv.Atoi(mm)
				if !ok || herr != nil || merr != nil || h < 0 || h > 23 || m < 0 || m > 59 {
					return nil, fmt.Errorf("--reset-at is a 24-hour time, like 09:30: %q", v)
				}
				lim.Monthly.Hour, lim.Monthly.Minute = h, m
			default:
				lim.Monthly.Zone = strings.TrimSpace(v)
			}
		case "--model", "--models":
			v, err := next()
			if err != nil {
				return nil, err
			}
			for _, m := range strings.Split(v, ",") {
				if m = strings.TrimSpace(m); m != "" {
					lim.Models = append(lim.Models, m)
				}
			}
		default:
			return nil, usage
		}
	}
	if !lim.Limited() {
		if lim.Period == "account" {
			return nil, fmt.Errorf("say --tokens, --cost, --stop-at or more than one, or off for no limit")
		}
		return nil, fmt.Errorf("say --tokens, --cost or both, or off for no limit")
	}
	if lim.Monthly != nil && lim.Monthly.Day == 0 {
		return nil, fmt.Errorf("--reset-at and --zone go with --reset-day, the day of the month the limit renews on: month --reset-day 15 --reset-at 09:30")
	}
	if lim.Period == "account" && (lim.Account == "" || lim.AccountWindow == "") {
		return nil, fmt.Errorf("an account limit names the account and its window: --account codex/me@example.com --window 5h")
	}
	return lim, nil
}

// gatewayKeyModels shows or sets the models a key may use (#882):
//
//	magpie gateway-key models <id>                          the models it may use
//	magpie gateway-key models <id> all                      every model
//	magpie gateway-key models <id> none                     no model: MCP servers only
//	magpie gateway-key models <id> openai/gpt-5 anthropic/*  only these
func gatewayKeyModels(out io.Writer, args []string) error {
	usage := fmt.Errorf("usage: magpie gateway-key models <id> [all | none | <provider>/<model>|<provider>/*|re:<regexp> ...]")
	if len(args) == 0 {
		return usage
	}
	id := args[0]
	if len(args) > 1 {
		ms := args[1:]
		switch {
		case len(ms) == 1 && ms[0] == "all":
			ms = nil
		case len(ms) == 1 && ms[0] == "none":
			ms = []string{access.NoModels}
		case slices.ContainsFunc(ms, func(m string) bool { return strings.HasPrefix(m, "-") }):
			// a flag, or the list's own mark, is never taken as a model
			return usage
		}
		if _, err := access.Update("models-key", access.Change{Key: id, Models: ms}); err != nil {
			return err
		}
	}
	keys, err := access.List()
	if err != nil {
		return err
	}
	i := slices.IndexFunc(keys, func(k access.Key) bool { return k.ID == id })
	if i < 0 {
		return fmt.Errorf("Key not found")
	}
	k := keys[i]
	if ms := access.HeldModels(nil, access.ExpandGroups(k.Accounts)); len(k.Models) == 0 && len(ms) > 0 {
		_, err = fmt.Fprintf(out, "%s: only its accounts' providers' models, %s\n", k.Name, strings.Join(ms, ", "))
		return err
	}
	if len(k.Models) == 0 {
		_, err = fmt.Fprintf(out, "%s: every model\n", k.Name)
		return err
	}
	if slices.Equal(k.Models, []string{access.NoModels}) {
		_, err = fmt.Fprintf(out, "%s: no model, MCP servers only\n", k.Name)
		return err
	}
	// a picked account's provider beside the models (access.HeldModels)
	_, err = fmt.Fprintf(out, "%s: only %s\n", k.Name, strings.Join(access.HeldModels(k.Models, access.ExpandGroups(k.Accounts)), ", "))
	return err
}

// gatewayKeyAliases shows or sets the names a key gives models
// (tsingchao on X):
//
//	magpie gateway-key aliases <id>                          its names
//	magpie gateway-key aliases <id> none                     no names
//	magpie gateway-key aliases <id> fast=openai/gpt-5 ...    only these
func gatewayKeyAliases(out io.Writer, args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: magpie gateway-key aliases <id> [none | <name>=<provider>/<model> ...]")
	}
	id := args[0]
	if len(args) > 1 {
		as := map[string]string{}
		if !(len(args) == 2 && args[1] == "none") {
			for _, a := range args[1:] {
				name, target, ok := strings.Cut(a, "=")
				if !ok {
					return fmt.Errorf("usage: magpie gateway-key aliases <id> [none | <name>=<provider>/<model> ...]: %q has no =", a)
				}
				as[name] = target
			}
		}
		if _, err := access.Update("aliases-key", access.Change{Key: id, Aliases: as}); err != nil {
			return err
		}
	}
	keys, err := access.List()
	if err != nil {
		return err
	}
	i := slices.IndexFunc(keys, func(k access.Key) bool { return k.ID == id })
	if i < 0 {
		return fmt.Errorf("Key not found")
	}
	k := keys[i]
	if len(k.Aliases) == 0 {
		_, err = fmt.Fprintf(out, "%s: no model names\n", k.Name)
		return err
	}
	for _, name := range slices.Sorted(maps.Keys(k.Aliases)) {
		if _, err = fmt.Fprintf(out, "%s: %s = %s\n", k.Name, name, k.Aliases[name]); err != nil {
			return err
		}
	}
	return nil
}

// gatewayKeyMCP shows or sets the MCP servers and tools a key may use
// (wakaka on Discord):
//
//	magpie gateway-key mcp <id>                        what it may use
//	magpie gateway-key mcp <id> all                    every server
//	magpie gateway-key mcp <id> none                   no server
//	magpie gateway-key mcp <id> github fs/read_file    only these
func gatewayKeyMCP(out io.Writer, args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: magpie gateway-key mcp <id> [all | none | <server>|<server>/<tool> ...]")
	}
	id := args[0]
	if len(args) > 1 {
		l := args[1:]
		switch {
		case len(l) == 1 && l[0] == "all":
			l = nil
		case len(l) == 1 && l[0] == "none":
			l = []string{access.NoMCP}
		case slices.ContainsFunc(l, func(e string) bool { return strings.HasPrefix(e, "-") }):
			return fmt.Errorf("usage: magpie gateway-key mcp <id> [all | none | <server>|<server>/<tool> ...]")
		}
		if _, err := access.Update("mcp-key", access.Change{Key: id, MCP: l}); err != nil {
			return err
		}
	}
	keys, err := access.List()
	if err != nil {
		return err
	}
	i := slices.IndexFunc(keys, func(k access.Key) bool { return k.ID == id })
	if i < 0 {
		return fmt.Errorf("Key not found")
	}
	k := keys[i]
	switch {
	case len(k.MCP) == 0:
		_, err = fmt.Fprintf(out, "%s: every MCP server\n", k.Name)
	case slices.Equal(k.MCP, []string{access.NoMCP}):
		_, err = fmt.Fprintf(out, "%s: no MCP server\n", k.Name)
	default:
		_, err = fmt.Fprintf(out, "%s: only %s\n", k.Name, strings.Join(k.MCP, ", "))
	}
	return err
}

// limitWords is a key's limits in the list: "-" for none, else what it
// has used of each, "1200/1000000 tokens per day; $1.00/$20.00 per week".
func limitWords(k access.Key, now time.Time) string {
	all := budget.All(k, now)
	if len(all) == 0 {
		return "-"
	}
	var each []string
	for _, st := range all {
		var parts []string
		if st.Unread != "" && st.TokenLimit > 0 {
			parts = append(parts, fmt.Sprintf("?/%d tokens", st.TokenLimit))
		} else if st.TokenLimit > 0 {
			parts = append(parts, fmt.Sprintf("%d/%d tokens", st.Tokens, st.TokenLimit))
		}
		if st.Unread != "" && st.CostLimit > 0 {
			parts = append(parts, fmt.Sprintf("?/$%.2f", st.CostLimit))
		} else if st.CostLimit > 0 {
			parts = append(parts, fmt.Sprintf("$%.2f/$%.2f", st.Cost, st.CostLimit))
		}
		if st.UsedPct > 0 && st.AccountUsedUnknown {
			parts = append(parts, fmt.Sprintf("?/%d%% of the account", st.UsedPct))
		} else if st.UsedPct > 0 {
			parts = append(parts, fmt.Sprintf("%.0f%%/%d%% of the account", st.AccountUsed, st.UsedPct))
		}
		s := strings.Join(parts, " ") + " " + perPhrase(statusLimit(st)) + onModels(&access.Limit{Models: st.Models})
		if st.Spent {
			if st.ResetUnknown {
				s += " (spent until the account's window resets)"
			} else {
				s += " (spent until " + st.Reset.Format("01-02 15:04") + ")"
			}
		} else if st.Unread != "" {
			s += " (" + st.Unread + ")"
		}
		each = append(each, s)
	}
	return strings.Join(each, "; ")
}

// gatewayKeyAccounts shows or sets a key's account whitelist (#905): the
// accounts and keys it may use, "<provider>/<account>" — a signed-in
// account by its name, a key by its KeyID — every one when none are set.
// "<provider>/!<account>" keeps one out instead (LeiWang_2000 on X): the
// key may use every other, those signed in later too.
func gatewayKeyAccounts(out io.Writer, args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: magpie gateway-key accounts <id> [all | <provider>/<account>|<provider>/<key id>|<provider>/!<account>|@<group>|!@<group> ...]")
	}
	id := args[0]
	if len(args) > 1 {
		as := args[1:]
		if len(as) == 1 && as[0] == "all" {
			as = nil
		}
		if _, err := access.Update("accounts-key", access.Change{Key: id, Accounts: as}); err != nil {
			return err
		}
	}
	keys, err := access.List()
	if err != nil {
		return err
	}
	i := slices.IndexFunc(keys, func(k access.Key) bool { return k.ID == id })
	if i < 0 {
		return fmt.Errorf("Key not found")
	}
	k := keys[i]
	if len(k.Accounts) == 0 {
		_, err = fmt.Fprintf(out, "%s: every account\n", k.Name)
		return err
	}
	// shown by who is signed in, kept by the account's stable id (#905);
	// one kept out, "<provider>/!<account>", as every account but it
	shown := access.AccountsShown(provider.AccountNames(), k.Accounts)
	if !strings.HasPrefix(shown, "every account but ") {
		shown = "only " + shown
	}
	_, err = fmt.Fprintf(out, "%s: %s\n", k.Name, shown)
	return err
}

// gatewayKeyGroups lists and edits the account groups a key's accounts
// may name, "@<group>" or "!@<group>" (LeiWang_2000 on X): a named set of
// accounts of any providers, read by every key naming it as it is now.
//
//	magpie gateway-key groups                          each group
//	magpie gateway-key groups add <name> <account>...  a new one
//	magpie gateway-key groups set <group> <account>... its accounts
//	magpie gateway-key groups rename <group> <name>
//	magpie gateway-key groups remove <group>           unless a key names it
func gatewayKeyGroups(out io.Writer, args []string) error {
	usage := fmt.Errorf("usage: magpie gateway-key groups [list | add <name> <provider>/<account>... | set <group> <provider>/<account>... | rename <group> <name> | remove <group>]")
	if len(args) == 0 {
		args = []string{"list"}
	}
	switch args[0] {
	case "list":
		if len(args) != 1 {
			return usage
		}
		gs, err := access.AccountGroups()
		if err != nil {
			return err
		}
		if len(gs) == 0 {
			_, err = fmt.Fprintln(out, "No account groups. Add one: magpie gateway-key groups add <name> <provider>/<account>...")
			return err
		}
		names := provider.AccountNames()
		w := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
		fmt.Fprintln(w, "ID\tNAME\tACCOUNTS")
		for _, g := range gs {
			shown := "none"
			if len(g.Accounts) > 0 {
				shown = strings.ReplaceAll(access.AccountsShown(names, g.Accounts), ", ", ",")
			}
			fmt.Fprintf(w, "%s\t%s\t%s\n", g.ID, g.Name, shown)
		}
		return w.Flush()
	case "add":
		if len(args) < 2 {
			return usage
		}
		if err := notFlag(args[1], "a name"); err != nil {
			return err
		}
		g, err := access.SaveAccountGroup(access.AccountGroup{Name: args[1], Accounts: args[2:]})
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(out, "Added the account group %s (%s). Use it: magpie gateway-key accounts <id> @%s, or !@%s to keep it out\n", g.Name, g.ID, g.ID, g.ID)
		return err
	case "set", "rename":
		if len(args) < 2 || (args[0] == "rename" && len(args) != 3) {
			return usage
		}
		if args[0] == "rename" {
			if err := notFlag(args[2], "a name"); err != nil {
				return err
			}
		}
		g, err := access.FindAccountGroup(args[1])
		if err != nil {
			return err
		}
		if args[0] == "rename" {
			g.Name = args[2]
		} else {
			g.Accounts = args[2:]
		}
		if g, err = access.SaveAccountGroup(g); err != nil {
			return err
		}
		shown := "no account"
		if len(g.Accounts) > 0 {
			shown = access.AccountsShown(provider.AccountNames(), g.Accounts)
		}
		_, err = fmt.Fprintf(out, "%s: %s\n", g.Name, shown)
		return err
	case "remove":
		if len(args) != 2 {
			return usage
		}
		g, err := access.FindAccountGroup(args[1])
		if err != nil {
			return err
		}
		if err := access.RemoveAccountGroup(g.ID); err != nil {
			return err
		}
		_, err = fmt.Fprintf(out, "Removed the account group %s\n", g.Name)
		return err
	}
	return usage
}

// gatewayKeyQuotas shows or sets whether a key held to a budget, models
// or accounts is told the quotas of what it may use (#2216): the cards of
// the providers whose every model it may use, of its accounts and keys.
//
//	magpie gateway-key quotas <id>         whether it is
//	magpie gateway-key quotas <id> on|off  tell it them, or none (#1981)
func gatewayKeyQuotas(out io.Writer, args []string) error {
	usage := fmt.Errorf("usage: magpie gateway-key quotas <id> [on | off]")
	if len(args) == 0 || len(args) > 2 {
		return usage
	}
	id := args[0]
	if len(args) == 2 {
		if args[1] != "on" && args[1] != "off" {
			return usage
		}
		if _, err := access.Update("quotas-key", access.Change{Key: id, Quotas: args[1] == "on"}); err != nil {
			return err
		}
	}
	keys, err := access.List()
	if err != nil {
		return err
	}
	i := slices.IndexFunc(keys, func(k access.Key) bool { return k.ID == id })
	if i < 0 {
		return fmt.Errorf("Key not found")
	}
	k := keys[i]
	switch {
	case !k.Quotas:
		_, err = fmt.Fprintf(out, "%s: told no quotas when held to a budget, models or accounts\n", k.Name)
	default:
		_, err = fmt.Fprintf(out, "%s: told the quotas of the providers and accounts it may use\n", k.Name)
	}
	return err
}

// gatewayKeyKinds shows or sets whether a key's /v1/models lists its
// image, video, embedding and rerank models too, as Cherry Studio's does,
// for an app that can't ask for them with ?kind= (hanzai on Discord).
//
//	magpie gateway-key kinds <id>           which it lists
//	magpie gateway-key kinds <id> all|chat  every kind, or chat models alone
func gatewayKeyKinds(out io.Writer, args []string) error {
	usage := fmt.Errorf("usage: magpie gateway-key kinds <id> [all | chat]")
	if len(args) == 0 || len(args) > 2 {
		return usage
	}
	id := args[0]
	if len(args) == 2 {
		if args[1] != "all" && args[1] != "chat" {
			return usage
		}
		if _, err := access.Update("kinds-key", access.Change{Key: id, Kinds: args[1] == "all"}); err != nil {
			return err
		}
	}
	keys, err := access.List()
	if err != nil {
		return err
	}
	i := slices.IndexFunc(keys, func(k access.Key) bool { return k.ID == id })
	if i < 0 {
		return fmt.Errorf("Key not found")
	}
	if k := keys[i]; k.Kinds {
		_, err = fmt.Fprintf(out, "%s: /v1/models lists its image, video, embedding and rerank models too\n", k.Name)
	} else {
		_, err = fmt.Fprintf(out, "%s: /v1/models lists its chat models, and other kinds when asked with ?kind=\n", k.Name)
	}
	return err
}

// gatewayKeyConcurrency shows or sets how many of a key's requests may
// be in flight at once (young02036 on Discord); one more waits its turn,
// as over a provider's concurrency, or with no-queue (hxy920830 on X) is
// turned away at once:
//
//	magpie gateway-key concurrency <id>                    its cap, or none
//	magpie gateway-key concurrency <id> <n>|off            at most n at once, or no cap
//	magpie gateway-key concurrency <id> [<n>] no-queue|queue  past it turned away at once, or waiting
func gatewayKeyConcurrency(out io.Writer, args []string) error {
	usage := fmt.Errorf("usage: magpie gateway-key concurrency <id> [<n> | off] [no-queue | queue], n a whole number from 1 to %d", access.MaxKeyConcurrency)
	if len(args) == 0 || len(args) > 3 {
		return usage
	}
	id := args[0]
	var n *int
	var noQueue *bool
	for _, a := range args[1:] {
		switch {
		case (a == "no-queue" || a == "queue") && noQueue == nil:
			v := a == "no-queue"
			noQueue = &v
		case a == "off" && n == nil:
			v := 0
			n = &v
		case n == nil:
			v, err := strconv.Atoi(a)
			if err != nil || v < 1 || v > access.MaxKeyConcurrency || strconv.Itoa(v) != a {
				return usage
			}
			n = &v
		default:
			return usage
		}
	}
	keys, err := access.List()
	if err != nil {
		return err
	}
	i := slices.IndexFunc(keys, func(k access.Key) bool { return k.ID == id })
	if n != nil || noQueue != nil {
		ch := access.Change{Key: id, NoQueue: noQueue}
		if n != nil {
			ch.MaxConcurrency = *n
		} else if i >= 0 {
			// the queue alone: the cap stays as it is
			ch.MaxConcurrency = keys[i].MaxConcurrency
		}
		if _, err := access.Update("concurrency-key", ch); err != nil {
			return err
		}
		if keys, err = access.List(); err != nil {
			return err
		}
		i = slices.IndexFunc(keys, func(k access.Key) bool { return k.ID == id })
	}
	if i < 0 {
		return fmt.Errorf("Key not found")
	}
	k := keys[i]
	if k.MaxConcurrency > 0 {
		reqs := "requests"
		if k.MaxConcurrency == 1 {
			reqs = "request"
		}
		rest := "the rest wait their turn"
		if k.NoQueue {
			rest = "one more is turned away at once (no queue)"
		}
		_, err = fmt.Fprintf(out, "%s: at most %d %s at once, %s\n", k.Name, k.MaxConcurrency, reqs, rest)
	} else {
		_, err = fmt.Fprintf(out, "%s: no concurrency limit\n", k.Name)
	}
	return err
}

// gatewayKeySessions shows or sets how many conversations a key may have
// active at once (gakiclin1 on X); one more is turned away until one has
// been idle access.SessionIdle:
//
//	magpie gateway-key sessions <id>           its limit, or none
//	magpie gateway-key sessions <id> <n>|off   at most n at once, or none
func gatewayKeySessions(out io.Writer, args []string) error {
	usage := fmt.Errorf("usage: magpie gateway-key sessions <id> [<n> | off], n a whole number from 1 to %d", access.MaxKeySessions)
	if len(args) == 0 || len(args) > 2 {
		return usage
	}
	id := args[0]
	if len(args) == 2 {
		n := 0
		if args[1] != "off" {
			v, err := strconv.Atoi(args[1])
			if err != nil || v < 1 || v > access.MaxKeySessions {
				return usage
			}
			n = v
		}
		if _, err := access.Update("sessions-key", access.Change{Key: id, MaxSessions: n}); err != nil {
			return err
		}
	}
	keys, err := access.List()
	if err != nil {
		return err
	}
	i := slices.IndexFunc(keys, func(k access.Key) bool { return k.ID == id })
	if i < 0 {
		return fmt.Errorf("Key not found")
	}
	k := keys[i]
	if k.MaxSessions > 0 {
		convs := "conversations"
		if k.MaxSessions == 1 {
			convs = "conversation"
		}
		_, err = fmt.Fprintf(out, "%s: at most %d %s at once; a new one past them is turned away until one has been idle %d minutes\n", k.Name, k.MaxSessions, convs, int(access.SessionIdle.Minutes()))
	} else {
		_, err = fmt.Fprintf(out, "%s: no limit on sessions at once\n", k.Name)
	}
	return err
}

// gatewayKeySkydive shows or sets how many minutes a day a key's Skydive
// sessions may go on, together; a key with a limit of another kind has
// none without it:
//
//	magpie gateway-key skydive <id>                its time, and what is used
//	magpie gateway-key skydive <id> <minutes>|off  that many a day, or no limit
func gatewayKeySkydive(out io.Writer, args []string) error {
	usage := fmt.Errorf("usage: magpie gateway-key skydive <id> [<minutes> | off], a whole number of minutes a day from 1 to %d", access.MaxSkydiveMinutes)
	if len(args) == 0 || len(args) > 2 {
		return usage
	}
	id := args[0]
	if len(args) == 2 {
		n := 0
		if args[1] != "off" {
			v, err := strconv.Atoi(args[1])
			if err != nil || v < 1 || v > access.MaxSkydiveMinutes {
				return usage
			}
			n = v
		}
		if _, err := access.Update("skydive-key", access.Change{Key: id, SkydiveMinutes: n}); err != nil {
			return err
		}
	}
	keys, err := access.List()
	if err != nil {
		return err
	}
	i := slices.IndexFunc(keys, func(k access.Key) bool { return k.ID == id })
	if i < 0 {
		return fmt.Errorf("Key not found")
	}
	k := keys[i]
	switch {
	case k.SkydiveMinutes > 0:
		used, err := access.SkydiveUsed(k.ID)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(out, "%s: %d min of Skydive a day, %d used today\n", k.Name, k.SkydiveMinutes, int(used.Minutes()))
		return err
	case len(k.Limits()) > 0:
		_, err = fmt.Fprintf(out, "%s: no Skydive, as the key has a limit and no Skydive minutes\n", k.Name)
	default:
		_, err = fmt.Fprintf(out, "%s: no limit on Skydive\n", k.Name)
	}
	return err
}

// gatewayKeyGroup shows or sets the key group a key is in (Firefox on
// Discord): the keys of a group share their models, model names,
// accounts, MCP servers, limits and how their requests go, and each
// counts its own usage. A key joining a group takes the group's settings.
//
//	magpie gateway-key key-group <id>               its group and the keys in it
//	magpie gateway-key key-group <id> <name>|none   put it in a group, or take it out
func gatewayKeyGroup(out io.Writer, args []string) error {
	if len(args) == 0 || len(args) > 2 {
		return fmt.Errorf("usage: magpie gateway-key key-group <id> [<name> | none]")
	}
	id := args[0]
	if len(args) == 2 {
		if err := notFlag(args[1], "a group name"); err != nil {
			return err
		}
		g := args[1]
		if g == "none" {
			g = ""
		}
		if _, err := access.Update("group-key", access.Change{Key: id, Group: g}); err != nil {
			return err
		}
	}
	keys, err := access.List()
	if err != nil {
		return err
	}
	i := slices.IndexFunc(keys, func(k access.Key) bool { return k.ID == id })
	if i < 0 {
		return fmt.Errorf("Key not found")
	}
	k := keys[i]
	if k.Group == "" {
		_, err = fmt.Fprintf(out, "%s: in no group\n", k.Name)
		return err
	}
	var names []string
	for _, o := range keys {
		if o.Group == k.Group && o.ID != k.ID {
			names = append(names, o.Name)
		}
	}
	if len(names) == 0 {
		_, err = fmt.Fprintf(out, "%s: in group %s, the only key in it\n", k.Name, k.Group)
		return err
	}
	_, err = fmt.Fprintf(out, "%s: in group %s, with %s\n", k.Name, k.Group, strings.Join(names, ", "))
	return err
}

// gatewayKeyTier shows or sets the service tier a key's OpenAI-API requests
// are sent at whatever the client asked (JackyFill on X):
//
//	magpie gateway-key tier <id>                                    its tier
//	magpie gateway-key tier <id> follow|standard|fast|ultrafast     set it
func gatewayKeyTier(out io.Writer, args []string) error {
	if len(args) == 0 || len(args) > 2 {
		return fmt.Errorf("usage: magpie gateway-key tier <id> [follow | standard | fast | ultrafast]")
	}
	id := args[0]
	if len(args) == 2 {
		if _, err := access.Update("tier-key", access.Change{Key: id, ServiceTier: args[1]}); err != nil {
			return err
		}
	}
	keys, err := access.List()
	if err != nil {
		return err
	}
	i := slices.IndexFunc(keys, func(k access.Key) bool { return k.ID == id })
	if i < 0 {
		return fmt.Errorf("Key not found")
	}
	k := keys[i]
	word := map[string]string{"": "follows the request", settings.CodexTierStandard: "standard", "priority": "fast", "ultrafast": "ultrafast"}[k.ServiceTier]
	_, err = fmt.Fprintf(out, "%s: service tier %s\n", k.Name, word)
	return err
}

// gatewayKeyLevels shows or sets the range of thinking levels a key's
// requests are sent at (Yi_timeL on X): one above it goes at the highest,
// one below it at the lowest:
//
//	magpie gateway-key levels <id>                      its range
//	magpie gateway-key levels <id> <lowest> <highest>   set it, any for an open end
//	magpie gateway-key levels <id> any                  any level
func gatewayKeyLevels(out io.Writer, args []string) error {
	if len(args) == 0 || len(args) > 3 || len(args) == 2 && args[1] != "any" {
		return fmt.Errorf("usage: magpie gateway-key levels <id> [<lowest> <highest> | any], each of %s, or any", strings.Join(catalog.EffortRank[1:], ", "))
	}
	id := args[0]
	if len(args) > 1 {
		in := access.Change{Key: id, EffortMin: args[1], EffortMax: args[len(args)-1]}
		if _, err := access.Update("efforts-key", in); err != nil {
			return err
		}
	}
	keys, err := access.List()
	if err != nil {
		return err
	}
	i := slices.IndexFunc(keys, func(k access.Key) bool { return k.ID == id })
	if i < 0 {
		return fmt.Errorf("Key not found")
	}
	k := keys[i]
	word := "any"
	switch {
	case k.EffortMin != "" && k.EffortMin == k.EffortMax:
		word = k.EffortMin
	case k.EffortMin != "" && k.EffortMax != "":
		word = k.EffortMin + " to " + k.EffortMax
	case k.EffortMin != "":
		word = k.EffortMin + " and above"
	case k.EffortMax != "":
		word = "up to " + k.EffortMax
	}
	_, err = fmt.Fprintf(out, "%s: thinking levels %s\n", k.Name, word)
	return err
}

// gatewayKeyRouting shows or sets how a routing group a key's requests
// ask for picks its members' accounts and keys for them (access.Key.Routing,
// justforlxz on X):
//
//	magpie gateway-key routing <id>             its routing
//	magpie gateway-key routing <id> follow|smart|order|drain|pace-drain|rotate|usage|pace|weight|free|fast|cheap|expiring|free-cheap|fit|<plugin>/<name>
func gatewayKeyRouting(out io.Writer, args []string) error {
	if len(args) == 0 || len(args) > 2 {
		return fmt.Errorf("usage: magpie gateway-key routing <id> [follow | smart | order | drain | pace-drain | rotate | usage | pace | weight | free | fast | cheap | expiring | fit | <plugin>/<name>]")
	}
	id := args[0]
	if len(args) == 2 {
		if _, err := access.Update("routing-key", access.Change{Key: id, Routing: args[1]}); err != nil {
			return err
		}
	}
	keys, err := access.List()
	if err != nil {
		return err
	}
	i := slices.IndexFunc(keys, func(k access.Key) bool { return k.ID == id })
	if i < 0 {
		return fmt.Errorf("Key not found")
	}
	k := keys[i]
	word := cmp.Or(map[string]string{"": "follows each routing group's own", access.RoutingSmart: "smart"}[k.Routing], k.Routing)
	_, err = fmt.Fprintf(out, "%s: group routing %s\n", k.Name, word)
	return err
}

// gatewayKeyRedact shows or sets whether Settings › Privacy & Security's masking
// applies to a key's requests (access.Key.Redact, y0ngb1n on X):
//
//	magpie gateway-key redact <id>                      its setting
//	magpie gateway-key redact <id> follow|on|off        set it
func gatewayKeyRedact(out io.Writer, args []string) error {
	if len(args) == 0 || len(args) > 2 {
		return fmt.Errorf("usage: magpie gateway-key redact <id> [follow | on | off]")
	}
	id := args[0]
	if len(args) == 2 {
		if _, err := access.Update("redact-key", access.Change{Key: id, Redact: args[1]}); err != nil {
			return err
		}
	}
	keys, err := access.List()
	if err != nil {
		return err
	}
	i := slices.IndexFunc(keys, func(k access.Key) bool { return k.ID == id })
	if i < 0 {
		return fmt.Errorf("Key not found")
	}
	k := keys[i]
	word := map[string]string{"": "follows Settings › Privacy & Security", access.RedactOn: "on", access.RedactOff: "off"}[k.Redact]
	_, err = fmt.Fprintf(out, "%s: masking %s\n", k.Name, word)
	return err
}

// accessWord is a key's access as the list says it: "browser" (Magpie
// Browser's, access.Key.Browser), "read-only" or "full".
func accessWord(k access.Key) string {
	if k.Browser {
		return "browser"
	}
	if k.ReadOnly {
		return "read-only"
	}
	return "full"
}

// gatewayKeyAccess shows or sets whether a key may use models or only
// read magpie's stats (Steven on Discord: a desk display's key):
//
//	magpie gateway-key access <id>                 which it has
//	magpie gateway-key access <id> read-only|full  quotas and usage alone, or what its other limits let it
func gatewayKeyAccess(out io.Writer, args []string) error {
	usage := fmt.Errorf("usage: magpie gateway-key access <id> [read-only | full]")
	if len(args) == 0 || len(args) > 2 {
		return usage
	}
	id := args[0]
	if len(args) == 2 {
		if args[1] != "read-only" && args[1] != "full" {
			return usage
		}
		if _, err := access.Update("access-key", access.Change{Key: id, ReadOnly: args[1] == "read-only"}); err != nil {
			return err
		}
	}
	keys, err := access.List()
	if err != nil {
		return err
	}
	i := slices.IndexFunc(keys, func(k access.Key) bool { return k.ID == id })
	if i < 0 {
		return fmt.Errorf("Key not found")
	}
	k := keys[i]
	if k.Browser {
		_, err = fmt.Fprintf(out, "%s: Magpie Browser's, it connects the extension and uses no model, MCP server, stats or write\n", k.Name)
	} else if k.ReadOnly {
		_, err = fmt.Fprintf(out, "%s: read-only, it reads quotas and usage and uses no model, MCP server or write\n", k.Name)
	} else {
		_, err = fmt.Fprintf(out, "%s: full access, models and stats as its other limits let it\n", k.Name)
	}
	return err
}

// gatewayKeyAdmin shows or sets whether a key may call the management API
// (/v1/magpie/admin/), which adds, changes and removes providers, accounts
// and gateway keys:
//
//	magpie gateway-key admin <id> [off | local | any]
//
// Only here and in the app: the API itself never sets it.
func gatewayKeyAdmin(out io.Writer, args []string) error {
	usage := fmt.Errorf("usage: magpie gateway-key admin <id> [off | local | any]")
	if len(args) == 0 || len(args) > 2 {
		return usage
	}
	id := args[0]
	if len(args) == 2 {
		if _, err := access.CleanAdmin(args[1]); err != nil {
			return usage
		}
		if _, err := access.Update("admin-key", access.Change{Key: id, Admin: args[1]}); err != nil {
			return err
		}
	}
	keys, err := access.List()
	if err != nil {
		return err
	}
	i := slices.IndexFunc(keys, func(k access.Key) bool { return k.ID == id })
	if i < 0 {
		return fmt.Errorf("Key not found")
	}
	k := keys[i]
	switch k.Admin {
	case access.AdminLocal:
		_, err = fmt.Fprintf(out, "%s: may manage magpie (/v1/magpie/admin/) from this computer\n", k.Name)
	case access.AdminAny:
		_, err = fmt.Fprintf(out, "%s: may manage magpie (/v1/magpie/admin/) from this computer and, while magpie is shared, from other machines\n", k.Name)
	default:
		_, err = fmt.Fprintf(out, "%s: may not manage magpie\n", k.Name)
	}
	return err
}

// gatewayKeyLibrary shows or sets whether a key may write the Library's
// instructions and skills through the management API's /library/ routes,
// and only those (new_niu_ma on X):
//
//	magpie gateway-key library <id> [off | local | any]
//
// Only here and in the app: the API itself never sets it.
func gatewayKeyLibrary(out io.Writer, args []string) error {
	usage := fmt.Errorf("usage: magpie gateway-key library <id> [off | local | any]")
	if len(args) == 0 || len(args) > 2 {
		return usage
	}
	id := args[0]
	if len(args) == 2 {
		if _, err := access.CleanAdmin(args[1]); err != nil {
			return usage
		}
		if _, err := access.Update("library-key", access.Change{Key: id, Library: args[1]}); err != nil {
			return err
		}
	}
	keys, err := access.List()
	if err != nil {
		return err
	}
	i := slices.IndexFunc(keys, func(k access.Key) bool { return k.ID == id })
	if i < 0 {
		return fmt.Errorf("Key not found")
	}
	k := keys[i]
	switch k.Library {
	case access.AdminLocal:
		_, err = fmt.Fprintf(out, "%s: may write the Library's instructions and skills (/v1/magpie/admin/library/) from this computer\n", k.Name)
	case access.AdminAny:
		_, err = fmt.Fprintf(out, "%s: may write the Library's instructions and skills (/v1/magpie/admin/library/) from this computer and, while magpie is shared, from other machines\n", k.Name)
	default:
		_, err = fmt.Fprintf(out, "%s: may not write the Library\n", k.Name)
	}
	return err
}

// gatewayKeyMemory shows or sets whether a key's agents on another
// computer may use Magpie Memory (/mcp/magpie/memory and the hub's
// magpie-memory), reading and saving what is known about this computer's
// user (Niapyaya on X):
//
//	magpie gateway-key memory <id> [on | off]
func gatewayKeyMemory(out io.Writer, args []string) error {
	usage := fmt.Errorf("usage: magpie gateway-key memory <id> [on | off]")
	if len(args) == 0 || len(args) > 2 {
		return usage
	}
	id := args[0]
	if len(args) == 2 {
		var on bool
		switch strings.ToLower(args[1]) {
		case "on":
			on = true
		case "off":
		default:
			return usage
		}
		if _, err := access.Update("memory-key", access.Change{Key: id, Memory: on}); err != nil {
			return err
		}
	}
	keys, err := access.List()
	if err != nil {
		return err
	}
	i := slices.IndexFunc(keys, func(k access.Key) bool { return k.ID == id })
	if i < 0 {
		return fmt.Errorf("Key not found")
	}
	if k := keys[i]; k.Memory {
		_, err = fmt.Fprintf(out, "%s: its agents on other computers may read and save Magpie Memory, and are given the Library's skills, while magpie is shared\n", k.Name)
	} else {
		_, err = fmt.Fprintf(out, "%s: Magpie Memory only for the agents on this computer\n", k.Name)
	}
	return err
}

// gatewayKeyUsage shows or sets whether the magpie on another computer that
// has the key shows this computer's usage and routing (#6211):
//
//	magpie gateway-key usage <id> [on | off]
func gatewayKeyUsage(out io.Writer, args []string) error {
	usage := fmt.Errorf("usage: magpie gateway-key usage <id> [on | off]")
	if len(args) == 0 || len(args) > 2 {
		return usage
	}
	id := args[0]
	if len(args) == 2 {
		var on bool
		switch strings.ToLower(args[1]) {
		case "on":
			on = true
		case "off":
		default:
			return usage
		}
		if _, err := access.Update("usage-key", access.Change{Key: id, Usage: on}); err != nil {
			return err
		}
	}
	keys, err := access.List()
	if err != nil {
		return err
	}
	i := slices.IndexFunc(keys, func(k access.Key) bool { return k.ID == id })
	if i < 0 {
		return fmt.Errorf("Key not found")
	}
	if k := keys[i]; k.Usage {
		_, err = fmt.Fprintf(out, "%s: a magpie with this key shows every request here (time, model, tokens, cost) and what rests; no text, no account names\n", k.Name)
	} else {
		_, err = fmt.Fprintf(out, "%s: this computer's usage is not shown on other computers\n", k.Name)
	}
	return err
}

// gatewayKeyMove puts a key at a place in the list, counted from 1 as
// `magpie gateway-key list` shows them, the order the app's Gateway page
// lists them in too, where a key is dragged to its place (alextjy on
// Discord):
//
//	magpie gateway-key move <id> <place>
func gatewayKeyMove(out io.Writer, args []string) error {
	if len(args) != 2 {
		return fmt.Errorf("usage: magpie gateway-key move <id> <place>")
	}
	keys, err := access.List()
	if err != nil {
		return err
	}
	n, err := strconv.Atoi(args[1])
	if err != nil || n < 1 || n > len(keys) {
		return fmt.Errorf("a key's place is 1 to %d, as `magpie gateway-key list` lists them: %q", len(keys), args[1])
	}
	n--
	if _, err := access.Update("move-key", access.Change{Key: args[0], Index: &n}); err != nil {
		return err
	}
	_, err = fmt.Fprintf(out, "Gateway key moved to place %d\n", n+1)
	return err
}

// gatewayKeyIssue makes a short-lived key (xazaj on X: one per sandboxed
// agent, that stops working by itself), and prints its secret alone so a
// script can take it:
//
//	magpie gateway-key issue --ttl 1h [--name n] [--models a,b] [--accounts a,b]
//	                         [--tokens N] [--cost USD] [--read-only] [--from <id>]
//
// --from issues it under a key that may issue keys (issuer <id> on), held
// to that key as POST /v1/magpie/keys with it would be.
func gatewayKeyIssue(out io.Writer, args []string) error {
	usage := fmt.Errorf("usage: magpie gateway-key issue --ttl <duration, e.g. 1h> [--name <name>] [--models <provider>/<model>,...] [--accounts <provider>/<account>,...] [--tokens N] [--cost USD] [--read-only] [--from <id>] [--json]")
	var in access.Issue
	asJSON := false
	list := func(v string) []string {
		var out []string
		for _, f := range strings.Split(v, ",") {
			if f = strings.TrimSpace(f); f != "" {
				out = append(out, f)
			}
		}
		return out
	}
	for i := 0; i < len(args); i++ {
		flag := args[i]
		switch flag {
		case "--read-only":
			in.ReadOnly = true
			continue
		case "--json":
			asJSON = true
			continue
		case "--ttl", "--name", "--models", "--accounts", "--tokens", "--cost", "--from":
		default:
			return usage
		}
		if i+1 >= len(args) || strings.HasPrefix(args[i+1], "--") {
			return usage
		}
		i++
		v := args[i]
		var err error
		switch flag {
		case "--ttl":
			if in.TTL, err = time.ParseDuration(v); err != nil {
				return fmt.Errorf("--ttl is a duration such as 30m, 1h or 24h")
			}
		case "--name":
			in.Name = v
		case "--models":
			in.Models = list(v)
		case "--accounts":
			in.Accounts = list(v)
		case "--tokens":
			if in.Tokens, err = strconv.ParseInt(v, 10, 64); err != nil || in.Tokens <= 0 {
				return fmt.Errorf("--tokens is a whole number above 0")
			}
		case "--cost":
			if in.Cost, err = strconv.ParseFloat(v, 64); err != nil || in.Cost <= 0 {
				return fmt.Errorf("--cost is an amount in USD above 0")
			}
		case "--from":
			in.Issuer = v
		}
	}
	if in.TTL == 0 {
		return usage
	}
	k, err := access.IssueKey(in)
	if err != nil {
		return err
	}
	if asJSON {
		b, err := json.MarshalIndent(k, "", "  ")
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(out, string(b))
		return err
	}
	_, err = fmt.Fprintln(out, k.Key)
	return err
}

// gatewayKeyIssuer shows or sets whether a key may issue short-lived keys
// under itself (POST /v1/magpie/keys with it), each held to it:
//
//	magpie gateway-key issuer <id> [on | off]
func gatewayKeyIssuer(out io.Writer, args []string) error {
	usage := fmt.Errorf("usage: magpie gateway-key issuer <id> [on | off]")
	if len(args) == 0 || len(args) > 2 {
		return usage
	}
	id := args[0]
	if len(args) == 2 {
		if args[1] != "on" && args[1] != "off" {
			return usage
		}
		if _, err := access.Update("issuer-key", access.Change{Key: id, Issues: args[1] == "on"}); err != nil {
			return err
		}
	}
	keys, err := access.List()
	if err != nil {
		return err
	}
	i := slices.IndexFunc(keys, func(k access.Key) bool { return k.ID == id })
	if i < 0 {
		return fmt.Errorf("Key not found")
	}
	if keys[i].Issues {
		_, err = fmt.Fprintf(out, "%s: may issue short-lived keys, each held to its own models, accounts, limits and life\n", keys[i].Name)
	} else {
		_, err = fmt.Fprintf(out, "%s: issues no keys\n", keys[i].Name)
	}
	return err
}

// gatewayKeyOIDC writes the rules a CI job's OIDC token is traded for a
// key by (#4531, package oidc):
//
//	magpie gateway-key oidc [list]
//	magpie gateway-key oidc add --key <id> --repo owner/name [--owner o] [--ref r] [--environment e] [--claim name=value]… [--ttl 1h] [--issuer URL] [--audience aud]
//	magpie gateway-key oidc remove <rule id>
func gatewayKeyOIDC(out io.Writer, args []string) error {
	usage := fmt.Errorf("usage: magpie gateway-key oidc [list] | add --key <id> --repo owner/name [--owner <owner>] [--ref refs/heads/main] [--environment <name>] [--claim name=value]… [--ttl 1h] [--issuer URL] [--audience <aud>] | remove <rule id>")
	if len(args) == 0 || args[0] == "list" {
		if len(args) > 1 {
			return usage
		}
		rules, err := oidc.List()
		if err != nil {
			return err
		}
		if len(rules) == 0 {
			_, err = fmt.Fprintln(out, "No OIDC rules: magpie gateway-key oidc add --key <id> --repo owner/name")
			return err
		}
		w := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
		fmt.Fprintln(w, "ID\tKEY\tTTL\tAUDIENCE\tCLAIMS\tISSUER")
		for _, r := range rules {
			names := slices.Sorted(maps.Keys(r.Claims))
			claims := make([]string, len(names))
			for i, k := range names {
				claims[i] = k + "=" + r.Claims[k]
			}
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\n", r.ID, r.Key, r.Lifetime(), r.Audience, strings.Join(claims, " "), r.Issuer)
		}
		return w.Flush()
	}
	switch args[0] {
	case "remove":
		if len(args) != 2 {
			return usage
		}
		if err := oidc.Remove(args[1]); err != nil {
			return err
		}
		_, err := fmt.Fprintln(out, "OIDC rule removed")
		return err
	case "add":
	default:
		return usage
	}
	r := oidc.Rule{Claims: map[string]string{}}
	rest := args[1:]
	for len(rest) > 0 {
		if len(rest) < 2 || strings.HasPrefix(rest[1], "--") {
			return usage
		}
		flag, v := rest[0], rest[1]
		rest = rest[2:]
		switch flag {
		case "--key":
			r.Key = v
		case "--repo":
			r.Claims["repository"] = v
		case "--owner":
			r.Claims["repository_owner"] = v
		case "--ref":
			r.Claims["ref"] = v
		case "--environment":
			r.Claims["environment"] = v
		case "--claim":
			k, val, ok := strings.Cut(v, "=")
			if !ok {
				return usage
			}
			r.Claims[k] = val
		case "--ttl":
			d, err := time.ParseDuration(v)
			if err != nil {
				return fmt.Errorf("--ttl is a duration such as 1h or 30m: %q", v)
			}
			r.TTL = int64(d / time.Second)
			if r.TTL == 0 {
				r.TTL = -1 // refused below as too short, not taken as the default
			}
		case "--issuer":
			r.Issuer = v
		case "--audience":
			r.Audience = v
		default:
			return usage
		}
	}
	if r.Key == "" {
		return usage
	}
	r, err := oidc.Add(r)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(out, "OIDC rule %s: a token from %s with audience %s and %d claim(s) matched gets a key issued under %s, living up to %s.\nPOST it to /v1/magpie/keys/oidc as Authorization: Bearer <token>.\n", r.ID, r.Issuer, r.Audience, len(r.Claims), r.Key, r.Lifetime())
	return err
}
