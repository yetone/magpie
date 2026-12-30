package gateway

// What a request's prompt is made of: the agent's system prompt, its tool
// definitions, the skills it lists, the instruction files it read in
// (CLAUDE.md, AGENTS.md), the files its tools read, its tools' other output, and the
// conversation, each as the tokens it takes of the model's context window.
// Read from the body the agent sent, as it sent it: the parsed Request has
// the system blocks run together, and Codex's additional_tools lifted out.
//
// The sizes are estimated as the body is read, then scaled to the prompt
// the vendor counted once it answers (calibrate). The Prompt keeps only
// names — the instruction files' and read files' paths, the tools' names,
// "turn 3" — never the prompt's text, and it is what goes in the routing
// history on disk. An item's text is read again from the body only when
// the context window card asks for it (PromptText), from the last few
// requests' bodies the trace holds in memory (keepBody).

import (
	"bytes"
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/provider"
)

// The kinds of a prompt's parts, in the order they are shown.
const (
	PartSystem  = "system"  // the agent's own prompt: system, developer and harness messages
	PartTools   = "tools"   // tool definitions
	PartSkills  = "skills"  // the skills the agent lists for the model to load
	PartMemory  = "memory"  // instruction files, reminders
	PartFiles   = "files"   // files and images the tools read in
	PartResults = "results" // the tools' other output
	PartChat    = "chat"    // what the user and the model said, the model's calls
	// PartUpstream is what the vendor counted beyond the agent's request:
	// added on its way, by the provider or its plugin (an agy-cli
	// plugin's agy puts its own system prompt and tools before the
	// agent's) or by magpie. It has no items and no text: the body the
	// card reads is the agent's (addedUpstream).
	PartUpstream = "upstream"
)

// partOrder is the parts of the request the agent sent; PartUpstream,
// shown last, isn't one of them.
var partOrder = []string{PartSystem, PartTools, PartSkills, PartMemory, PartFiles, PartResults, PartChat}

// Prompt is a request's prompt, part by part.
type Prompt struct {
	Window int `json:"window,omitempty"` // the window the agent was told for what it asked, when known
	// Tokens: the prompt, as the vendor counted it when Counted, the parts
	// scaled to it; estimated from the body before that
	Tokens  int  `json:"tokens"`
	Counted bool `json:"counted,omitempty"`
	// Held: the request named a previous response, whose turns the vendor
	// holds; they are in Tokens once counted, as the conversation
	Held  bool         `json:"held,omitempty"`
	Turns int          `json:"turns,omitempty"` // the user's turns in it
	Parts []PromptPart `json:"parts"`
	// sent is what the body's bytes were made of (sentSizes), for the
	// ledger row's Record.UpParts; never written to the routing history
	sent sentSizes
	// est is the estimate read from the body, before it was anchored or
	// counted (anchored); in memory only, 0 for a prompt read back from
	// the history
	est int
}

// sentSizes is a body's bytes by what they were, as the builder read the
// pieces it already had in hand: the agent's own prompt and its
// instructions (system, skills, memory), the tools' definitions, the
// images and documents sent inline, and all it read (the rest is the
// conversation, and the JSON around it). Counting them is a length added
// per piece, no second read of the body (#upload).
type sentSizes struct{ system, tools, images, all int }

// size is how many bytes a piece took in the body: its raw JSON, its
// text, an image's source, a sealed piece's size.
func (pc *PromptPiece) size() int { return len(pc.raw) + len(pc.img) + len(pc.Text) + pc.Size }

// PromptPart is one kind of what a prompt holds.
type PromptPart struct {
	Kind   string       `json:"kind"`
	Tokens int          `json:"tokens"`
	Items  []PromptItem `json:"items,omitempty"` // largest first, promptItems at most
}

// PromptItem is one thing in a part: a tool, an MCP server's tools, an
// instruction file, a file read, a turn.
type PromptItem struct {
	Name   string `json:"name"`
	Tag    string `json:"tag,omitempty"` // what it is: mcp, user, project, skills, reminder, image, read, shell, turn…
	N      int    `json:"n,omitempty"`   // how many it gathers: an MCP server's tools, a tool's results
	Tokens int    `json:"tokens"`
}

// promptItems is how many items a part keeps; the rest are summed in one.
const promptItems = 24

// tokensOf estimates the tokens of a text: about four characters a token
// for ASCII, a token a character for the rest (CJK, mostly).
func tokensOf(s string) int {
	ascii, other := 0, 0
	i, n := 0, len(s)
	for i+8 <= n {
		w := uint64(s[i]) | uint64(s[i+1])<<8 | uint64(s[i+2])<<16 | uint64(s[i+3])<<24 |
			uint64(s[i+4])<<32 | uint64(s[i+5])<<40 | uint64(s[i+6])<<48 | uint64(s[i+7])<<56
		if w&0x8080808080808080 != 0 {
			break
		}
		ascii += 8
		i += 8
	}
	for i < n {
		if s[i] < utf8.RuneSelf {
			ascii++
			i++
			continue
		}
		_, sz := utf8.DecodeRuneInString(s[i:])
		other++
		i += sz
	}
	return (ascii+3)/4 + other
}

func promptHex4(b []byte) rune {
	if len(b) < 6 || b[0] != '\\' || b[1] != 'u' {
		return -1
	}
	var r rune
	for _, c := range b[2:6] {
		r <<= 4
		switch {
		case '0' <= c && c <= '9':
			r |= rune(c - '0')
		case 'a' <= c && c <= 'f':
			r |= rune(c - 'a' + 10)
		case 'A' <= c && c <= 'F':
			r |= rune(c - 'A' + 10)
		default:
			return -1
		}
	}
	return r
}

// tokensAndLenJSONString returns tokensOf(decoded) and len(decoded) for a valid
// JSON string token raw (with quotes) without allocating the unquoted string.
func tokensAndLenJSONString(raw []byte) (tokens, byteLen int, ok bool) {
	if len(raw) < 2 || raw[0] != '"' || raw[len(raw)-1] != '"' {
		return 0, 0, false
	}
	s := raw[1 : len(raw)-1]
	if plainASCII(s) {
		return (len(s) + 3) / 4, len(s), true
	}
	ascii, other := 0, 0
	for r := 0; r < len(s); {
		for r+8 <= len(s) {
			w := uint64(s[r]) | uint64(s[r+1])<<8 | uint64(s[r+2])<<16 | uint64(s[r+3])<<24 |
				uint64(s[r+4])<<32 | uint64(s[r+5])<<40 | uint64(s[r+6])<<48 | uint64(s[r+7])<<56
			if stopsPlainASCII(w) {
				break
			}
			ascii += 8
			byteLen += 8
			r += 8
		}
		if r >= len(s) {
			break
		}
		c := s[r]
		if c < utf8.RuneSelf && c >= ' ' && c != '\\' && c != '"' {
			ascii++
			byteLen++
			r++
			continue
		}
		if c == '\\' {
			r++
			if r >= len(s) {
				return 0, 0, false
			}
			switch s[r] {
			case '"', '\\', '/', 'b', 'f', 'n', 'r', 't':
				ascii++
				byteLen++
				r++
			case 'u':
				rr := promptHex4(s[r-1:])
				if rr < 0 {
					return 0, 0, false
				}
				r += 5
				if utf16.IsSurrogate(rr) {
					if dec := utf16.DecodeRune(rr, promptHex4(s[r:])); dec != unicode.ReplacementChar {
						r += 6
						other++
						byteLen += utf8.RuneLen(dec)
						break
					}
					rr = unicode.ReplacementChar
				}
				if rr < utf8.RuneSelf {
					ascii++
					byteLen++
				} else {
					other++
					byteLen += utf8.RuneLen(rr)
				}
			default:
				return 0, 0, false
			}
			continue
		}
		if c == '"' || c < ' ' {
			return 0, 0, false
		}
		rr, sz := utf8.DecodeRune(s[r:])
		other++
		if rr == utf8.RuneError && sz == 1 {
			byteLen += 3
		} else {
			byteLen += sz
		}
		r += sz
	}
	return (ascii+3)/4 + other, byteLen, true
}

func rawTokens(b json.RawMessage) int { return (len(b) + 3) / 4 }

// imageTokens is what an image is taken to cost: about what Anthropic
// counts for a 1092×1092 one.
const imageTokens = 1600

// promptBuilder reads a body through decodeJSONView: what it keeps of
// the body, a piece's raw JSON, lives only as long as the builder, which
// the body outlives (promptOf's request; promptPieces' kept body, its
// pieces read out before PromptText returns). Each item's content and
// output copied out was 0.8 of the 14.9 MB a 680 KB Codex request
// allocated (#3383).
type itemKeyPair struct {
	tag, name string
}

type promptBuilder struct {
	parts map[string]map[itemKeyPair]*PromptItem
	turn  int
	held  bool
	calls map[string]toolCall // call id → what was called, for its result
	// past: the calls of the messages gone on from (goOn), never written
	past map[string]toolCall
	// keep: each item's text is kept too, in pieces, by part and item
	// (itemKey), for PromptText; off when only the sizes are read
	keep   bool
	pieces map[string][]PromptPiece
	// sent: the pieces' bytes by what they were (sentSizes); again off
	// while one tool result is shared among the files it read (result),
	// so its bytes count once
	sent  sentSizes
	again bool
	// from and model: the protocol the request speaks and the model it
	// names, whose vendor's rule an inline image is counted by
	// (imageTokensOf)
	from  provider.Protocol
	model string
}

// image is what an inline image of src takes, at detail when the request
// named one.
func (b *promptBuilder) image(detail string, src []byte) int {
	return imageTokensOf(b.from, b.model, detail, src)
}

// PromptPiece is a stretch of an item's text as the request sent it: a
// message, a tool's definition, a call and its input, what a tool
// answered. Sealed reasoning is only named, with its size; an image is
// its picture when the request carried it inline (Src).
type PromptPiece struct {
	// Role: system, user, assistant, thinking, call, result, tool, image,
	// sealed; "" for text that is the item itself (an instruction file)
	Role string `json:"role,omitempty"`
	Name string `json:"name,omitempty"` // the tool called or defined
	Text string `json:"text,omitempty"`
	Size int    `json:"size,omitempty"` // a sealed piece's bytes
	// Src: an image's picture as a data: URL, when the request sent it
	// inline as a PNG, JPEG, GIF or WebP; a linked image stays a name
	Src string `json:"src,omitempty"`
	raw []byte // JSON (or a custom tool's text), Text once read out
	img []byte // an image's source as the request sent it, Src once read out
}

func txt(role, s string) PromptPiece { return PromptPiece{Role: role, Text: s} }

func rawPiece(role, name string, raw []byte) PromptPiece {
	return PromptPiece{Role: role, Name: name, raw: raw}
}

// imgPiece is an image, its source (an Anthropic source, an image_url,
// Gemini's inlineData) kept to be read out as its picture.
func imgPiece(src []byte) PromptPiece { return PromptPiece{Role: "image", img: src} }

