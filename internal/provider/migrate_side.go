package provider

// Movers for the subscriptions whose agent keeps an account of its own
// (Devin, Grok, Command Code, Cursor): the plugin takes that one the way
// its own "CLI's sign-in" method does, reading or copying what the CLI
// keeps, and the built-in keeps reading it after a move back; magpie's
// further accounts go over as the plugin keeps a sign-in.

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func init() {
	movers["devin"] = &mover{
		pkg:    "@magpie-community/opencode-devin-auth",
		min:    "0.1.49", // 0.1.49: a Gemini step's thought signature goes to the client on its first call's extra_content.google.thought_signature and comes back from the client's history first, so a restart mid tool loop or a step another provider answered no longer leaves Devin's Gemini models answering empty (plugins#1769, Darkatse); 0.1.48: the cache keepalive starts only after a reply that left at least half its prompt in the cache (a compaction request cached only as far as its system, its long conversation after it unmarked, no longer has each ping send that conversation again as ordinary input), and a ping that left most of its prompt uncached stops them at once (plugins #1727, heyduanping); 0.1.47: a tool's parameter descriptions go with its own, so Cursor's tools are taken (plugins #1674); 0.1.46: every model says its window again (Devin now gives it in model_info alone, so SWE-2.1 and the rest went out with 0, @noting_ever on X); 0.1.45: a request Devin took and then went quiet on (no head, or no frame, for 5 minutes) ends in a 504 the agent can send again, rather than waiting on keepalives for 20 minutes; 0.1.44: a long conversation Devin refuses with "There is an issue with this request, please try a different model" goes so it can take it: a picture as the type its bytes are, not the one it was said to be (Devin refuses a PNG labelled JPEG); no user prompt of white space alone; thinking with a signature Devin turns away sent again once without it; and past half the model's window the refusal is a 400 "input is too long for the model's context", so the agent compacts (a1pha1nthefog on X); 0.1.42: when neither Devin nor the devin CLI names the account's models, the snapshot list is marked fell back, so magpie keeps the account's last good list and the models picked from it (Archivemylife on X, agy-cli's sibling); 0.1.41: a Gemini model's reply goes back on the next request with its thought signature, signature_type "gemini" and the model that wrote it, as the devin CLI sends it, so Gemini 4 Hydrogen keeps its thoughts through a tool loop (liuzhengdong99 on X); 0.1.40: a key typed in, such as a service user's cog_… key, is a sign-in method of its own ("Devin API key (cog_…)", OpenCode 2's key method too), sent to chat and usage as a sign-in's token is; the first usage read names the account (wuxudongxd on X); 0.1.36: a model that isn't Claude gets its earlier turns' reasoning back as unsigned thinking (field 11) from chat completions' reasoning_content, OpenCode 2's reasoning parts and Messages thinking blocks, so swe-2 keeps thinking through a tool loop; Claude still gets only signed thinking (plugins #703, kamikakushi); 0.1.35: Claude's thinking keeps its signature: delta_signature and its type are read, a Messages reply's thinking block carries the signature (a signature_delta when streamed), and the next request sends the signed thinking back with signature and signature_type (plugins #665, Vigilans); 0.1.34: keepalive pings are timed from when the request before them was sent, not from its reply's end, so a long reply or a slow ping no longer puts the next past Devin's 5-minute cache (plugins #626, zelong77); the keepalive key reads the session and subagent magpie names (x-magpie-session, x-magpie-subagent), so a permission check whose merged history grew replaces its pings (plugins #620, zelong77); 0.1.33: a Claude Code Auto permission check whose history grew in its first message replaces its keepalive pings instead of adding a task beside them; the key is the session, agent, instructions and tools (plugins #620, zelong77); 0.1.32: a system notice partway through a conversation goes to Devin as a user prompt in its place, with its cache mark, and one that arrives while tool calls wait for results goes after them (plugins #599, leosocy); 0.1.31: each keepalive ping is reported through magpie.usage (a Cache keep-alive call on the conversation's model and account, with its tokens), and package.json gives the interval and ping count's defaults to the Plugins › Options editor (plugins #592, zelong77); 0.1.30: an opt-in cache keepalive, "Keep the cache warm" (off by default): after a reply that used the cache, the same request goes again every 285 s with "continue" and max_tokens 1, as the devin CLI does, until the conversation's next request, a 401, 402 or 429, two misses or 6 pings (plugins #592, zelong77); 0.1.29: a failed tool result on the Messages path says "Error: " first, as on chat completions; 0.1.28: Devin's Claude models are asked on Anthropic's Messages API, each block of the client's its own prompt with Devin's cache mark where the client put cache_control, so a grown history is read from the cache (plugins #566, zelong77); 0.1.27: SWE-2 asked with no effort goes as a free variant, never a paid -lightning one Devin lists first, and as SNAPSHOT's swe-2-high when the account's list leaves the family out, not the bare family id; a model list Devin won't give is logged and shown in usage ("Free models: unknown"), not swallowed (zws13579 on Discord, plugins #533); 0.1.26: a usage read Devin answers 401 marks the account signed out, so its rows offer Sign in again, and a clean read takes the mark off (blue12345655 on Discord); 0.1.25: an anyOf beside a type below a tool's root (what the gateway writes for a Gemini model) goes to Devin's Gemini models merged or as a oneOf, so Kimi Code's Read no longer 400s (plugins #458); 0.1.24: the CLI's sign-in keeps its "cli" mark as the string OpenCode stores, so OpenCode 1 keeps the account (plugins #396); 0.1.23: a reply with only usage or metadata is refused before the stream starts, not passed on as an empty success (plugins #297); 0.1.22: organisations under one email are kept apart, each with its own quota (plugins #296); 0.1.21: a chat request past 8 KiB goes as a gzipped Connect frame, as the devin CLI sends it, where an uncompressed large one could be refused 413 (plugins #275); 0.1.20: a tool result's images go to Devin on the tool message that answers the call, as the built-in sent them; 0.1.19: Devin answers in JSON when the request asks for it (response_format into the instructions, as the built-in); 0.1.18: a tool whose parameters have a root anyOf, oneOf or allOf goes as a plain object (#1196), a branch that is a union itself folded too (#1271); a turn's parallel calls split over two assistant messages keep their results (#1275); a temperature or top_p of 0 goes as 1e-6, which Devin takes (plugins #50); a call id with ":" or "#" goes to the agent as one Claude Code takes, and back to Devin as it was (#1304); a week used up, its share left out of GetUserStatus, is 100% and holds the account until its reset (面条); SWE-2, which Devin's quota doesn't count (its Free cost tier), is left out of the day and week and listed free, so a used-up quota no longer holds it (太陽と向日葵); a tool schema with a list type, an array with no items, or properties or an enum with no type goes to a Gemini model in a shape it takes, not "There is an issue with this request" (7eleven); each model carries the price Devin lists for it, and SWE-2 stays free beside the -lightning variants Devin now files under it (太陽と向日葵, Usage showed no cost)
		agents: []string{"devin"},
		out: func() ([]Moving, error) {
			var out []Moving
			for _, l := range devinLogins() {
				key, server, err := DevinAuthAt(l.Home)
				if err != nil {
					continue
				}
				// the CLI's own account has its plan from the CLI, as the
				// built-in shows it, not saved on its row
				plan := l.Plan
				if l.Home == "" {
					if _, p, ok := devinIdentity(); ok && p != "" {
						plan = p
					}
				}
				md := map[string]any{"email": l.User}
				if plan != "" {
					md["plan"] = plan
				}
				if s := strings.TrimRight(server, "/"); s != "" && s != devinServer {
					md["server"] = s
				}
				if l.Home == "" {
					md["cli"] = "true" // the plugin reads the CLI's key again, as the built-in does; a string, as OpenCode keeps metadata
				}
				out = append(out, Moving{User: l.User, First: l.Active, On: l.On, Lapsed: l.Lapsed != "", Plan: plan, Own: l.Home == "",
					Auth: map[string]any{"type": "api", "key": key, "metadata": md}})
			}
			return out, nil
		},
		back: func(ls []savedLogin, user string, auth map[string]any) ([]savedLogin, string, error) {
			key := str(auth["key"])
			md, _ := auth["metadata"].(map[string]any)
			if key == "" {
				return ls, "", errors.New("Devin: an unreadable plugin sign-in")
			}
			if own, _, err := DevinAuthAt(""); err == nil && (own == key || cliMarked(md)) {
				return ls, ownUser(ls, "devin", str(md["email"])), nil
			}
			if user == "" {
				user = str(md["email"])
			}
			if user == "" {
				return ls, "", errors.New("Devin: a plugin sign-in with no account")
			}
			i := backInto(&ls, "devin", user)
			home := ls[i].Home
			if home == "" {
				// the home the account had before the move, which it still has
				home = devinHomeWith(key)
			}
			if k, _, err := DevinAuthAt(home); home == "" || err != nil || k != key {
				if home == "" {
					h, err := newDevinHome()
					if err != nil {
						return ls, "", err
					}
					home = h
				}
				if err := os.MkdirAll(filepath.Dir(devinCredentialsAt(home)), 0o700); err != nil {
					return ls, "", err
				}
				if err := writePrivate(devinCredentialsAt(home), devinCredentials(key, str(md["server"]), "", "")); err != nil {
					return ls, "", err
				}
			}
			ls[i].Home, ls[i].Lapsed, ls[i].Seen = home, "", time.Now().UTC().Truncate(time.Second)
			if p := str(md["plan"]); p != "" {
				ls[i].Plan = p
			}
			return ls, ls[i].User, nil
		},
	}

	// Grok's plugin reads the CLI's auth.json in the home its sign-in
	// names, as the built-in does: the homes stay where they are.
	movers["grok"] = &mover{
		pkg:    "@magpie-community/opencode-grok-auth",
		min:    "0.2.9", // a renewal that failed is not tried again until a wait has passed (1 minute, doubling to an hour), and a sign-in Grok ended is marked expired once instead of running Grok Build on every pass (plugins#1711); /v1/audio/transcriptions goes to xAI's /v1/stt, the speech to text Grok Build's voice dictation uses, signed with the account's sign-in (CoderCCz on X); a Responses stream cut before its first byte is asked again, up to three times, and a retry's 429 or 401 comes back as itself; a later cut is passed on to its end for magpie to close as a whole response.failed, with no frame of the plugin's own, and an upstream response.failed or error goes as it came (plugins#852); a 401 that isn't Grok judging the token ("Authentication required", not "Invalid or expired credentials"), on a token Grok Build left as it was and not past its end, is a 503 with Retry-After that keeps the sign-in, not "add the account in magpie again", and a 401's wait on Grok Build's renewal is capped at 15s (plugins#818); the sign-in page opens once, where Grok Build opened it and magpie again (andyfmyth on X); a Go key the Provider API refuses is taken as Go's and asked at /alpha/generate (#969); a failure's status and its sign-in mark as the built-in's; grok-4.7's reasoning levels; the sign-in renewed ahead of time through auth.refresh; a 429 shows a spent Rate limit window until it lifts; a login with no link says why; a tool whose parameters are a root union goes as a plain object (#1271); a plain Codex agent_message (a subagent's task or reply) goes as the user's message, not refused with 422 "unknown item type", a sealed one as it came (plugins#61); a model Grok lists at two windows is offered at each, grok-4.7@500k sent with x-grok-context-window (plugins#83); a window offered without a k (grok-4.7@131072) goes as that window, not as a model named so (#1679); a sign-in without Grok Build names GROK_BIN_DIR (#2223); a sign-in with no email (an X account) is kept by its xAI user id, GROK_AUTH_PATH no longer takes it elsewhere, and a login that leaves none says where it looked; a tool_choice with no tools beside it, which magpie hands the plugin as "none" when a client turned tools off (#3110), is left out before Grok; a 401 renews once through Grok Build and retries, a renewal that leaves the same token says Grok Build couldn't renew it, not that the sign-in expired, and a half-written auth.json is read again (plugins#324); a Responses request asks for Grok Build's loop checks (x-grok-doom-loop-check 1024, x-grok-exact-repetition-check 64), so a reply that repeats itself is stopped after ~1K tokens instead of running to max output (#3594); Codex's include loses output.encrypted_content, which Grok refused with 400 "Argument not supported" (plugins#524); a tool_choice object of a type Grok's backend doesn't take, which magpie hands the plugin to read so it adds no x_search over an allowed_tools (#3153), is left out before Grok
		agents: []string{"grok"},
		out: func() ([]Moving, error) {
			var out []Moving
			for _, l := range grokLogins() {
				c, ok := readGrokCredential(l.Home)
				if !ok {
					continue
				}
				var exp int64
				if !c.ExpiresAt.IsZero() {
					exp = c.ExpiresAt.UnixMilli()
				}
				out = append(out, Moving{User: l.User, First: l.Active, On: l.On, Lapsed: l.Lapsed != "", Plan: l.Plan, Own: samePath(l.Home, GrokHome()),
					Auth: map[string]any{"type": "oauth", "refresh": l.Home, "access": c.Key, "expires": exp, "accountId": firstNonEmpty(c.Email, l.User)}})
			}
			return out, nil
		},
		back: func(ls []savedLogin, user string, auth map[string]any) ([]savedLogin, string, error) {
			home := str(auth["refresh"])
			if home == "" {
				return ls, "", errors.New("Grok: an unreadable plugin sign-in")
			}
			if samePath(home, GrokHome()) {
				return ls, ownUser(ls, "grok", str(auth["accountId"])), nil
			}
			if c, ok := readGrokCredential(home); ok && c.Email != "" {
				user = c.Email
			} else if user == "" {
				user = str(auth["accountId"])
			}
			if user == "" {
				return ls, "", errors.New("Grok: a plugin sign-in with no account")
			}
			i := backInto(&ls, "grok", user)
			ls[i].Home, ls[i].Lapsed, ls[i].Seen = home, "", time.Now().UTC().Truncate(time.Second)
			return ls, ls[i].User, nil
		},
	}

	movers[CommandCodePlanID] = &mover{
		pkg:    "@magpie-community/opencode-commandcode-auth",
		min:    "0.1.22", // 0.1.22: reflection/beam (and a model the Provider API asks the same of) is sent each earlier assistant message's reasoning back as reasoning_content, "." where there is none, so its second turn isn't turned away with "Missing required parameter: 'messages[N].reasoning_content'" (EDwinpzy on Discord); 0.1.21: a Google model's tool schemas have a $ref Google refuses (one into properties, not a direct child of $defs, such as dsh's #/properties/func/properties/triggers/items) written out, on the Provider API and on Go's /alpha/generate, so Gemini 3.8 Flash takes them; other models' schemas go as they came (kthink on Discord); 0.1.20: a Go, GOAT or Pro account's Credits window says the month in credits, the usage-value units Command Code counts those plans in ("0.20 / 70.00 credits", GOAT's 70 being its "up to $100"), not as dollars, with bought and free credits said beside it; a Provider account, pay as you go, shows its balance, not a $15 month (plugins #556, NeuroPaw); 0.1.19: a key Command Code refuses (a 401 or 403 that /alpha/whoami confirms) marks the account signed out, on a usage read and on a request's answer, so it is passed over and its row offers Sign in again, and a clean usage read takes the mark off (blue12345655 on Discord); 0.1.18: Jev (typesafe/jev), Command Code's decision model, which its model list doesn't name, is listed and marked as one, and its questions go to /provider/v1/systemone as command-code 1.88.2 asks them, so it can be a group's classifier and answer /v1/systemone (joeliu96872540 on X); 0.1.17: a plan account's Credits window goes second, after its 5 hours, so the account line and the menu bar, which show two windows, show the dollars left (01huadalang on Discord); 0.1.16: the Go catalog goes with the CLI's own User-Agent and /alpha/generate with the working folder's slug, as command-code 1.88.0 sends them, not "magpie" (plugins #352); 0.1.15: DeepSeek V4 Pro, V4 Flash, V4 Flash Vision, V4.1 Flash and V4.1 Flash Fast offer an off level, sent to the Provider API as reasoning_effort "off" (plugins #334); 0.1.14: a Zero Data Retention switch (or CMD_ZDR=1) sends x-cmd-zdr: 1 on the Provider API and /alpha/generate, as the CLI does (plugins #246); 0.1.13: the Credits window resets at the plan's period end (#2454); the models the built-in counted free are marked free; max_tokens capped at 200,000 as the built-in; 0.1.12: each plan lists only the models its plan may use, as the CLI's table has it, so a Go account no longer lists GOAT's (plugins 49e9d89, 01huadalang on Discord); 0.1.11: a streamed Go reply the upstream cuts off after it has said something ends cut short with a note, not a lost turn (plugins #91); 0.1.10: a Go request says the agent's folder and git repository as magpie tells them, not the home's (plugins #86); 0.1.9: a Go key the Provider API refuses is taken as Go's and asked at /alpha/generate (#969); a failure's status and its sign-in mark as the built-in's; a Go account lists Go's models; a model the plugin doesn't know takes pictures as models.dev says
		agents: []string{CommandCodePlanID},
		out: func() ([]Moving, error) {
			var out []Moving
			for _, l := range cmdLogins() {
				md := map[string]any{"email": l.User}
				if l.auth.UserID != "" {
					md["userId"] = l.auth.UserID
				}
				if l.auth.KeyName != "" {
					md["keyName"] = l.auth.KeyName
				}
				if l.Plan != "" {
					md["plan"] = l.Plan
				}
				if l.Own {
					md["cli"] = true // the plugin reads the CLI's key again, as the built-in does
				}
				out = append(out, Moving{User: l.User, First: l.Active, On: l.On, Lapsed: l.Lapsed != "", Plan: l.Plan, Own: l.Own,
					Auth: map[string]any{"type": "api", "key": l.auth.APIKey, "metadata": md}})
			}
			return out, nil
		},
		back: func(ls []savedLogin, user string, auth map[string]any) ([]savedLogin, string, error) {
			key := str(auth["key"])
			md, _ := auth["metadata"].(map[string]any)
			if key == "" {
				return ls, "", errors.New("Command Code: an unreadable plugin sign-in")
			}
			if _, own, ok := cmdOwn(); ok && (own.APIKey == key || cliMarked(md)) {
				return ls, ownUser(ls, CommandCodePlanID, str(md["email"])), nil
			}
			i := -1
			// the same key signed in under another name is the same account
			for j, l := range ls {
				if a, ok := cmdSaved(l); ok && l.Agent == CommandCodePlanID && a.APIKey == key {
					i = j
				}
			}
			if i < 0 {
				if user == "" {
					user = str(md["email"])
				}
				if user == "" {
					return ls, "", errors.New("Command Code: a plugin sign-in with no account")
				}
				i = backInto(&ls, CommandCodePlanID, user)
			}
			a, _ := cmdSaved(ls[i])
			a.APIKey = key
			if v := str(md["userId"]); v != "" {
				a.UserID = v
			}
			if v := str(md["keyName"]); v != "" {
				a.KeyName = v
			}
			if a.UserName == "" && a.UserID != ls[i].User {
				a.UserName = ls[i].User
			}
			ls[i].Auth, ls[i].Lapsed, ls[i].Seen = []byte(jsonText(a)), "", time.Now().UTC().Truncate(time.Second)
			if p := str(md["plan"]); p != "" {
				ls[i].Plan = p
			}
			return ls, ls[i].User, nil
		},
	}

	// Cursor's one account is cursor-agent's own, which magpie never keeps:
	// the plugin reads cursor-agent's token as the built-in does.
	movers["cursor"] = &mover{
		pkg:    "@magpie-community/opencode-cursor-auth",
		min:    "0.2.61", // 0.2.61: with Estimate tool steps on, a conversation Cursor hasn't counted a step of yet, as OpenCode's compaction starts one (its first user message becomes a <conversation-checkpoint>), is scaled by the last factor of the same account and session, else of the same account and model, before the plain estimate; each kept for the 256 counted last (plugins#1615, infinitr0us); 0.2.60: a conversation keeps up to 8 checkpoints, lent rather than used up and found by the exact history each ends, so a Rewind to an earlier turn or a Fork of one goes on from that turn's checkpoint; another conversation of the same account goes on from a turn only past the Run's own tool calls; blobs kept turns share are kept once; a checkpoint Cursor refuses before any output is let go (plugins#1735, jjaychen1e); 0.2.59: with Estimate tool steps on, a tool step Cursor hasn't counted yet reports the plugin's estimate scaled by how far it was off on the last step Cursor counted in the same conversation (clamped to 0.5 to 4x, learnt only from estimates of 1,000 tokens or more), still marked usage.magpie_estimated and never booked, so the estimate a client compacts by follows Cursor's own count of that conversation's prompt (plugins#1615, infinitr0us); 0.2.58: an opt-in plugin option, Estimate tool steps (estimate_tool_steps, off by default), has a tool step Cursor hasn't counted yet report the plugin's estimate of its prompt instead of 0, marked usage.magpie_estimated, which magpie (v0.1.5137) tells the client and never books, so OpenCode can compact by prompt size while magpie's totals stay Cursor's own counts (plugins#1615); 0.2.57: Checkpoint resume is on by default: a clean turn's next user turn goes on from the checkpoint Cursor sent, with a ResumeAction that keeps the caller's system prompt, so the earlier turns stay in Cursor's prompt cache; `"checkpoint_resume": false` in the plugin's options turns it off, back to 0.2.55 (plugins#1402, jjaychen1e); 0.2.56: that Checkpoint resume, as a test switch off by default; 0.2.55: a conversation's next user turn goes from its own history again, never as a UserMessageAction on the checkpoint Cursor sent at the end of the last one, since Cursor's server writes its own CLI system prompt over that checkpoint's root prompt: from the second turn on the caller's system prompt (Claude Code's, Codex's, OpenCode's rules) was lost and that turn's prompt cache missed; from history it stays, and the earlier turns are cached; a tool batch's results still wait 5 minutes (plugins#1402, jjaychen1e); 0.2.54: a resource_exhausted that says Cursor's model provider failed for now ("Network Error … This might be temporary - please try again in a moment") is a 503 with Cursor's words, not a 429 "usage limit reached", so OpenCode retries it instead of stopping the turn; text that names a quota or limit stays a 429 (plugins#1290, infinitr0us; plugins#1307, liyihang866); 0.2.53: a conversation's next user turn goes on from the checkpoint Cursor sent at the end of the last one, as cursor-agent does, when the history is exactly that turn's and then the user's new words, so the earlier turns stay in Cursor's prompt cache instead of being sent again uncached; a checkpoint Cursor refuses goes from the history in the same request; a tool batch's results wait 5 minutes, not 120 s, so a long build no longer cuts the Run (plugins#1402, jjaychen1e); 0.2.52: a Fable model whose data retention policy the account (Privacy Mode on) hasn't approved says so and links the dashboard page to approve it, a 403 that rests that model on that account only, not a 502 with Cursor's words alone (plugins #1615, easyku); 0.2.50: a step that ends in tool calls reports the input, output and cache tokens Cursor counted for it, not 0, so a relay or client reading usage per reply sees each step (plugins #1615, easyku); 0.2.46: a quiet Run's error says the stream timed out, so Pi retries it (plugins #1075, wuuli); 0.2.44: auth.calls lists the account's calls made outside magpie (Cursor's editor and cursor-agent, from the dashboard's usage events, less the plugin's own conversations), which magpie counts on its Usage page (WaiooT on X); 0.2.43: Cursor is asked for each model call's usage (emit_model_call_usage), and a multi-step native turn's final step reports that call's exact counts (ModelCallCompletedUpdate) instead of an estimated share, the rest still billed as usage.magpie_deferred; a stateless step counted that way no longer polls the dashboard (plugins#796, nicegui); 0.2.42: a parallel tool batch whose step gets a checkpoint mid-batch, after Cursor sent the tool count first, is no longer sealed on that checkpoint with calls still to come (plugins#788, nicegui); 0.2.41: a short session whose parent Run waits on tool results no longer loses that step's usage. The later Run of the conversation collects it, and it is counted once (plugins#706, ooboqoo); 0.2.40: a new user turn whose earlier native calls all have their results gets a retained Run of its own, with those calls as imported history, instead of rebuilding every later tool step on a fresh stateless Run (plugins#672, ooboqoo); 0.2.39: an account Cursor blocks Claude for (Claude in the usable list, not the picker) gets it from the full catalog (AvailableModels scope 3) as the picker's models are listed, once per context size (claude-opus-5-5@300k, @1m, the 1m size in Max Mode), with the efforts the account is served and only the parameters the model defines, instead of one 200K fallback entry per family (plugins#634, jiaohanying); 0.2.38: loads on OpenCode 2.x through a default {id, setup} (plugins#657); 0.2.37: a tool step with under 10 minutes of a retained native Run's 15-minute lifetime left starts on a fresh Run from the history instead of going on in the old one (a long answer ran past the deadline with 494 s left), and a Run the deadline still cuts mid-answer says "native Run lifetime expired: the Run timed out; retry your request", words Pi and magpie ask again on (plugins#616, #4419, ggbdpq); 0.2.36: a stateless Run whose step sent its calls and then only heartbeats, with no tool count, hands the calls that came to the caller 60 s after Cursor's last frame that wasn't a heartbeat, instead of waiting 240 s to go quiet; a call still being written holds it (plugins#550); 0.2.35: a step ends on the calls Cursor completed itself (counted in its tool count, never sent here) or on a checkpoint whose pending calls are the ones held here, so a Run no longer waits out its heartbeats after an exec (plugins#550); 0.2.34: the "went quiet" error names a checkpoint that was the last message (its number in the Run, which of its step's, how many in a row, the kinds before it), and an opt-in plugin option, Wire trace (wire_trace, off by default), saves a failed Run's frames as shape only (kinds, field numbers, sizes, timings; no text, tokens or ids) to cursor-traces in magpie's folder (plugins #550); 0.2.33: free credit shows on the Usage card, aside: the plan's bonus ("+$X on us", the IDE's "free usage on us") and each active credit grant (GetUsageLimitStatusAndActiveGrants: spent / total, expiry, the models or clients it covers); a pool spent while a grant cursor-agent can use still pays no longer stops the models it covers (CryptoSarom on X); 0.2.32: a plan of Cursor's merged billing (GetPlanInfo isMerged, the newer plans), which has no Other Models pool, shows its included usage as one Weekly window that counts every model (Monthly on a monthly plan), with no Cursor Models, Other Models or Total, as the dashboard's "Weekly usage limit" (majiang_ai on X); 0.2.31: an opt-in plugin option, Included usage only (included_only, off by default), keeps an account in routing only while Cursor Models and Other Models (an Enterprise account's allowance) last; On-demand and Total are then shown only, read at each usage reading (plugins #485); 0.2.30: an Enterprise account, whose period usage has no plan pools, shows its overall allowance from the website's usage-summary, aside while team on-demand is unlimited or has room (lexleizou, #3288, plugins #391); 0.2.29: a native Run over HTTP/1.1 (every chat request; 0.2.28 changed only the stateless fallback) sends its history's blobs 16 at a time instead of one round trip each before the model starts, 37 s to first token on a 30-step agent history now 4-9 s (ysm119 on Discord); 0.2.28: a chat request no longer waits for a model list Cursor can't give: a list past its keep is used while a new one is asked for, requests at once share one ask, and after a failed ask requests go without it for 5 minutes instead of each waiting up to 30 s before its Run (0.2.27 never reached npm on its own); 0.2.26: a picker model whose default thinks while the account lists it only without thinking (a Team's claude-haiku-5-5), or the other way round, runs each of its ids as the one the account lists, not as a picker variant Cursor doesn't serve it (ysm119 on Discord); 0.2.25: a family only cursor-agent lists is named without the tier Cursor puts in its name ("Claude Opus 5 1M Medium Thinking" is Claude Opus 5 Thinking, its tiers the reasoning levels), and an id with thinking the account lists only without it (claude-haiku-5-5-thinking, from 0.1.x) runs on the model it has, or the other way round, never sent as an id Cursor answers "AI Model Not Found" for (ysm119 on Discord); 0.2.24: a family cursor-agent lists that the account's picker lacks (claude-opus-5-5-low … -max) is listed once and runs as the usable id its effort picks, and a stale @size id runs at the nearest size, never sent as an id Cursor answers "AI Model Not Found" for (ysm119 on Discord); 0.2.23: a Team account sends its x-cursor-team-id (plugins #231); 0.2.22: a heartbeat keeps a counted tool batch open (plugins #377); 0.2.20: the MCP server the caller's tools go to Cursor under is "tools", so nothing sent to Cursor (the tool catalog in the prompt, each call, each tool definition) names magpie, and a call under the old "magpie" name is still read back; 0.2.19: two different native tool counts in one step, before any output and with no result submitted, rebuild once from the history instead of failing as "inconsistent native tool count" (plugins #207); 0.2.18: a failed tool result reaches Cursor as failed on the stateless path too; the keychain token is read once per 10s and, after a refused read, not asked again for 10 minutes, as the built-in; 0.2.17: a tool-result continuation in a Run's last minute rebuilds from the supplied history before writing results, not a 502 "native Run lifetime expired" (plugins #157); 0.2.16: a multi-step native turn's last step reports its own share of the turn's usage, the rest billed as usage.magpie_deferred, so Codex doesn't read 1.1M as a 61K context and compact at once (plugins #156); a step's calls get the batch wait from the latest one, so a step of many long calls isn't failed as "did not complete its declared native tool batch" (plugins #155); 0.2.15: calls the plugin answers itself (a tool the request doesn't have, get_mcp_tools) count toward Cursor's tool count, so a step with one isn't failed as "inconsistent native tool count" or a batch never completed, and a long history's blob burst waits for a slow link instead of failing as "native outbound messages limit reached" (plugins #142); 0.2.14: a Run tool call stays on one native Cursor session across its result, and a tool that outlasts Cursor resumes stateless, not as a failed turn (plugins #135); 0.2.13: a Run cancelled while it opens is closed upstream, not left streaming for nobody (plugins #130), and dashboard usage is collected per account, so one account never takes another's event as its debt (plugins #131); 0.2.12: Grok Bot is among the panel's three rings ahead of an On-demand with no limit, which is only a dollar figure (#2213); 0.2.11: a step's usage is its own, and what it collected of earlier steps goes as usage.magpie_deferred, billed with it but never told as its prompt, so pi's context isn't inflated (#1053, plugins #101); 0.2.10: a Team member with no limit of their own spends the team's on-demand pool, which is shown and counted as the limit, not as unlimited (#1868); 0.2.9: a default model whose own branch stops short of the asked effort goes to its nearest effort, so the id and its parameters agree (plugins #55); 0.2.8: a failure's status and its sign-in mark as the built-in's; Max Mode models retried in Max Mode; glm-5.3 listed; catalog entries written as CallDynamicTool calls, an empty turn retried (plugins #11); a tool step's usage from the dashboard's usage event, cache included (#676); far from Cursor a step whose event shows late is counted by the conversation's next steps instead of guessed (#1053); a turn's parallel calls split over two assistant messages keep their results (#1275); the list is Cursor's picker, a model once per context size with that window, effort and fast sent as the variant's parameters, and an id 0.1.x listed still runs as the variant it stood for (plugins #51); an id 0.1.x listed, at an effort only its other branch has, goes as that branch's nearest effort, not as the default's id with parameters that contradict it (plugins #54); a model listed at a size Cursor has a fast variant of says fast, for magpie's Fast switch (#1360); a Run HTTP/2 can't open (a proxy or network that blocks it, "h2 is not supported") goes over HTTP/1.1 as RunSSE + BidiAppend on api2 (plugins #59); a model asked for by its bare name (grok-4.7) counts in the pool its sized ids (grok-4.7@256k) are in (Will on Discord); an account with a Grok Bot allowance shows it on its Usage card, aside, so a spent Bot never stops Cursor requests (plugins #64); an account that may spend on-demand (a team or enterprise that pays past the included usage) is not used up when its included pools are, its On-demand spend is (fottencity on Discord, #1476); an assistant turn's reasoning_content is kept across a tool continuation (plugins #82); an empty reply says what Cursor's Run sent before it, so the next report shows why (plugins #60)
		agents: []string{"cursor"},
		out: func() ([]Moving, error) {
			if CursorExecutable() == "" || cursorSignedOut() {
				return nil, nil
			}
			user, plan, ok := cursorIdentity()
			if !ok || user == "" {
				return nil, nil
			}
			a := map[string]any{"type": "oauth", "access": "", "refresh": cursorCLIMark, "expires": 0, "accountId": user}
			if plan != "" {
				a["plan"] = plan
			}
			return []Moving{{User: user, First: true, On: true, Own: true, Auth: a}}, nil
		},
		back: func(ls []savedLogin, user string, auth map[string]any) ([]savedLogin, string, error) {
			if str(auth["refresh"]) == cursorCLIMark {
				return ls, firstNonEmpty(user, str(auth["accountId"])), nil
			}
			// the built-in has nowhere to keep a token of its own
			// signed in in the browser through the plugin: the built-in
			// Cursor has nowhere to keep it
			return ls, "", errStays
		},
	}
}

const (
	devinServer   = "https://server.codeium.com"
	cursorCLIMark = "cursor-agent" // the Cursor plugin's sign-in that reads cursor-agent's token
)

// ownUser is the account the agent's own sign-in is saved as, else user.
func ownUser(ls []savedLogin, agent, user string) string {
	for _, l := range ls {
		if l.Agent == agent && l.own() && l.User != "" {
			return l.User
		}
	}
	return user
}

func samePath(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	return filepath.Clean(a) == filepath.Clean(b)
}

// devinHomeWith is the home of magpie's signed in with key, "" for none.
func devinHomeWith(key string) string {
	es, _ := os.ReadDir(devinAccountsDir())
	for _, e := range es {
		home := filepath.Join(devinAccountsDir(), e.Name())
		if k, _, err := DevinAuthAt(home); e.IsDir() && err == nil && k == key {
			return home
		}
	}
	return ""
}