func sealedPiece(n int) PromptPiece { return PromptPiece{Role: "sealed", Size: n} }

// itemKey is an item's key in its part: its tag and name.
func itemKey(tag, name string) string { return tag + "\x00" + name }

type toolCall struct {
	name  string
	files []string // the files it reads, when it reads files
}

func newPromptBuilder() *promptBuilder {
	return &promptBuilder{parts: map[string]map[itemKeyPair]*PromptItem{}, calls: map[string]toolCall{}}
}

func (b *promptBuilder) add(kind, name, tag string, tokens int, pc PromptPiece) {
	if tokens <= 0 {
		return
	}
	m := b.parts[kind]
	if m == nil {
		m = map[itemKeyPair]*PromptItem{}
		b.parts[kind] = m
	}
	pk := itemKeyPair{tag: tag, name: name}
	it := m[pk]
	if it == nil {
		cn, ct := strings.Clone(name), strings.Clone(tag)
		it = &PromptItem{Name: cn, Tag: ct}
		m[itemKeyPair{tag: ct, name: cn}] = it
	}
	it.N++
	it.Tokens += tokens
	if !b.again {
		n := pc.size()
		b.sent.all += n
		switch {
		case tag == "image":
			b.sent.images += n
		case kind == PartSystem || kind == PartSkills || kind == PartMemory:
			b.sent.system += n
		case kind == PartTools:
			b.sent.tools += n
		}
	}
	if b.keep {
		k := kind + "\x00" + itemKey(tag, name)
		b.pieces[k] = append(b.pieces[k], pc)
	}
}

// chat adds to the conversation's current turn.
func (b *promptBuilder) chat(tokens int, pc PromptPiece) {
	if b.turn == 0 {
		b.turn = 1
	}
	b.add(PartChat, strconv.Itoa(b.turn), "turn", tokens, pc)
}

func (b *promptBuilder) newTurn() { b.turn++ }

func (b *promptBuilder) prompt() *Prompt {
	p := &Prompt{Held: b.held, Turns: b.turn, Parts: []PromptPart{}, sent: b.sent}
	for _, kind := range partOrder {
		m := b.parts[kind]
		if len(m) == 0 {
			continue
		}
		part := PromptPart{Kind: kind}
		items := make([]PromptItem, 0, len(m))
		for _, it := range m {
			part.Tokens += it.Tokens
			c := *it
			if c.Tag != "mcp" && c.Tag != "namespace" && c.Tag != "result" {
				c.N = 0 // a count only where it says something
			}
			if c.N == 1 {
				c.N = 0
			}
			items = append(items, c)
		}
		if kind == PartChat {
			slices.SortFunc(items, func(a, b PromptItem) int {
				x, _ := strconv.Atoi(a.Name)
				y, _ := strconv.Atoi(b.Name)
				return x - y
			})
			// the turns keep the latest ones, oldest first
			if len(items) > promptItems {
				rest := PromptItem{Name: "earlier", Tag: "turns", N: len(items) - promptItems + 1}
				for _, it := range items[:len(items)-promptItems+1] {
					rest.Tokens += it.Tokens
				}
				items = append([]PromptItem{rest}, items[len(items)-promptItems+1:]...)
			}
		} else {
			slices.SortFunc(items, func(a, b PromptItem) int {
				if a.Tokens != b.Tokens {
					return b.Tokens - a.Tokens
				}
				return strings.Compare(a.Name, b.Name)
			})
			if len(items) > promptItems {
				rest := PromptItem{Name: "other", Tag: "more", N: len(items) - promptItems + 1}
				for _, it := range items[promptItems-1:] {
					rest.Tokens += it.Tokens
				}
				items = append(items[:promptItems-1:promptItems-1], rest)
			}
		}
		part.Items = items
		p.Tokens += part.Tokens
		p.Parts = append(p.Parts, part)
	}
	p.est = p.Tokens
	return p
}

// skillsApart reads a prompt kept when the skills were memory: they are
// their own part, before it.
func (p *Prompt) skillsApart() {
	if p == nil {
		return
	}
	for i, x := range p.Parts {
		if x.Kind != PartMemory {
			continue
		}
		skills := PromptPart{Kind: PartSkills}
		kept := x.Items[:0:0]
		for _, it := range x.Items {
			if it.Tag == "skills" {
				skills.Tokens += it.Tokens
				skills.Items = append(skills.Items, it)
			} else {
				kept = append(kept, it)
			}
		}
		if skills.Tokens == 0 {
			return
		}
		x.Tokens -= skills.Tokens
		x.Items = kept
		parts := append(append(p.Parts[:i:i], skills), x)
		if x.Tokens <= 0 {
			parts = parts[:i+1]
		}
		p.Parts = append(parts, p.Parts[i+1:]...)
		return
	}
}

// promptOf reads what a request's prompt holds; nil when the body isn't
// one it can read.
func promptOf(from provider.Protocol, body []byte) (p *Prompt) {
	defer func() {
		if recover() != nil {
			p = nil
		}
	}()
	b := newPromptBuilder()
	var ok bool
	switch from {
	case provider.Anthropic:
		ok = b.anthropic(body)
	case provider.Responses:
		ok = b.responses(body)
	case provider.Chat:
		ok = b.chatCompletions(body)
	case provider.Gemini:
		ok = b.gemini(body)
	}
	if !ok {
		return nil
	}
	return b.prompt()
}

// calibrate scales the parts to the prompt the vendor counted, and notes
// the window of the model that answered.
func (p *Prompt) calibrate(counted, window int) {
	if p == nil {
		return
	}
	if window > 0 {
		p.Window = window
	}
	if counted <= 0 || p.Counted {
		return
	}
	if p.addedUpstream(counted) || p.scale(counted) {
		p.Counted = true
	}
}

// A count at least upstreamRatio times the estimate, and upstreamMin
// tokens over it, is more than the agent sent: the rest was added on the
// way (PartUpstream). The estimate is chars/4 (tokensOf); real tokenizers
// count the same text at 0.74x to 1.28x of it (o200k, Gemma 3, DeepSeek
// V3, Qwen3 and the legacy Claude tokenizer over eleven agents' requests
// in testdata, and Chinese prose), and Claude's newer tokenizer
// counts up to 1.35x what the one before did: 1.73x at most. 2x is past
// that, and the 1024 tokens past a vendor's own few hundred per request
// (Anthropic's tool-use system prompt is 346), so a small request with
// tools isn't one. supermc5657 on Discord: Pi's 1.5K prompt through the
// agy-cli plugin was counted 11.3K, and spread over Pi's parts its
// 651-token prompt showed as 5K.
const (
	upstreamRatio = 2.0
	upstreamMin   = 1024
)

// addedUpstream keeps the parts at their size and puts what counted has
// over them in a part of its own, when that is more than the estimate
// can be off by (upstreamRatio); false, and p as it was, when it isn't,
// or when p names a previous response the vendor holds (Held: the rest
// is those turns), or already has the part (anchored brought it along:
// the counted prompt is scaled as a whole).
func (p *Prompt) addedUpstream(counted int) bool {
	if p.Held || p.Tokens <= 0 || p.Upstream() > 0 {
		return false
	}
	if float64(counted) < upstreamRatio*float64(p.Tokens) || counted-p.Tokens < upstreamMin {
		return false
	}
	p.Parts = append(p.Parts, PromptPart{Kind: PartUpstream, Tokens: counted - p.Tokens})
	p.Tokens = counted
	return true
}

// Upstream is the tokens added on the request's way (PartUpstream).
func (p *Prompt) Upstream() int {
	if p == nil {
		return 0
	}
	for _, x := range p.Parts {
		if x.Kind == PartUpstream {
			return x.Tokens
		}
	}
	return 0
}

// Sent is the prompt less what was added on its way: the agent's request,
// as the parts' sizes have it. The card's text scales its items to it.
func (p *Prompt) Sent() int {
	if p == nil {
		return 0
	}
	return p.Tokens - p.Upstream()
}

// scale scales the parts to counted tokens, the largest taking what rounding
// leaves so they add up; false when there is no estimate to scale.
func (p *Prompt) scale(counted int) bool {
	est := p.Tokens
	if est <= 0 {
		return false
	}
	scale := float64(counted) / float64(est)
	sum := 0
	for i := range p.Parts {
		part := &p.Parts[i]
		part.Tokens = int(float64(part.Tokens)*scale + 0.5)
		for j := range part.Items {
			part.Items[j].Tokens = int(float64(part.Items[j].Tokens)*scale + 0.5)
		}
		sum += part.Tokens
	}
	// what rounding left goes to the largest part, so they add up
	if n := len(p.Parts); n > 0 && sum != counted {
		big := 0
		for i := range p.Parts {
			if p.Parts[i].Tokens > p.Parts[big].Tokens {
				big = i
			}
		}
		p.Parts[big].Tokens += counted - sum
	}
	p.Tokens = counted
	return true
}

// --- text: instruction files, reminders, harness messages ---

var (
	// Claude Code: "Contents of /path/CLAUDE.md (project instructions, …):"
	contentsOf = lazyre.New(`(?m)^Contents of (\S.*?) \(([^()\n]*(?:\([^()\n]*\)[^()\n]*)*)\):[ \t]*$`)
	// OpenCode: "Instructions from: /path/AGENTS.md"
	instructionsFrom = lazyre.New(`(?m)^Instructions from: (\S.*?)[ \t]*$`)
	// Codex: "# AGENTS.md instructions for /path"
	agentsFor = lazyre.New(`^# (\S+\.md) instructions for (\S.*?)[ \t]*\n`)
	// Pi: "## /path/AGENTS.md" under its "# Project Context" header
	piFile  = lazyre.New(`(?m)^## (\S.*?[/\\](?:AGENTS|CLAUDE)\.(?:md|MD))[ \t]*$`)
	leadTag = lazyre.New(`^\s*<([a-zA-Z_][\w -]{0,40})>`)
)

// memoryTag says whose an instruction file is from how the agent
// describes it, or its path.
func memoryTag(path, desc string) string {
	d := strings.ToLower(desc)
	switch {
	case strings.Contains(d, "user's") || strings.Contains(d, "global"):
		return "user"
	case strings.Contains(d, "local"):
		return "local"
	case strings.Contains(d, "auto-memory") || strings.Contains(d, "memory"):
		return "memory"
	case d != "":
		return "project"
	}
	if strings.Contains(path, "/.claude/") || strings.Contains(path, "/.codex/") || strings.Contains(path, "/.config/") ||
		strings.Contains(path, "/.pi/") {
		return "user"
	}
	return "project"
}

// splitMemory takes the instruction files out of a text: each is added as
// memory, and what is left is returned.
func (b *promptBuilder) splitMemory(text string) string {
	type section struct {
		at, body    int
		path, desc  string
		openCodeish bool
		pi          bool
	}
	var ss []section
	// a pattern that opens at a line's start is tried at every byte: most
	// texts don't have its words at all, which is told at once
	if strings.Contains(text, "Contents of ") {
		for _, m := range contentsOf.FindAllStringSubmatchIndex(text, -1) {
			ss = append(ss, section{at: m[0], body: m[1], path: text[m[2]:m[3]], desc: text[m[4]:m[5]]})
		}
	}
	if strings.Contains(text, "Instructions from: ") {
		for _, m := range instructionsFrom.FindAllStringSubmatchIndex(text, -1) {
			ss = append(ss, section{at: m[0], body: m[1], path: text[m[2]:m[3]], openCodeish: true})
		}
	}
	if strings.Contains(text, piContext) {
		for _, m := range piFile.FindAllStringSubmatchIndex(text, -1) {
			ss = append(ss, section{at: m[0], body: m[1], path: text[m[2]:m[3]], pi: true})
		}
	}
	if len(ss) == 0 {
		return text
	}
	slices.SortFunc(ss, func(a, b section) int { return a.at - b.at })
	var rest strings.Builder
	rest.WriteString(text[:ss[0].at])
	for i, s := range ss {
		end := len(text)
		if i+1 < len(ss) {
			end = ss[i+1].at
		}
		chunk := text[s.at:end]
		// a reminder's closing tag and what follows it aren't the file's
		if j := strings.Index(chunk, "</system-reminder>"); j >= 0 {
			rest.WriteString(chunk[j:])
			chunk = chunk[:j]
		}
		// Pi's skills and closing lines after its last file aren't the file's
		if s.pi {
			if j := piFileEnd(chunk); j < len(chunk) {
				rest.WriteString("\n" + strings.TrimLeft(chunk[j:], "\n"))
				chunk = chunk[:j]
			}
		}
		b.add(PartMemory, s.path, memoryTag(s.path, s.desc), tokensOf(chunk), txt("", chunk))
	}
	return rest.String()
}

// piContext heads the instruction files Pi puts in its system prompt,
// each under "## <path>", before its skills and its closing date and
// working directory lines.
const piContext = "# Project Context\n\nProject-specific instructions and guidelines:\n\n"

// piFileEnd is where a Pi instruction file's text ends: at Pi's skills,
// or its closing lines.
func piFileEnd(chunk string) int {
	end := len(chunk)
	if j := strings.Index(chunk, skillsBlockLead); j >= 0 {
		end = j
	}
	if m := skillsBlock.FindStringIndex(chunk); m != nil && m[0] < end {
		end = m[0]
	}
	if j := strings.Index(chunk, "\nCurrent date: "); j >= 0 && j < end {
		end = j
	}
	return end
}

// skillsList heads the skills Claude Code lists, in its own prompt or a
// reminder; the list runs to the next blank line.
const skillsList = "The following skills are available for use with the Skill tool:"

// skillsBlock holds the skills of Pi and other agents on the Agent Skills
// standard (agentskills.io): <skill> entries in an <available_skills>
// block, after a paragraph on how to load them.
const (
	skillsBlockEnd = "</available_skills>"
	// Pi's paragraph before the block
	skillsBlockLead = "The following skills provide specialized instructions"
)

// skillsBlock opens the block, on a line of its own, so prose naming the
// tag isn't taken for one.
var skillsBlock = lazyre.New(`(?m)^[ \t]*<available_skills>[ \t]*$`)

// splitSkills takes the lists of skills out of a text, as skills, and
// returns what is left.
func (b *promptBuilder) splitSkills(text, role string) string {
	return b.splitSkillsBlock(b.splitSkillsList(text, role), role)
}

// splitSkillsBlock takes the <available_skills> blocks, each with the
// paragraph leading it, out of a text. One after the other, not each in a
// call of its own: a caller's text may hold as many as fit in a request.
func (b *promptBuilder) splitSkillsBlock(text, role string) string {
	var rest strings.Builder
	for strings.Contains(text, "<available_skills>") {
		m := skillsBlock.FindStringIndex(text)
		if m == nil {
			break
		}
		at := m[0]
		n := strings.Index(text[at:], skillsBlockEnd)
		if n < 0 {
			break
		}
		end := at + n + len(skillsBlockEnd)
		// the paragraph before the block, when it is about the skills
		before := strings.TrimRight(text[:at], "\n")
		lead := 0
		if p := strings.LastIndex(before, "\n\n"); p >= 0 {
			lead = p + 2
		}
		if strings.HasPrefix(before[lead:], skillsBlockLead) {
			at = lead
		}
		b.add(PartSkills, "skills", "skills", tokensOf(text[at:end]), txt(role, text[at:end]))
		head := strings.TrimRight(text[:at], "\n")
		text = strings.TrimLeft(text[end:], "\n")
		if head != "" {
			rest.WriteString(head)
			if text == "" {
				break
			}
			rest.WriteString("\n\n")
		}
	}
	if rest.Len() == 0 {
		return text
	}
	rest.WriteString(text)
	return rest.String()
}

// splitSkillsList takes Claude Code's list of skills out of a text.
func (b *promptBuilder) splitSkillsList(text, role string) string {
	at := strings.Index(text, skillsList)
	if at < 0 {
		return text
	}
	body := text[at+len(skillsList):]
	items := strings.TrimLeft(body, "\n")
	end := len(text)
	if j := strings.Index(items, "\n\n"); j >= 0 {
		end -= len(items) - j
	}
	list := text[at:end]
	b.add(PartSkills, "skills", "skills", tokensOf(list), txt(role, list))
	return text[:at] + strings.TrimLeft(text[end:], "\n")
}

// harnessName names a system or developer text by its leading tag, or
// what it is.
func harnessName(text, fallback string) string {
	if m := leadTag.FindStringSubmatch(text); m != nil {
		return strings.TrimSpace(m[1])
	}
	if strings.HasPrefix(text, "# Environment") {
		return "environment"
	}
	return fallback
}

// systemText adds the agent's own prompt, with the instruction files in
// it taken out as memory.
func (b *promptBuilder) systemText(text, name string) {
	rest := b.splitSkills(b.splitMemory(text), "system")
	if strings.HasPrefix(strings.TrimSpace(rest), "<skills_instructions>") {
		b.add(PartSkills, "skills", "skills", tokensOf(rest), txt("system", rest))
		return
	}
	if strings.TrimSpace(rest) == "" {
		return
	}
	b.add(PartSystem, harnessName(rest, name), "", tokensOf(rest), txt("system", rest))
}

// userText adds a user's text: an instruction file or reminder the agent
// put in as the user, or what the user said. It says which.
func (b *promptBuilder) userText(text string) (said bool) {
	t := strings.TrimSpace(text)
	switch {
	case strings.HasPrefix(t, "<system-reminder>"):
		rest := b.splitSkills(b.splitMemory(t), "user")
		rest = strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(rest), "<system-reminder>"), "</system-reminder>"))
		if rest != "" {
			b.add(PartMemory, "reminders", "reminder", tokensOf(rest), txt("user", rest))
		}
		return false
	case agentsFor.MatchString(t):
		m := agentsFor.FindStringSubmatch(t)
		path := strings.TrimRight(m[2], "/") + "/" + m[1]
		b.add(PartMemory, path, "project", tokensOf(t), txt("user", t))
		return false
	case strings.HasPrefix(t, "<environment_context>") || strings.HasPrefix(t, "<user_instructions>") ||
		strings.HasPrefix(t, "<turn_aborted>") || strings.HasPrefix(t, "<user_shell_command>"):
		b.add(PartSystem, harnessName(t, "context"), "", tokensOf(t), txt("user", t))
		return false
	}
	b.chat(tokensOf(text), txt("user", text))
	return true
}

// --- tool calls and what they read ---

var (
	// the tools that read a file, and where they take its path
	readTools = map[string]bool{"Read": true, "read": true, "read_file": true, "ReadFile": true, "view": true,
		"View": true, "NotebookRead": true, "readFile": true, "open_file": true, "cat": true}
	pathKeys  = []string{"file_path", "path", "filePath", "target_file", "notebook_path", "file", "filename", "uri"}
	cmdOfExec = lazyre.New(`\bcmd\s*:\s*"((?:[^"\\]|\\.)*)"`)
	toolOfJS  = lazyre.New(`\btools\.(\w+)\s*\(`)
	readCmds  = map[string]bool{"cat": true, "head": true, "tail": true, "nl": true, "bat": true, "less": true, "more": true}
)

// filesOfCommand is the files a shell command reads, when all it does is
// read files: cat, head, tail, nl, bat, sed -n.
func filesOfCommand(cmd string) []string {
	cmd = strings.TrimSpace(cmd)
	// bash -lc "…", as Codex sends its shell tool's
	for _, pre := range []string{"bash -lc ", "bash -c ", "sh -c ", "zsh -lc "} {
		if strings.HasPrefix(cmd, pre) {
			cmd = strings.Trim(strings.TrimSpace(cmd[len(pre):]), `"'`)
		}
	}
	if strings.ContainsAny(cmd, "|;&><`$") {
		// a pipeline or more than one command: not a plain read; but
		// "cd dir && cat x" still is
		if i := strings.Index(cmd, "&&"); i >= 0 && strings.HasPrefix(cmd, "cd ") && !strings.ContainsAny(cmd[i+2:], "|;&><`$") {
			cmd = strings.TrimSpace(cmd[i+2:])
		} else {
			return nil
		}
	}
	f := strings.Fields(cmd)
	if len(f) < 2 {
		return nil
	}
	sed := f[0] == "sed" && slices.Contains(f, "-n")
	if !readCmds[f[0]] && !sed {
		return nil
	}
	var files []string
	for i := 1; i < len(f); i++ {
		a := strings.Trim(f[i], `"'`)
		if strings.HasPrefix(a, "-") {
			if (a == "-n" || a == "-c") && !sed && i+1 < len(f) {
				i++ // head -n 40
			}
			continue
		}
		if sed && strings.HasSuffix(a, "p") && strings.ContainsAny(a, "0123456789,") && !strings.Contains(a, "/") && !strings.Contains(a, ".") {
			continue // sed -n 1,80p
		}
		if _, err := strconv.Atoi(a); err == nil {
			continue
		}
		// a copy: a call is kept past its request (promptSoFar), and a
		// piece of the command would keep all of its text
		files = append(files, strings.Clone(a))
	}
	return files
}

// callOf reads what a tool call does from its name and input: the files
// it reads, and the name its results go by.
func callOf(name string, input []byte) toolCall {
	c := toolCall{name: name}
	trimmed := trimJSON(input)
	if len(trimmed) > 0 && trimmed[0] == '{' && (inHeldBody(trimmed) || jsonValid(trimmed)) {
		read := readTools[name]
		var pathVals [8][]byte
		var cmdRaw, cmdShortRaw []byte
		eachMember(trimmed, func(k, v []byte) bool {
			if read {
				for i, pk := range pathKeys {
					if keyIs(k, pk) {
						pathVals[i] = v
						return true
					}
				}
			}
			switch {
			case keyIs(k, "command"):
				cmdRaw = v
			case keyIs(k, "cmd"):
				cmdShortRaw = v
			}
			return true
		})
		if read {
			for _, v := range pathVals {
				if len(v) > 2 && v[0] == '"' {
					if s, ok := unquoteJSON(v); ok && s != "" {
						c.files = []string{s}
						return c
					}
				}
			}
		}
		var cmd string
		if len(cmdRaw) > 2 && cmdRaw[0] == '"' {
			cmd, _ = unquoteJSON(cmdRaw)
		}
		if cmd == "" && len(cmdShortRaw) > 2 && cmdShortRaw[0] == '"' {
			cmd, _ = unquoteJSON(cmdShortRaw)
		}
		if cmd == "" && len(cmdRaw) > 0 && cmdRaw[0] == '[' {
			var argv []string
			if decodeJSONView(cmdRaw, &argv) == nil {
				cmd = strings.Join(argv, " ")
			}
		}
		if cmd != "" {
			c.files = filesOfCommand(cmd)
		}
		return c
	}
	var args map[string]json.RawMessage
	_ = decodeJSONView(input, &args)
	if args == nil {
		// Codex's exec takes JavaScript: text(await tools.exec_command({cmd:"cat x"}))
		s := string(input)
		if m := toolOfJS.FindStringSubmatch(s); m != nil {
			c.name = m[1]
		}
		var cmd string
		if m := cmdOfExec.FindStringSubmatch(s); m != nil {
			cmd, _ = strconv.Unquote(`"` + m[1] + `"`)
		}
		if cmd != "" {
			c.files = filesOfCommand(cmd)
		}
	}
	return c
}

// result adds what a tool answered: the files it read, or its output.
func (b *promptBuilder) result(callID string, tokens int, pc PromptPiece) {
	c, ok := b.called(callID)
	if !ok {
		c.name = "tool"
	}
	if pc.Name == "" {
		pc.Name = c.name
	}
	if len(c.files) > 0 {
		each := tokens / len(c.files)
		for i, f := range c.files {
			n := each
			if i == 0 {
				n += tokens - each*len(c.files)
			}
			tag := "read"
			if !readTools[c.name] {
				tag = "shell"
			}
			b.again = i > 0
			b.add(PartFiles, f, tag, n, pc)
		}
		b.again = false
		return
	}
	b.add(PartResults, c.name, "result", tokens, pc)
}

// tool adds a tool definition: an MCP server's tools as one.
func (b *promptBuilder) tool(name string, tokens int, def []byte) {
	pc := rawPiece("tool", name, def)
	if strings.HasPrefix(name, "mcp__") {
		rest := strings.TrimPrefix(name, "mcp__")
		server := rest
		if i := strings.Index(rest, "__"); i > 0 {
			server = rest[:i]
		}
		b.add(PartTools, server, "mcp", tokens, pc)
		return
	}
	b.add(PartTools, name, "", tokens, pc)
}

// --- Anthropic Messages ---

type rawBlock struct {
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	Thinking  string          `json:"thinking"`
	Data      string          `json:"data"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Input     json.RawMessage `json:"input"`
	ToolUseID string          `json:"tool_use_id"`
	Content   json.RawMessage `json:"content"`
	Source    json.RawMessage `json:"source"`
}

// blocksOf reads content that is a string or a list of blocks.
func blocksOf(c json.RawMessage) []rawBlock {
	return blocksOfIn(c, false)
}

// blocksOfIn reads content without reflection. When view is true, plain ASCII
// string fields alias c's bytes and must not outlive the caller's body slice.
func blocksOfIn(c json.RawMessage, view bool) []rawBlock {
	trimmed := trimJSON(c)
	if len(trimmed) == 0 {
		return nil
	}
	readStr := unquoteJSON
	if view {
		readStr = factStringView
	}
	if trimmed[0] == '"' {
		if s, ok := readStr(trimmed); ok {
			return []rawBlock{{Type: "text", Text: s}}
		}
		return nil
	}
	if trimmed[0] != '[' || (!validWithin(trimmed) && !jsonValid(trimmed)) {
		return nil
	}
	bs := make([]rawBlock, 0, 2)
	fallback := false
	eachElement(trimmed, func(el []byte) bool {
		if len(el) == 0 || bytes.Equal(el, []byte("null")) {
			bs = append(bs, rawBlock{})
			return true
		}
		if el[0] != '{' {
			fallback = true
			return false
		}
		var rb rawBlock
		eachMember(el, func(k, v []byte) bool {
			if len(v) == 0 {
				fallback = true
				return false
			}
			switch {
			case keyIs(k, "type"):
				if v[0] == '"' {
					rb.Type, _ = readStr(v)
				} else if v[0] != 'n' {
					fallback = true
					return false
				}
			case keyIs(k, "text"):
				if v[0] == '"' {
					rb.Text, _ = readStr(v)
				} else if v[0] != 'n' {
					fallback = true
					return false
				}
			case keyIs(k, "thinking"):
				if v[0] == '"' {
					rb.Thinking, _ = readStr(v)
				} else if v[0] != 'n' {
					fallback = true
					return false
				}
			case keyIs(k, "data"):
				if v[0] == '"' {
					rb.Data, _ = readStr(v)
				} else if v[0] != 'n' {
					fallback = true
					return false
				}
			case keyIs(k, "id"):
				if v[0] == '"' {
					rb.ID, _ = readStr(v)
				} else if v[0] != 'n' {
					fallback = true
					return false
				}
			case keyIs(k, "name"):
				if v[0] == '"' {
					rb.Name, _ = readStr(v)
				} else if v[0] != 'n' {
					fallback = true
					return false
				}
			case keyIs(k, "input"):
				rb.Input = v
			case keyIs(k, "tool_use_id"):
				if v[0] == '"' {
					rb.ToolUseID, _ = readStr(v)
				} else if v[0] != 'n' {
					fallback = true
					return false
				}
			case keyIs(k, "content"):
				rb.Content = v
			case keyIs(k, "source"):
				rb.Source = v
			case isFoldOnlyKey(k, "type"), isFoldOnlyKey(k, "text"),
				isFoldOnlyKey(k, "thinking"), isFoldOnlyKey(k, "data"),
				isFoldOnlyKey(k, "id"), isFoldOnlyKey(k, "name"),
				isFoldOnlyKey(k, "input"), isFoldOnlyKey(k, "tool_use_id"),
				isFoldOnlyKey(k, "content"), isFoldOnlyKey(k, "source"):
				fallback = true
				return false
			}
			return true
		})
		if fallback {
			return false
		}
		bs = append(bs, rb)
		return true
	})
	if fallback {
		var slow []rawBlock
		_ = decodeJSONView(c, &slow)
		return slow
	}
	return bs
}

func (b *promptBuilder) anthropic(body []byte) bool {
	var req struct {
		System   json.RawMessage   `json:"system"`
		Messages json.RawMessage   `json:"messages"`
		Tools    []json.RawMessage `json:"tools"`
		Model    string            `json:"model"`
	}
	if decodeJSONView(body, &req) != nil {
		return false
	}
	list, ok := promptList(req.Messages)
	if !ok {
		return false
	}
	b.from, b.model = provider.Anthropic, req.Model
	return b.inOrder(func() { b.anthropicHead(req.System, req.Tools) },
		list, b.anthropicMessages)
}

// anthropicHead reads what goes before the messages.
func (b *promptBuilder) anthropicHead(system json.RawMessage, tools []json.RawMessage) {
	view := !b.keep
	for _, s := range blocksOfIn(system, view) {
		if strings.HasPrefix(s.Text, "x-anthropic-billing-header") {
			b.add(PartSystem, "billing", "", tokensOf(s.Text), txt("system", s.Text))
			continue
		}
		b.systemText(s.Text, "prompt")
	}
	for _, t := range tools {
		var name string
		if len(t) > 0 && t[0] == '{' {
			if nv, ok := memberOf(t, "name"); ok && len(nv) > 2 && nv[0] == '"' {
				if view {
					name, _ = factStringView(nv)
				} else {
					name, _ = unquoteJSON(nv)
				}
			}
		}
		b.tool(name, rawTokens(t), t)
	}
}

// anthropicMessages reads messages, one after another.
func (b *promptBuilder) anthropicMessages(els [][]byte) bool {
	type message struct {
		Role    string          `json:"role"`
		Content json.RawMessage `json:"content"`
	}
	return eachDecoded(els, shareRaw, func(m *message) { *m = message{} }, func(m *message) bool {
		b.anthropicMessage(m.Role, m.Content)
		return true
	}) == nil
}

func (b *promptBuilder) anthropicMessage(role string, content json.RawMessage) {
	view := !b.keep
	if view && role == "assistant" && b.anthropicAssistantFast(role, content) {
		return
	}
	if view && role == "user" && b.anthropicUserResultsFast(content) {
		return
	}
	bs := blocksOfIn(content, view)
	switch role {
	case "system", "developer":
		for _, x := range bs {
			b.systemText(x.Text, "harness")
		}
		return
	case "user":
		// a message that answers tool calls goes on with the turn;
		// one where the user says something begins one
		results := slices.ContainsFunc(bs, func(x rawBlock) bool { return x.Type == "tool_result" })
		if !results && slices.ContainsFunc(bs, func(x rawBlock) bool { return x.Type == "text" && userSays(x.Text) }) {
			b.newTurn()
		}
	}
	for _, x := range bs {
		b.anthropicBlock(role, x)
	}
}

func (b *promptBuilder) anthropicToolResultCounts(content json.RawMessage) (tokens, textBytes, textCount int, ok bool) {
	trimmed := trimJSON(content)
	if len(trimmed) == 0 {
		return 0, 0, 0, true
	}
	if trimmed[0] == '"' {
		tk, bl, tok := tokensAndLenJSONString(trimmed)
		if !tok {
			return 0, 0, 0, false
		}
		return tk, bl, 1, true
	}
	if trimmed[0] != '[' || (!validWithin(trimmed) && !jsonValid(trimmed)) {
		return 0, 0, 0, false
	}
	// Check for any image/document/fold-only block before emitting side effects.
	ok = true
	eachElement(trimmed, func(el []byte) bool {
		if len(el) == 0 || bytes.Equal(el, []byte("null")) {
			textCount++
			return true
		}
		if el[0] != '{' {
			ok = false
			return false
		}
		var typ, textRaw []byte
		eachMember(el, func(k, v []byte) bool {
			switch {
			case keyIs(k, "type"):
				if len(v) > 0 && v[0] == '"' {
					if s, sok := stringBytes(v); sok {
						typ = s
					} else {
						ok = false
						return false
					}
				}
			case keyIs(k, "text"):
				if len(v) > 0 && v[0] == '"' {
					textRaw = v
				} else if !bytes.Equal(v, []byte("null")) {
					ok = false
					return false
				}
			case isFoldOnlyKey(k, "type"), isFoldOnlyKey(k, "text"), isFoldOnlyKey(k, "source"):
				ok = false
				return false
			}
			return true
		})
		if !ok || string(typ) == "image" || string(typ) == "document" {
			ok = false
			return false
		}
		if len(textRaw) > 0 {
			tk, bl, tok := tokensAndLenJSONString(textRaw)
			if !tok {
				ok = false
				return false
			}
			tokens += tk
			textBytes += bl
		}
		textCount++
		return true
	})
	return tokens, textBytes, textCount, ok
}

func (b *promptBuilder) anthropicAssistantFast(role string, content json.RawMessage) bool {
	trimmed := trimJSON(content)
	if len(trimmed) == 0 {
		return true
	}
	if trimmed[0] == '"' {
		tk, bl, ok := tokensAndLenJSONString(trimmed)
		if !ok {
			return false
		}
		b.chat(tk, PromptPiece{Role: role, Size: bl})
		return true
	}
	if trimmed[0] != '[' || (!validWithin(trimmed) && !jsonValid(trimmed)) {
		return false
	}
	// Fast validation + emit: abort only before mutating by checking shape only when needed.
	type fastItem struct {
		typ      string
		raw      []byte
		id, name string
		input    json.RawMessage
		source   json.RawMessage
		tk, size int
	}
	var stack [8]fastItem
	items := stack[:0]
	ok := true
	eachElement(trimmed, func(el []byte) bool {
		if len(el) == 0 || bytes.Equal(el, []byte("null")) {
			items = append(items, fastItem{})
			return true
		}
		if el[0] != '{' {
			ok = false
			return false
		}
		var typ, textRaw, thinkRaw, dataRaw, idRaw, nameRaw, inputRaw, sourceRaw []byte
		eachMember(el, func(k, v []byte) bool {
			switch {
			case keyIs(k, "type"):
				if len(v) > 0 && v[0] == '"' {
					if s, sok := stringBytes(v); sok {
						typ = s
					} else {
						ok = false
						return false
					}
				}
			case keyIs(k, "text"):
				textRaw = v
			case keyIs(k, "thinking"):
				thinkRaw = v
			case keyIs(k, "data"):
				dataRaw = v
			case keyIs(k, "id"):
				idRaw = v
			case keyIs(k, "name"):
				nameRaw = v
			case keyIs(k, "input"):
				inputRaw = v
			case keyIs(k, "source"):
				sourceRaw = v
			case isFoldOnlyKey(k, "type"), isFoldOnlyKey(k, "text"),
				isFoldOnlyKey(k, "thinking"), isFoldOnlyKey(k, "data"),
				isFoldOnlyKey(k, "id"), isFoldOnlyKey(k, "name"),
				isFoldOnlyKey(k, "input"), isFoldOnlyKey(k, "tool_use_id"),
				isFoldOnlyKey(k, "content"), isFoldOnlyKey(k, "source"):
				ok = false
				return false
			}
			return true
		})
		if !ok {
			return false
		}
		switch string(typ) {
		case "text", "":
			var tk, bl int
			if len(textRaw) > 0 && !bytes.Equal(textRaw, []byte("null")) {
				if tk, bl, ok = tokensAndLenJSONString(textRaw); !ok {
					return false
				}
			}
			items = append(items, fastItem{typ: "text", tk: tk, size: bl})
		case "thinking":
			var tk, bl int
			if len(thinkRaw) > 0 && !bytes.Equal(thinkRaw, []byte("null")) {
				if tk, bl, ok = tokensAndLenJSONString(thinkRaw); !ok {
					return false
				}
			}
			items = append(items, fastItem{typ: "thinking", tk: tk, size: bl})
		case "redacted_thinking":
			var tk, bl int
			if len(dataRaw) > 0 && !bytes.Equal(dataRaw, []byte("null")) {
				if tk, bl, ok = tokensAndLenJSONString(dataRaw); !ok {
					return false
				}
			}
			items = append(items, fastItem{typ: "redacted_thinking", tk: tk, size: bl})
		case "tool_use", "server_tool_use":
			var id, name string
			if len(idRaw) > 0 && !bytes.Equal(idRaw, []byte("null")) {
				if id, ok = factStringView(idRaw); !ok {
					return false
				}
			}
			if len(nameRaw) > 0 && !bytes.Equal(nameRaw, []byte("null")) {
				if name, ok = factStringView(nameRaw); !ok {
					return false
				}
			}
			items = append(items, fastItem{typ: "tool_use", id: id, name: name, input: inputRaw})
		case "image", "document":
			items = append(items, fastItem{typ: string(typ), source: sourceRaw})
		default:
			if string(typ) == "tool_result" || string(typ) == "web_search_tool_result" || string(typ) == "web_fetch_tool_result" {
				ok = false
				return false
			}
			var tk, bl int
			if len(textRaw) > 0 && !bytes.Equal(textRaw, []byte("null")) {
				if tk, bl, ok = tokensAndLenJSONString(textRaw); !ok {
					return false
				}
			}
			items = append(items, fastItem{typ: "text", tk: tk, size: bl})
		}
		return true
	})
	if !ok {
		return false
	}
	for _, it := range items {
		switch it.typ {
		case "text", "":
			b.chat(it.tk, PromptPiece{Role: role, Size: it.size})
		case "thinking":
			b.chat(it.tk, PromptPiece{Role: "thinking", Size: it.size})
		case "redacted_thinking":
			b.chat(it.tk/4, sealedPiece(it.size))
		case "tool_use":
			b.calls[it.id] = callOf(it.name, it.input)
			b.chat(tokensOf(it.name)+rawTokens(it.input), rawPiece("call", it.name, it.input))
		case "image", "document":
			if it.typ == "document" && len(it.source) > 0 && !bytes.Contains(it.source, []byte(`"base64"`)) {
				b.add(PartFiles, "document", "image", rawTokens(it.source), rawPiece("", "", it.source))
				continue
			}
			b.add(PartFiles, it.typ, "image", b.sourceTokens(it.typ, it.source), imgPiece(it.source))
		}
	}
	return true
}

func (b *promptBuilder) anthropicUserResultsFast(content json.RawMessage) bool {
	trimmed := trimJSON(content)
	if len(trimmed) == 0 || trimmed[0] != '[' || (!validWithin(trimmed) && !jsonValid(trimmed)) {
		return false
	}
	type resItem struct {
		toolUseID string
		content   json.RawMessage
		tk        int
		size      int
	}
	var stack [8]resItem
	items := stack[:0]
	ok := true
	hasResult := false
	eachElement(trimmed, func(el []byte) bool {
		if len(el) == 0 || el[0] != '{' {
			ok = false
			return false
		}
		var typ, idRaw, contentRaw []byte
		eachMember(el, func(k, v []byte) bool {
			switch {
			case keyIs(k, "type"):
				if len(v) > 0 && v[0] == '"' {
					if s, sok := stringBytes(v); sok {
						typ = s
					} else {
						ok = false
						return false
					}
				}
			case keyIs(k, "tool_use_id"):
				idRaw = v
			case keyIs(k, "content"):
				contentRaw = v
			case isFoldOnlyKey(k, "type"), isFoldOnlyKey(k, "tool_use_id"), isFoldOnlyKey(k, "content"):
				ok = false
				return false
			}
			return true
		})
		if !ok || string(typ) != "tool_result" {
			ok = false
			return false
		}
		hasResult = true
		var id string
		if len(idRaw) > 0 && !bytes.Equal(idRaw, []byte("null")) {
			if id, ok = factStringView(idRaw); !ok {
				return false
			}
		}
		if len(contentRaw) > 0 && contentRaw[0] != '"' && contentRaw[0] != '[' {
			items = append(items, resItem{toolUseID: id, content: contentRaw, tk: -1})
			return true
		}
		tk, tb, tc, cok := b.anthropicToolResultCounts(contentRaw)
		if !cok {
			ok = false
			return false
		}
		if tc > 1 {
			tb += tc - 1
		}
		items = append(items, resItem{toolUseID: id, tk: tk, size: tb})
		return true
	})
	if !ok || !hasResult {
		return false
	}
	for _, it := range items {
		if it.tk < 0 {
			b.result(it.toolUseID, rawTokens(it.content), rawPiece("result", "", it.content))
		} else {
			b.result(it.toolUseID, it.tk, PromptPiece{Role: "result", Size: it.size})
		}
	}
	return true
}

// userSays tells what the user said from what the agent put in for them.
func userSays(text string) bool { return userWords(text) != "" }

var (
	// reminders are what agents add to a user's message for the model
	// alone: Claude Code's <system-reminder>, ZCode's with a source=.
	reminders = lazyre.New(`(?s)<system-reminder(?:\s[^>]*)?>.*?</system-reminder>`)
	// notifications are Droid's: it adds one after the user's words for
	// each skill they called up with /<name>, the skill's whole text in it
	notifications = lazyre.New(`(?s)<system-notification>.*?</system-notification>`)
	// skillLead is a skill's whole text an agent puts before the user's
	// words when they call it up: OpenCode's <skill_content name="…">
	// (a text of its own, before theirs), Pi's /skill:name block (the
	// words typed after the name follow it) and Codex's $skill one (a
	// message of its own)
	skillLead = lazyre.New(`(?s)^(?:<skill_content name="[^"\n]*">\n.*?\n</skill_content>|<skill name="[^"\n]*" location="[^"\n]*">\n.*?\n</skill>|<skill>\n<name>[^\n]*</name>\n.*?\n</skill>)`)
	// myRequest heads what the user typed in the Codex app, after the
	// context it puts first (# Context from my IDE setup:, <in-app-browser-context>…).
	myRequest = lazyre.New(`(?m)^## My request(?: for Codex)?:[ \t]*\n?`)
	// injected are how a text the agent put in as the user begins, beside
	// agentsFor and the reminders: Codex's and the Codex app's context,
	// Reasonix's snapshot of the workspace, Claude Code's and ZCode's
	// notices, plugin metadata, agent lists and todo nudges.
	injected = []string{
		"<system-reminder", "<environment_context>", "<user_instructions>", "<turn_aborted>",
		"<user_shell_command>", "<subagent_notification>", "<in-app-browser-context",
		"<external_codex_apps_open_page>", "<session-context",
		"<task-notification>", "<subagent-notification>", "<plugin_reference>",
		"Available agent types for the Agent tool:", "Available agent types and the tools they have access to:",
		"New agent types are now available for the Agent tool:",
		"The TodoWrite tool hasn't been used recently.", "The task tools haven't been used recently.",
		"Conversation rewind applied.", "Workspace rewind applied.",
		// the tool list changed: Claude Code's deferred tools and MCP
		// servers' instructions, told after a result
		"The following deferred tools are", "# MCP Server Instructions", "The following MCP servers",
		// a skill's text Claude Code puts in after a Skill call or a
		// /<skill> typed, and Codex's other notice
		"Base directory for this skill: ", "<agent_message_board_notification",
	}
)

// userWords is what the user said in a text of theirs: "" for a text the
// agent put in (an instruction file, a reminder, a notice, a skill's
// text, Dim's runtime state), else the text without the reminders,
// notifications and leading skill texts in it, and after the Codex app's
// context. Routing
// (turnIn, userText, firstWords) and the prompt's turns go by it alike.
func userWords(text string) string {
	// each pattern is looked for only where its words are: run over every
	// user text of a long conversation on each request, the line-anchored
	// myRequest alone took a seventh of a Codex request's CPU (#3394)
	t := text
	if strings.Contains(t, "<system-reminder") {
		t = reminders.ReplaceAllString(t, "")
	}
	if strings.Contains(t, "<system-notification>") {
		t = notifications.ReplaceAllString(t, "")
	}
	t = strings.TrimSpace(t)
	for strings.HasPrefix(t, "<skill") {
		m := skillLead.FindStringIndex(t)
		if m == nil {
			break
		}
		t = strings.TrimSpace(t[m[1]:])
	}
	if strings.Contains(t, "## My request") {
		if at := myRequest.FindAllStringIndex(t, -1); len(at) > 0 {
			t = strings.TrimSpace(t[at[len(at)-1][1]:])
		}
	}
	if t == "" || dimRuntime(t) || agentsFor.MatchString(t) {
		return ""
	}
	for _, lead := range injected {
		if strings.HasPrefix(t, lead) {
			return ""
		}
	}
	return t
}

// saysAnything is whether userSaid has anything, without joining the
// words of a long turn only to see they are there
func saysAnything(m Message) bool {
	return slices.ContainsFunc(m.Parts, func(p Part) bool { return p.Kind == Text && userSays(p.Text) })
}

// userSaid is what the user said in a message: the words of its texts.
func userSaid(m Message) string {
	var said []string
	for _, p := range m.Parts {
		if p.Kind == Text {
			if w := userWords(p.Text); w != "" {
				said = append(said, w)
			}
		}
	}
	return strings.Join(said, "\n")
}

func (b *promptBuilder) anthropicBlock(role string, x rawBlock) {
	switch x.Type {
	case "text":
		if role == "user" {
			b.userText(x.Text)
		} else {
			b.chat(tokensOf(x.Text), txt(role, x.Text))
		}
	case "thinking":
		b.chat(tokensOf(x.Thinking), txt("thinking", x.Thinking))
	case "redacted_thinking":
		b.chat(tokensOf(x.Data)/4, sealedPiece(len(x.Data)))
	case "tool_use", "server_tool_use":
		b.calls[x.ID] = callOf(x.Name, x.Input)
		b.chat(tokensOf(x.Name)+rawTokens(x.Input), rawPiece("call", x.Name, x.Input))
	case "tool_result", "web_search_tool_result", "web_fetch_tool_result":
		if !b.keep {
			if len(x.Content) > 0 && x.Content[0] != '"' && x.Content[0] != '[' {
				b.result(x.ToolUseID, rawTokens(x.Content), rawPiece("result", "", x.Content))
				return
			}
			if tk, tb, tc, ok := b.anthropicToolResultCounts(x.Content); ok {
				if tc > 1 {
					tb += tc - 1
				}
				b.result(x.ToolUseID, tk, PromptPiece{Role: "result", Size: tb})
				return
			}
		}
		n := 0
		var texts []string
		textBytes, textCount := 0, 0
		for _, c := range blocksOfIn(x.Content, !b.keep) {
			switch c.Type {
			case "image", "document":
				b.add(PartFiles, c.Type, "image", b.sourceTokens(c.Type, c.Source), imgPiece(c.Source))
			default:
				n += tokensOf(c.Text)
				if b.keep {
					texts = append(texts, c.Text)
				} else {
					textBytes += len(c.Text)
					textCount++
				}
			}
		}
		var pc PromptPiece
		if b.keep {
			pc = txt("result", strings.Join(texts, "\n"))
		} else {
			if textCount > 1 {
				textBytes += textCount - 1
			}
			pc = PromptPiece{Role: "result", Size: textBytes}
		}
		if len(x.Content) > 0 && x.Content[0] != '"' && x.Content[0] != '[' {
			n = rawTokens(x.Content)
			pc = rawPiece("result", "", x.Content)
		}
		b.result(x.ToolUseID, n, pc)
	case "image", "document":
		if x.Type == "document" && len(x.Source) > 0 && !strings.Contains(string(x.Source), `"base64"`) {
			b.add(PartFiles, "document", "image", rawTokens(x.Source), rawPiece("", "", x.Source))
			return
		}
		b.add(PartFiles, x.Type, "image", b.sourceTokens(x.Type, x.Source), imgPiece(x.Source))
	default:
		b.chat(tokensOf(x.Text), txt(role, x.Text))
	}
}

// --- OpenAI Responses ---

func (b *promptBuilder) responses(body []byte) bool {
	var req struct {
		Instructions json.RawMessage   `json:"instructions"`
		Input        json.RawMessage   `json:"input"`
		Tools        []json.RawMessage `json:"tools"`
		Previous     string            `json:"previous_response_id"`
		Model        string            `json:"model"`
	}
	if decodeJSONView(body, &req) != nil {
		return false
	}
	b.from, b.model = provider.Responses, req.Model
	b.held = req.Previous != ""
	head := func() {
		var ins string
		if decodePart(req.Instructions, &ins, shareRaw) == nil && ins != "" {
			b.systemText(ins, "prompt")
		}
		for _, t := range req.Tools {
			b.responsesTool(t)
		}
	}
	var s string
	if decodePart(req.Input, &s, shareRaw) == nil {
		head()
		b.newTurn()
		b.userText(s)
		return true
	}
	list, _ := promptList(req.Input)
	return b.inOrder(head, list, func(els [][]byte) bool {
		for _, it := range els {
			b.responsesItem(it)
		}
		return true
	})
}

func (b *promptBuilder) responsesTool(t json.RawMessage) { b.responsesToolIn(t, false) }

// responsesToolIn is responsesTool for a tool that is in Codex's functions
// already, where another namespace of that name counts as any other does.
func (b *promptBuilder) responsesToolIn(t json.RawMessage, inside bool) {
	var d struct {
		Type     string            `json:"type"`
		Name     string            `json:"name"`
		Tools    []json.RawMessage `json:"tools"`
		Function *struct {
			Name string `json:"name"`
		} `json:"function"`
	}
	_ = decodePart(t, &d, shareRaw)
	name := d.Name
	if name == "" && d.Function != nil {
		name = d.Function.Name
	}
	if name == "" {
		name = d.Type // web_search, image_generation…
	}
	if d.Type == "namespace" || len(d.Tools) > 0 {
		// a namespace of tools: Codex's own functions one by one, any other
		// as one, as an MCP server's
		if name == "functions" && !inside {
			for _, x := range d.Tools {
				b.responsesToolIn(x, true)
			}
			return
		}
		// an MCP server's namespace is named as its tools are, mcp__<server>…;
		// Codex's own (clock, collaboration…) aren't MCP
		tag := "namespace"
		if rest, ok := strings.CutPrefix(name, "mcp__"); ok {
			tag, name = "mcp", strings.TrimRight(strings.SplitN(rest, "__", 2)[0], "_")
		}
		b.add(PartTools, name, tag, rawTokens(t), rawPiece("tool", name, t))
		if p := b.parts[PartTools][itemKeyPair{tag: tag, name: name}]; p != nil {
			p.N += len(d.Tools) - 1
		}
		return
	}
	b.tool(name, rawTokens(t), t)
}

func (b *promptBuilder) responsesItem(raw json.RawMessage) {
	var it struct {
		Type      string            `json:"type"`
		Role      string            `json:"role"`
		Content   json.RawMessage   `json:"content"`
		CallID    string            `json:"call_id"`
		Name      string            `json:"name"`
		Arguments string            `json:"arguments"`
		Input     string            `json:"input"`
		Output    json.RawMessage   `json:"output"`
		Tools     []json.RawMessage `json:"tools"`
		Summary   []struct {
			Text string `json:"text"`
		} `json:"summary"`
		// Encrypted: a string, read for its length alone (sealedLen)
		Encrypted json.RawMessage `json:"encrypted_content"`
		Action    json.RawMessage `json:"action"`
	}
	if decodePart(raw, &it, shareRaw) != nil {
		return
	}
	sealed, ok := sealedLen(it.Encrypted)
	if !ok {
		return // no string: the item was not read, as decoding it failed
	}
	if it.Type == "" && it.Role != "" {
		it.Type = "message"
	}
	switch it.Type {
	case "additional_tools":
		for _, t := range it.Tools {
			b.responsesTool(t)
		}
	case "message":
		if !b.keep && it.Role != "system" && it.Role != "developer" && it.Role != "user" {
			// what the assistant said, a piece a part, counted off the JSON
			var stack [16]partCount
			if parts, ok := partsCounted(it.Content, false, stack[:0]); ok {
				for _, p := range parts {
					b.chat(p.tokens, PromptPiece{Role: "assistant", Size: p.size})
				}
				return
			}
		}
		parts := responsesContent(it.Content)
		switch it.Role {
		case "system", "developer":
			for _, p := range parts {
				b.systemText(p.text, "prompt")
			}
		case "user":
			if slices.ContainsFunc(parts, func(p rPart) bool { return p.image || userSays(p.text) }) {
				b.newTurn()
			}
			for _, p := range parts {
				if p.image {
					b.add(PartFiles, "image", "image", b.partImage(p), imgPiece(p.src))
					continue
				}
				b.userText(p.text)
			}
		default:
			for _, p := range parts {
				b.chat(tokensOf(p.text), txt("assistant", p.text))
			}
		}
	case "reasoning":
		n := 0
		var said []string
		for _, s := range it.Summary {
			n += tokensOf(s.Text)
			said = append(said, s.Text)
		}
		n += sealedTokens(sealed)
		pc := txt("thinking", strings.Join(said, "\n\n"))
		if sealed > 0 {
			pc.Size = sealed
		}
		b.chat(n, pc)
	case "function_call", "custom_tool_call", "local_shell_call", "tool_search_call":
		input := []byte(it.Arguments)
		if it.Type == "custom_tool_call" {
			input = []byte(it.Input)
		}
		if it.Type == "local_shell_call" {
			input = it.Action
		}
		b.calls[it.CallID] = callOf(it.Name, input)
		b.chat(tokensOf(it.Name)+(len(input)+3)/4, rawPiece("call", it.Name, input))
	case "function_call_output", "custom_tool_call_output", "local_shell_call_output", "tool_search_output":
		if it.Type == "tool_search_output" {
			for _, t := range it.Tools {
				b.responsesTool(t)
			}
		}
		if !b.keep {
			if n, size, ok := chatTextsCounted(it.Output, true); ok {
				b.result(it.CallID, n, PromptPiece{Role: "result", Size: size})
				return
			}
		}
		n := 0
		var s string
		if decodePart(it.Output, &s, shareRaw) == nil {
			n = tokensOf(s)
		} else {
			var texts []string
			for _, p := range responsesContent(it.Output) {
				if p.image {
					b.add(PartFiles, "image", "image", b.partImage(p), imgPiece(p.src))
					continue
				}
				n += tokensOf(p.text)
				texts = append(texts, p.text)
			}
			s = strings.Join(texts, "\n")
		}
		b.result(it.CallID, n, txt("result", s))
	case "compaction", "compaction_summary":
		b.add(PartChat, "compacted", "compacted", rawTokens(raw), sealedPiece(len(raw)))
	default:
		b.chat(rawTokens(raw), rawPiece("", it.Type, raw))
	}
}

// sealedLen is the length of a reasoning item's encrypted_content, the
// string raw, read off the JSON: decoding it was a copy of every sealed
// item of the conversation (KBs of base64 each, one a step on Codex) on
// every request, only for its length. ok is false when raw is no string,
// as decoding it into one failed.
func sealedLen(raw json.RawMessage) (int, bool) {
	raw = trimJSON(raw)
	if len(raw) == 0 || string(raw) == "null" {
		return 0, true
	}
	if _, n, ok := tokensAndLenJSONString(raw); ok {
		return n, true
	}
	var s string
	if decodeJSONView(raw, &s) != nil {
		return 0, false
	}
	return len(s), true
}

type rPart struct {
	text   string
	image  bool
	src    json.RawMessage // an image's image_url
	detail string          // a Responses image's detail, beside its image_url
	file   bool            // an input_file: a document, not a picture
}

// partImage is what a Responses or Chat image part takes; a file at the
// estimate for a picture.
func (b *promptBuilder) partImage(p rPart) int {
	if p.file {
		return imageTokens
	}
	return b.image(p.detail, p.src)
}

// sourceTokens is what an Anthropic image or document block takes: a
// document at the estimate for a picture.
func (b *promptBuilder) sourceTokens(typ string, src []byte) int {
	if typ != "image" {
		return imageTokens
	}
	return b.image("", src)
}

// responsesContent reads a part list or a string a decode gave as raw
// (valid: decodePart), as every caller has it.
func responsesContent(c json.RawMessage) []rPart {
	var s string
	if decodePart(c, &s, shareRaw) == nil {
		return []rPart{{text: s}}
	}
	var ps []struct {
		Type     string          `json:"type"`
		Text     string          `json:"text"`
		ImageURL json.RawMessage `json:"image_url"`
		Detail   string          `json:"detail"`
	}
	_ = decodePart(c, &ps, shareRaw)
	out := make([]rPart, 0, len(ps))
	for _, p := range ps {
		out = append(out, rPart{text: p.Text, image: p.Type == "input_image" || p.Type == "input_file" || p.Type == "image_url", src: p.ImageURL,
			detail: p.Detail, file: p.Type == "input_file"})
	}
	return out
}

// sealedTokens is what a reasoning item sealed in encrypted_content stands
// for, by the length of its base64: about 3.2 KB of it is there whatever
// the reasoning was, then about 13 bytes a reasoning token. Measured on
// 1259 Codex steps that sealed one item each, against the reasoning tokens
// the step reported: 3176 + 13.4 a token on gpt-6-sol, 3278 + 12.5 on
// gpt-6.2-sol. Read as its bytes over four, an item of 90 reasoning tokens
// was taken for about 830, and a long agent turn, an item a step, for
// nearly twice the prompt the vendor counted (tangcuyu on Discord: Alma on
// auto/gpt-6.2-astra, 294K live against 164K counted).
func sealedTokens(n int) int {
	const envelope, perToken = 3200, 13
	if n <= envelope {
		return 0
	}
	return (n - envelope + perToken - 1) / perToken
}

// --- OpenAI Chat Completions ---

// chatPromptMessage is a message of a Chat request, as the prompt reads it.
type chatPromptMessage struct {
	Role       string          `json:"role"`
	Content    json.RawMessage `json:"content"`
	ToolCallID string          `json:"tool_call_id"`
	// Reasoning: a string (or OpenRouter-style reasoning_details array),
	// read only for its size unless the pieces are kept (#10301)
	Reasoning        json.RawMessage `json:"reasoning_content"`
	ReasoningAlt     json.RawMessage `json:"reasoning"`
	ReasoningText    json.RawMessage `json:"reasoning_text"`
	ReasoningDetails json.RawMessage `json:"reasoning_details"`
	ToolCalls        []struct {
		ID       string `json:"id"`
		Function struct {
			Name      string `json:"name"`
			Arguments string `json:"arguments"`
		} `json:"function"`
	} `json:"tool_calls"`
}

func (b *promptBuilder) chatCompletions(body []byte) bool {
	var req struct {
		Messages json.RawMessage   `json:"messages"`
		Tools    []json.RawMessage `json:"tools"`
		Model    string            `json:"model"`
	}
	if decodeJSONView(body, &req) != nil {
		return false
	}
	b.from, b.model = provider.Chat, req.Model
	list, ok := promptList(req.Messages)
	if !ok {
		return false
	}
	return b.inOrder(func() {
		for _, t := range req.Tools {
			b.responsesTool(t)
		}
	}, list, b.chatMessages)
}

// chatMessages reads messages, one after another where the last was
// (eachDecoded): the list of them was made and dropped for this one look at
// each.
func (b *promptBuilder) chatMessages(els [][]byte) bool {
	ok := true
	err := eachDecoded(els, shareRaw, func(m *chatPromptMessage) {
		*m = chatPromptMessage{ToolCalls: emptied(m.ToolCalls)}
	}, func(m *chatPromptMessage) bool {
		ok = b.chatMessage(m)
		return ok
	})
	return ok && err == nil
}

// chatMessage adds one message of a Chat request, false when it can't be
// read.
func (b *promptBuilder) chatMessage(m *chatPromptMessage) bool {
	switch m.Role {
	case "system", "developer":
		for _, p := range responsesContent(m.Content) {
			b.systemText(p.text, "prompt")
		}
	case "user":
		parts := responsesContent(m.Content)
		if slices.ContainsFunc(parts, func(p rPart) bool { return p.image || userSays(p.text) }) {
			b.newTurn()
		}
		for _, p := range parts {
			if p.image {
				b.add(PartFiles, "image", "image", b.partImage(p), imgPiece(p.src))
				continue
			}
			b.userText(p.text)
		}
	case "tool", "function":
		if !b.keep {
			if n, size, ok := chatTextsCounted(m.Content, true); ok {
				b.result(m.ToolCallID, n, PromptPiece{Role: "result", Size: size})
				return true
			}
		}
		n := 0
		var texts []string
		for _, p := range responsesContent(m.Content) {
			if p.image {
				b.add(PartFiles, "image", "image", b.partImage(p), imgPiece(p.src))
				continue
			}
			n += tokensOf(p.text)
			texts = append(texts, p.text)
		}
		b.result(m.ToolCallID, n, txt("result", strings.Join(texts, "\n")))
	default:
		// its reasoning, what it said and its calls, a piece each
		if !b.chatReasoning(m.Reasoning, m.ReasoningAlt, m.ReasoningText, m.ReasoningDetails) {
			return false
		}
		b.chatSaid(m.Content)
		for _, c := range m.ToolCalls {
			args := []byte(c.Function.Arguments) // one copy for both
			b.calls[c.ID] = callOf(c.Function.Name, args)
			b.chat(tokensOf(c.Function.Name)+tokensOf(c.Function.Arguments), rawPiece("call", c.Function.Name, args))
		}
	}
	return true
}

// chatReasoning adds a Chat assistant message's thinking from the first
// non-empty field in messageReasoning order (reasoning_content, reasoning,
// reasoning_text, reasoning_details), matching chat.go's chatReasoning so
// replayed reasoning isn't missed and misattributed to PartUpstream (#10301).
// Counted off the JSON when only sizes are read, its text when the pieces
// are kept. false when reasoning_content is not a JSON string.
func (b *promptBuilder) chatReasoning(content, reasoning, text, details json.RawMessage) bool {
	for i, raw := range [...]json.RawMessage{content, reasoning, text} {
		raw = trimJSON(raw)
		if len(raw) == 0 || string(raw) == "null" || string(raw) == `""` {
			continue
		}
		if !b.keep {
			if n, size, ok := tokensAndLenJSONString(raw); ok {
				if size == 0 {
					continue
				}
				b.chat(n, PromptPiece{Role: "thinking", Size: size})
				return true
			}
		}
		var think string
		if decodeJSONView(raw, &think) != nil {
			if i == 0 {
				return false
			}
			continue
		}
		if think == "" {
			continue
		}
		b.chat(tokensOf(think), txt("thinking", think))
		return true
	}
	details = trimJSON(details)
	if len(details) == 0 || string(details) == "null" {
		return true
	}
	var parts []struct {
		Text    string `json:"text"`
		Summary string `json:"summary"`
	}
	if decodeJSONView(details, &parts) != nil {
		return true
	}
	var sb strings.Builder
	for _, d := range parts {
		if d.Text != "" {
			sb.WriteString(d.Text)
		} else if d.Summary != "" {
			sb.WriteString(d.Summary)
		}
	}
	if think := sb.String(); think != "" {
		if !b.keep {
			b.chat(tokensOf(think), PromptPiece{Role: "thinking", Size: len(think)})
		} else {
			b.chat(tokensOf(think), txt("thinking", think))
		}
	}
	return true
}

// chatSaid adds what a Chat assistant message said: every part's text,
// a newline between them.
func (b *promptBuilder) chatSaid(content json.RawMessage) {
	if !b.keep {
		if n, size, ok := chatTextsCounted(content, false); ok {
			b.chat(n, PromptPiece{Role: "assistant", Size: size})
			return
		}
	}
	n := 0
	var texts []string
	for _, p := range responsesContent(content) {
		n += tokensOf(p.text)
		texts = append(texts, p.text)
	}
	b.chat(n, txt("assistant", strings.Join(texts, "\n")))
}

// chatTextsCounted is the tokens and bytes of a Chat message's content as
// responsesContent reads it, every part's text joined by a newline,
// counted off the JSON as sent: decoding each text into a string of its
// own, only to count it, was a copy of every tool result and answer of
// the conversation on every request (a quarter of what a long Chat
// request allocated). ok is false where only decoding can say (partsCounted).
func chatTextsCounted(c json.RawMessage, images bool) (tokens, size int, ok bool) {
	var stack [16]partCount
	parts, ok := partsCounted(c, images, stack[:0])
	if !ok {
		return 0, 0, false
	}
	for _, p := range parts {
		tokens += p.tokens
		size += p.size
	}
	if len(parts) > 1 {
		size += len(parts) - 1
	}
	return tokens, size, true
}

// partCount is one content part's text, counted: its tokens and its length.
type partCount struct{ tokens, size int }

// partsCounted is each part of a content responsesContent reads, its text
// counted off the JSON, appended to parts: one for a string or null, one a
// part for a list of objects. ok is false where only decoding can say: no
// content at all, a shape other than those, a field of another type or
// spelled in another case, and, with images, an image part, which is
// counted apart.
func partsCounted(c json.RawMessage, images bool, parts []partCount) (_ []partCount, ok bool) {
	c = trimJSON(c)
	switch {
	case len(c) == 0:
		return parts, false
	case string(c) == "null":
		return append(parts, partCount{}), true
	case c[0] == '"':
		n, l, ok := tokensAndLenJSONString(c)
		return append(parts, partCount{n, l}), ok
	case c[0] != '[' || (!validWithin(c) && !jsonValid(c)):
		return parts, false
	}
	ok = true
	eachElement(c, func(el []byte) bool {
		if len(el) == 0 || el[0] != '{' {
			ok = false
			return false
		}
		var typ, text []byte
		eachMember(el, func(k, v []byte) bool {
			switch {
			case keyIs(k, "type"):
				typ, ok = stringBytes(v)
			case keyIs(k, "text"):
				text = nil
				if string(v) != "null" {
					text, ok = v, len(v) > 0 && v[0] == '"'
				}
			case keyIs(k, "detail"):
				ok = string(v) == "null" || len(v) > 0 && v[0] == '"'
			case isFoldOnlyKey(k, "type"), isFoldOnlyKey(k, "text"), isFoldOnlyKey(k, "detail"), isFoldOnlyKey(k, "image_url"):
				ok = false
			}
			return ok
		})
		if !ok {
			return false
		}
		if images {
			if t := string(typ); t == "input_image" || t == "input_file" || t == "image_url" {
				ok = false
				return false
			}
		}
		var pc partCount
		if text != nil {
			pc.tokens, pc.size, ok = tokensAndLenJSONString(text)
			if !ok {
				return false
			}
		}
		parts = append(parts, pc)
		return true
	})
	return parts, ok
}

// --- Gemini ---

func (b *promptBuilder) gemini(body []byte) bool {
	type gPart = geminiPromptPart
	var req struct {
		System *struct {
			Parts []gPart `json:"parts"`
		} `json:"systemInstruction"`
		Contents json.RawMessage `json:"contents"`
		Tools    []struct {
			Decls []json.RawMessage `json:"functionDeclarations"`
		} `json:"tools"`
	}
	if decodeJSONView(body, &req) != nil {
		return false
	}
	list, ok := promptList(req.Contents)
	if !ok {
		return false
	}
	return b.inOrder(func() {
		if req.System != nil {
			for _, p := range req.System.Parts {
				b.systemText(p.Text, "prompt")
			}
		}
		for _, t := range req.Tools {
			for _, d := range t.Decls {
				var n struct {
					Name string `json:"name"`
				}
				_ = decodeJSONView(d, &n)
				b.tool(n.Name, rawTokens(d), d)
			}
		}
	}, list, b.geminiSaid)
}

// geminiPromptPart is a part of a turn.
type geminiPromptPart struct {
	Text         string          `json:"text"`
	Thought      bool            `json:"thought"`
	InlineData   json.RawMessage `json:"inlineData"`
	FileData     json.RawMessage `json:"fileData"`
	FunctionCall *struct {
		ID   string          `json:"id"`
		Name string          `json:"name"`
		Args json.RawMessage `json:"args"`
	} `json:"functionCall"`
	FunctionResponse *struct {
		ID       string          `json:"id"`
		Name     string          `json:"name"`
		Response json.RawMessage `json:"response"`
	} `json:"functionResponse"`
}

// geminiSaid reads turns of the conversation, one after another.
func (b *promptBuilder) geminiSaid(els [][]byte) bool {
	type gPart = geminiPromptPart
	type content struct {
		Role  string  `json:"role"`
		Parts []gPart `json:"parts"`
	}
	return eachDecoded(els, shareRaw, func(c *content) { *c = content{} }, func(c *content) bool {
		if c.Role != "model" && slices.ContainsFunc(c.Parts, func(p gPart) bool { return userSays(p.Text) && p.FunctionResponse == nil }) {
			b.newTurn()
		}
		for _, p := range c.Parts {
			switch {
			case p.FunctionCall != nil:
				// Gemini matches a response to its call by name, or id
				id := p.FunctionCall.ID
				if id == "" {
					id = "name:" + p.FunctionCall.Name
				}
				b.calls[id] = callOf(p.FunctionCall.Name, p.FunctionCall.Args)
				b.chat(tokensOf(p.FunctionCall.Name)+rawTokens(p.FunctionCall.Args), rawPiece("call", p.FunctionCall.Name, p.FunctionCall.Args))
			case p.FunctionResponse != nil:
				id := p.FunctionResponse.ID
				if id == "" {
					id = "name:" + p.FunctionResponse.Name
				}
				if _, ok := b.called(id); !ok {
					b.calls[id] = toolCall{name: p.FunctionResponse.Name}
				}
				b.result(id, rawTokens(p.FunctionResponse.Response), rawPiece("result", "", p.FunctionResponse.Response))
			case len(p.InlineData) > 0 || len(p.FileData) > 0:
				b.add(PartFiles, "image", "image", b.image("", p.InlineData), imgPiece(p.InlineData))
			case c.Role == "model":
				role := "assistant"
				if p.Thought {
					role = "thinking"
				}
				b.chat(tokensOf(p.Text), txt(role, p.Text))
			default:
				b.userText(p.Text)
			}
		}
		return true
	}) == nil
}

// calibrated is the prompt scaled to what the vendor counted, as a copy:
// the trace hands out the one it holds to readers outside its lock.
func (p *Prompt) calibrated(counted, window int) *Prompt {
	if p == nil {
		return nil
	}
	c := p.copied()
	c.calibrate(counted, window)
	return c
}

// copied is p with parts and items of its own.
func (p *Prompt) copied() *Prompt {
	c := *p
	c.Parts = make([]PromptPart, len(p.Parts))
	for i, part := range p.Parts {
		part.Items = append([]PromptItem(nil), part.Items...)
		c.Parts[i] = part
	}
	return &c
}

// anchored is p, the prompt of r as read from its body, put on the prompt
// the vendor counted for an earlier request of r's conversation: what was
// counted for that one, and the estimate of what r adds to it. The two
// estimates read the same history alike, so what the estimate gets wrong
// about it (a sealed item, a tool's output, an image) is taken back with
// the count, and only what is new is estimated (tangcuyu on Discord:
// Alma's chat on auto/gpt-6.2-astra was 294K live, past its 272K window,
// though the vendor had counted 164K for the request before).
//
// The earlier request is the one of the same agent, session (or, without
// one, conversation) and model, answered and counted, whose estimate is
// the largest not past r's: the step before it, not a title or memory
// call that went between them in the same session. p as it is when there
// is none, or when p names a previous response the vendor holds (Held).
// Called under the trace's lock: routes is the trace's.
func anchored(routes []*Route, r *Route, p *Prompt) *Prompt {
	if p == nil || r == nil || p.Held || p.est <= 0 {
		return p
	}
	if r.Session == "" && r.Conv == "" {
		return p
	}
	var at *Prompt
	for _, q := range routes {
		if q == r || !q.Done || q.Agent != r.Agent || q.Model != r.Model || q.Session != r.Session {
			continue
		}
		if r.Session == "" && q.Conv != r.Conv {
			continue
		}
		qp := q.Prompt
		if qp == nil || !qp.Counted || qp.Held || qp.est <= 0 || qp.est > p.est {
			continue
		}
		if at == nil || qp.est >= at.est {
			at = qp
		}
	}
	if at == nil {
		return p
	}
	// what was added on the earlier request's way is added on this one's
	// too: the agent's parts go on from that request's, and the part
	// added comes along as it was counted (a session through the
	// agy-cli plugin keeps its agy prompt apart as the conversation
	// grows past twice it)
	c := p.copied()
	up := at.Upstream()
	c.scale(at.Tokens - up + p.est - at.est)
	if up > 0 {
		c.Parts = append(c.Parts, PromptPart{Kind: PartUpstream, Tokens: up})
		c.Tokens += up
	}
	return c
}

// promptCounted is the prompt the vendor counted for the try that
// answered: the last billable one's input, read from its cache or not.
func promptCounted(us []RouteUsage) int {
	if len(us) == 0 {
		return 0
	}
	u := us[len(us)-1]
	return u.Input + u.CacheRead + u.CacheWrite
}

// routedPromptWindow is the window the route's context card shows a prompt
// in: the one the agent was told for what it asked for, not always the
// answering model's own (provider.WindowTold).
func routedPromptWindow(agent, asked string, p *provider.Provider, model string) int {
	return provider.WindowTold(agent, asked, p, model, windowOf(*p, model))
}

// livePrompt is p as a route still answering shows it: in the window of
// the model its try went to, read as the try went out (packinggoods on
// Discord: a request in flight on a remote magpie's claude-opus-5-5 said
// the model's window isn't known, its window set only once it was done).
// p itself is left as it is, for the route's end to scale and give the
// window of the model that answered.
func livePrompt(p *Prompt, window int) *Prompt {
	if p == nil || window <= 0 || p.Window == window {
		return p
	}
	c := *p
	c.Window = window
	return &c
}

// inspectPrompt reads the request's prompt beside it, putting the estimate
// (anchored to its conversation's last count) in the trace as soon as it
// is read; wait returns it, for the route's
// end to scale to what was counted. masked is the body as the agent sent
// it, masked with masking on, before a try's own changes for its
// provider; kept a while for the card's text (PromptText). plain when it
// went unmasked, so is masked only when the card asks.
func (s *Server) inspectPrompt(tr *Route, from provider.Protocol, body, masked []byte, plain bool) (wait func() *Prompt) {
	ch := make(chan *Prompt, 1)
	go func() {
		var p *Prompt
		defer func() { ch <- p }() // the route's end waits for it
		defer contained("the reading of a request's prompt")
		p = promptOf(from, body)
		if p != nil {
			s.trace.keepBody(tr.ID, from, masked, plain)
			s.trace.update(tr, func(t *Route) {
				// under the trace's lock, as update calls it
				p = anchored(s.trace.routes, t, p)
				if t.Prompt == nil {
					t.Prompt = livePrompt(p, t.window)
				}
			})
		}
	}()
	var p *Prompt
	got := false
	return func() *Prompt {
		if !got {
			p, got = <-ch, true
		}
		return p
	}
}

// convOf is the conversation of a request that names no session: a digest
// of its first user turn, the same from one request of it to the next.
// Dim's is the first words its user typed (dimConv), read off plain, the
// body as the agent wrote it: a value masked in body has a placeholder
// of its own on each request, where the session's file has the words.
func convOf(h http.Header, agent string, plain, body []byte) string {
	return convOfBy(h, agent, plain, func() string { return conversationID(h, body) })
}

// convOfBy is convOf with conv the request's conversationID.
func convOfBy(h http.Header, agent string, plain []byte, conv func() string) string {
	if sessionOf(h) != "" {
		return ""
	}
	if c := dimConv(agent, plain); c != "" {
		return c
	}
	return conv()
}
