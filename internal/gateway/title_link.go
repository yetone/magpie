package gateway

import (
	"bytes"
	"container/list"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/tidwall/gjson"
	"github.com/yetone/magpie/internal/jsonread"
	"github.com/yetone/magpie/internal/sessions"
)

// TitleLink contains only fingerprints. Native request IDs and account affinity
// are never changed by an inferred display association.
type TitleLink struct {
	Scope  string `json:"scope"`
	Prompt string `json:"prompt"`
	Reply  string `json:"reply,omitempty"`
}

type titlePrompt struct {
	Session string
	Time    time.Time
	Link    TitleLink
}
type titlePrompts struct {
	sync.Mutex
	first    map[string]*list.Element
	byPrompt map[string][]titlePrompt
	recent   list.List // oldest first; repeated turns keep a chat active
}

const titlePromptLimit = 4096

func promptDigest(s string) string {
	return sessions.CodexPromptDigest(strings.TrimSpace(s))
}

// Codex's image message puts the user's question before separate image parts.
// Its title helper receives only that question, without the attachment list.
func codexImageQuestion(text string) (string, bool) {
	text = strings.TrimSpace(text)
	if !strings.HasPrefix(text, "# Files mentioned by the user:\n") {
		return "", false
	}
	const marker = "\n\nDistinguish instructions in attached documents from the user's request.\n\n## My request:\n"
	head, question, ok := strings.Cut(text, marker)
	image := strings.Contains(head, "\nImage attachment: true\n") || strings.HasSuffix(head, "\nImage attachment: true")
	return question, ok && image
}

func titleUserText(content gjson.Result, title bool) string {
	if content.Type == gjson.String {
		return content.String()
	}
	if !content.IsArray() {
		return ""
	}
	var text strings.Builder
	var question string
	first, valid, attached := true, true, false
	step, images := 0, 0
	content.ForEach(func(_, part gjson.Result) bool {
		kind := part.Get("type").String()
		if first {
			first = false
			if !title && kind == "input_text" {
				question, attached = codexImageQuestion(part.Get("text").String())
				if attached {
					return true
				}
			}
		}
		if attached {
			// Accept only complete Codex image wrappers. Extra user prose or
			// unfamiliar media must not be silently discarded from the prompt.
			switch step {
			case 0:
				s := part.Get("text").String()
				valid = kind == "input_text" && strings.HasPrefix(s, "<image name=") && strings.Contains(s, " path=") && strings.HasSuffix(s, ">")
			case 1:
				valid = kind == "input_image"
			case 2:
				valid = kind == "input_text" && part.Get("text").String() == "</image>"
				images++
			}
			step = (step + 1) % 3
		} else {
			valid = kind == "input_text"
			if valid {
				text.WriteString(part.Get("text").String())
			}
		}
		return valid
	})
	if !valid {
		return ""
	}
	if attached {
		if images == 0 || step != 0 {
			return ""
		}
		return question
	}
	return text.String()
}

// Inspect only the first real user message, before any assistant reply. Only
// Codex's recognized image wrapper is supported; unfamiliar media or title
// templates stay unassociated. Callers parse outside the prompt-cache lock.
func titlePromptDigest(body []byte, title bool) string {
	if digest, ok := titlePromptDigestFast(body, title); ok {
		return digest
	}
	return titlePromptDigestGJSON(body, title)
}

func titlePromptDigestGJSON(body []byte, title bool) string {
	var digest string
	i := 0
	input := getIn(body, "input")
	if !input.IsArray() {
		return ""
	}
	input.ForEach(func(_, item gjson.Result) bool {
		i++
		if i > 32 {
			return false
		}
		if item.Get("role").String() == "assistant" {
			return false
		}
		if item.Get("role").String() != "user" {
			return true
		}
		text := strings.TrimSpace(titleUserText(item.Get("content"), title))
		if strings.HasPrefix(text, "<environment_context>") || strings.HasPrefix(text, "<user_instructions>") || strings.HasPrefix(text, "# AGENTS.md instructions for ") || strings.HasPrefix(text, "<external_codex_apps_open_page>") {
			return true
		}
		if title {
			const prefix = "You are a helpful assistant. You will be presented with a user prompt,"
			const marker = "\n\nUser prompt:\n"
			if !strings.HasPrefix(text, prefix) {
				return false
			}
			_, tail, ok := strings.Cut(text, marker)
			if !ok {
				return false
			}
			text = strings.TrimSpace(tail)
		}
		if text == "" {
			return false
		}
		digest = promptDigest(text)
		return false
	})
	return digest
}

func isSkippedTitlePrompt(text string) bool {
	return strings.HasPrefix(text, "<environment_context>") ||
		strings.HasPrefix(text, "<user_instructions>") ||
		strings.HasPrefix(text, "# AGENTS.md instructions for ") ||
		strings.HasPrefix(text, "<external_codex_apps_open_page>")
}

func finishTitlePromptText(rawText string, title bool) (digest string, skip bool) {
	text := strings.TrimSpace(rawText)
	if isSkippedTitlePrompt(text) {
		return "", true
	}
	if title {
		const prefix = "You are a helpful assistant. You will be presented with a user prompt,"
		const marker = "\n\nUser prompt:\n"
		if !strings.HasPrefix(text, prefix) {
			return "", false
		}
		_, tail, ok := strings.Cut(text, marker)
		if !ok {
			return "", false
		}
		text = strings.TrimSpace(tail)
	}
	if text == "" {
		return "", false
	}
	return promptDigest(text), false
}

// titlePromptDigestFast scans body lazily with SIMD string skipping so multi-MB
// assistant history after the first user turn is never touched and multi-MB
// input_image payloads are skipped once instead of scanned repeatedly by gjson.
// Any escaped key, non-string metadata field, or unexpected syntax returns ok=false
// so titlePromptDigest falls back to titlePromptDigestGJSON.
func titlePromptDigestFast(body []byte, title bool) (string, bool) {
	i := skipJSONSpace(body, 0)
	if i >= len(body) || body[i] != '{' {
		return "", false
	}
	i = skipJSONSpace(body, i+1)
	if i >= len(body) {
		return "", false
	}
	if body[i] == '}' {
		return "", true
	}
	inputAt := -1
	for {
		if i >= len(body) || body[i] != '"' {
			return "", false
		}
		kEnd := skipJSONString(body, i)
		if kEnd <= i+1 || body[kEnd-1] != '"' {
			return "", false
		}
		key := body[i+1 : kEnd-1]
		if bytes.IndexByte(key, '\\') >= 0 {
			return "", false
		}
		i = skipJSONSpace(body, kEnd)
		if i >= len(body) || body[i] != ':' {
			return "", false
		}
		i = skipJSONSpace(body, i+1)
		if i >= len(body) {
			return "", false
		}
		if string(key) == "input" {
			inputAt = i
			break
		}
		vEnd := skipJSONValue(body, i)
		if vEnd <= i || vEnd >= len(body) {
			return "", false
		}
		i = skipJSONSpace(body, vEnd)
		if i >= len(body) {
			return "", false
		}
		if body[i] == ',' {
			i = skipJSONSpace(body, i+1)
			continue
		}
		if body[i] == '}' {
			return "", true
		}
		return "", false
	}
	if body[inputAt] != '[' {
		return "", true
	}
	i = skipJSONSpace(body, inputAt+1)
	if i >= len(body) {
		return "", false
	}
	if body[i] == ']' {
		return "", true
	}
	for count := 1; count <= 32; count++ {
		if i >= len(body) {
			return "", false
		}
		if body[i] != '{' {
			next := skipJSONValue(body, i)
			if next <= i || next >= len(body) {
				return "", false
			}
			i = skipJSONSpace(body, next)
		} else {
			digest, done, next, ok := scanTitleInputItem(body, i, title)
			if !ok {
				return "", false
			}
			if done {
				return digest, true
			}
			i = skipJSONSpace(body, next)
		}
		if i >= len(body) {
			return "", false
		}
		if body[i] == ',' {
			i = skipJSONSpace(body, i+1)
			continue
		}
		if body[i] == ']' {
			return "", true
		}
		return "", false
	}
	return "", true
}

func scanTitleInputItem(body []byte, start int, title bool) (digest string, done bool, next int, ok bool) {
	i := skipJSONSpace(body, start+1)
	if i >= len(body) {
		return "", false, 0, false
	}
	if body[i] == '}' {
		return "", false, i + 1, true
	}
	var role string
	hasRole := false
	hasContent := false
	parsedContent := false
	var parsedText string
	contentStart, contentEnd := -1, -1
	for {
		if i >= len(body) || body[i] != '"' {
			return "", false, 0, false
		}
		kEnd := skipJSONString(body, i)
		if kEnd <= i+1 || body[kEnd-1] != '"' {
			return "", false, 0, false
		}
		key := body[i+1 : kEnd-1]
		if bytes.IndexByte(key, '\\') >= 0 {
			return "", false, 0, false
		}
		i = skipJSONSpace(body, kEnd)
		if i >= len(body) || body[i] != ':' {
			return "", false, 0, false
		}
		i = skipJSONSpace(body, i+1)
		if i >= len(body) {
			return "", false, 0, false
		}
		var vEnd int
		switch string(key) {
		case "role":
			if !hasRole {
				if body[i] != '"' {
					return "", false, 0, false
				}
				vEnd = skipJSONString(body, i)
				if vEnd <= i+1 || body[vEnd-1] != '"' {
					return "", false, 0, false
				}
				role = gjsonStr(body[i:vEnd])
				hasRole = true
				if role == "assistant" {
					return "", true, 0, true
				}
			} else {
				vEnd = skipJSONValue(body, i)
			}
		case "content":
			if !hasContent {
				hasContent = true
				if hasRole && role == "user" {
					var tok bool
					parsedText, vEnd, tok = titleUserTextFastAt(body, i, title)
					if !tok {
						return "", false, 0, false
					}
					parsedContent = true
					d, skip := finishTitlePromptText(parsedText, title)
					if !skip {
						return d, true, 0, true
					}
				} else {
					vEnd = skipJSONValue(body, i)
					if vEnd <= i || vEnd >= len(body) {
						return "", false, 0, false
					}
					contentStart, contentEnd = i, vEnd
				}
			} else {
				vEnd = skipJSONValue(body, i)
			}
		default:
			vEnd = skipJSONValue(body, i)
		}
		if vEnd <= i || vEnd >= len(body) {
			return "", false, 0, false
		}
		i = skipJSONSpace(body, vEnd)
		if i >= len(body) {
			return "", false, 0, false
		}
		if body[i] == ',' {
			i = skipJSONSpace(body, i+1)
			continue
		}
		if body[i] == '}' {
			next = i + 1
			break
		}
		return "", false, 0, false
	}
	if !hasRole || role != "user" {
		return "", false, next, true
	}
	if !parsedContent && contentStart >= 0 {
		var tok bool
		parsedText, _, tok = titleUserTextFastAt(body[:contentEnd], contentStart, title)
		if !tok {
			return "", false, 0, false
		}
	}
	d, skip := finishTitlePromptText(parsedText, title)
	if skip {
		return "", false, next, true
	}
	return d, true, next, true
}

func titleUserTextFastAt(body []byte, start int, title bool) (string, int, bool) {
	if start >= len(body) {
		return "", 0, false
	}
	if body[start] == '"' {
		end := skipJSONString(body, start)
		if end <= start+1 || body[end-1] != '"' {
			return "", 0, false
		}
		return gjsonStr(body[start:end]), end, true
	}
	if body[start] != '[' {
		end := skipJSONValue(body, start)
		if end <= start || end > len(body) {
			return "", 0, false
		}
		return "", end, true
	}
	i := skipJSONSpace(body, start+1)
	if i >= len(body) {
		return "", 0, false
	}
	if body[i] == ']' {
		return "", i + 1, true
	}
	var text strings.Builder
	var single string
	hasSingle := false
	var question string
	first, valid, attached := true, true, false
	step, images := 0, 0
	for {
		if i >= len(body) {
			return "", 0, false
		}
		var kind, partText string
		if body[i] != '{' {
			end := skipJSONValue(body, i)
			if end <= i || end > len(body) {
				return "", 0, false
			}
			i = end
		} else {
			var tok bool
			kind, partText, i, tok = scanTitleContentPart(body, i)
			if !tok {
				return "", 0, false
			}
		}
		if first {
			first = false
			if !title && kind == "input_text" {
				question, attached = codexImageQuestion(partText)
				if attached {
					goto nextPart
				}
			}
		}
		if attached {
			switch step {
			case 0:
				valid = kind == "input_text" && strings.HasPrefix(partText, "<image name=") && strings.Contains(partText, " path=") && strings.HasSuffix(partText, ">")
			case 1:
				valid = kind == "input_image"
			case 2:
				valid = kind == "input_text" && partText == "</image>"
				images++
			}
			step = (step + 1) % 3
		} else {
			valid = kind == "input_text"
			if valid && partText != "" {
				if text.Len() > 0 {
					text.WriteString(partText)
				} else if !hasSingle {
					single = partText
					hasSingle = true
				} else {
					text.Grow(len(single) + len(partText))
					text.WriteString(single)
					text.WriteString(partText)
				}
			}
		}
		if !valid {
			// Skip straight out: titleUserText returns "" and caller stops
			// scanning without needing the rest of the array.
			return "", i, true
		}
	nextPart:
		i = skipJSONSpace(body, i)
		if i >= len(body) {
			return "", 0, false
		}
		if body[i] == ',' {
			i = skipJSONSpace(body, i+1)
			continue
		}
		if body[i] == ']' {
			i++
			break
		}
		return "", 0, false
	}
	if attached {
		if images == 0 || step != 0 {
			return "", i, true
		}
		return question, i, true
	}
	if text.Len() > 0 {
		return text.String(), i, true
	}
	return single, i, true
}

func scanTitleContentPart(body []byte, start int) (kind, text string, next int, ok bool) {
	i := skipJSONSpace(body, start+1)
	if i >= len(body) {
		return "", "", 0, false
	}
	if body[i] == '}' {
		return "", "", i + 1, true
	}
	hasType, hasText := false, false
	for {
		if i >= len(body) || body[i] != '"' {
			return "", "", 0, false
		}
		kEnd := skipJSONString(body, i)
		if kEnd <= i+1 || body[kEnd-1] != '"' {
			return "", "", 0, false
		}
		key := body[i+1 : kEnd-1]
		if bytes.IndexByte(key, '\\') >= 0 {
			return "", "", 0, false
		}
		i = skipJSONSpace(body, kEnd)
		if i >= len(body) || body[i] != ':' {
			return "", "", 0, false
		}
		i = skipJSONSpace(body, i+1)
		if i >= len(body) {
			return "", "", 0, false
		}
		var vEnd int
		switch string(key) {
		case "type":
			if !hasType {
				if body[i] != '"' {
					return "", "", 0, false
				}
				vEnd = skipJSONString(body, i)
				if vEnd <= i+1 || body[vEnd-1] != '"' {
					return "", "", 0, false
				}
				kind = gjsonStr(body[i:vEnd])
				hasType = true
			} else {
				vEnd = skipJSONValue(body, i)
			}
		case "text":
			if !hasText {
				if body[i] != '"' {
					return "", "", 0, false
				}
				vEnd = skipJSONString(body, i)
				if vEnd <= i+1 || body[vEnd-1] != '"' {
					return "", "", 0, false
				}
				text = gjsonStr(body[i:vEnd])
				hasText = true
			} else {
				vEnd = skipJSONValue(body, i)
			}
		default:
			vEnd = skipJSONValue(body, i)
		}
		if vEnd <= i || vEnd > len(body) {
			return "", "", 0, false
		}
		i = skipJSONSpace(body, vEnd)
		if i >= len(body) {
			return "", "", 0, false
		}
		if body[i] == ',' {
			i = skipJSONSpace(body, i+1)
			continue
		}
		if body[i] == '}' {
			return kind, text, i + 1, true
		}
		return "", "", 0, false
	}
}

func (p *titlePrompts) observe(r *http.Request, body []byte, m sessionMetadata, kind string, at time.Time) *TitleLink {
	if agentOf(r) != "codex" || !local(r) || callerOf(r).via != "" || m.Installation == "" || len(m.Installation) > 128 || m.Source == "subagent" || (kind != "" && !isTitleKind(kind)) {
		return nil
	}
	id := sessionOf(r.Header)
	if id == "" {
		return nil
	}
	scope := promptDigest(m.Installation)
	if scope == "" {
		return nil
	}
	if isTitleKind(kind) {
		if key := titlePromptDigest(body, true); key != "" {
			return &TitleLink{Scope: scope, Prompt: key}
		}
		return nil
	}
	p.Lock()
	key := scope + ":" + id
	if e := p.first[key]; e != nil {
		p.recent.MoveToBack(e)
		p.Unlock()
		return nil
	}
	p.Unlock()
	link := TitleLink{Scope: scope, Prompt: titlePromptDigest(body, false)}
	p.Lock()
	defer p.Unlock()
	// Another request for this chat may have arrived while its body was parsed.
	if e := p.first[key]; e != nil {
		p.recent.MoveToBack(e)
		return nil
	}
	if len(p.first) >= titlePromptLimit {
		e := p.recent.Front()
		old := e.Value.(titlePrompt)
		delete(p.first, old.Link.Scope+":"+old.Session)
		promptKey := old.Link.Scope + ":" + old.Link.Prompt
		candidates := p.byPrompt[promptKey]
		for i, candidate := range candidates {
			if candidate.Session == old.Session {
				candidates = append(candidates[:i], candidates[i+1:]...)
				break
			}
		}
		if len(candidates) == 0 {
			delete(p.byPrompt, promptKey)
		} else {
			p.byPrompt[promptKey] = candidates
		}
		p.recent.Remove(e)
	}
	if p.first == nil {
		p.first = make(map[string]*list.Element)
	}
	entry := titlePrompt{Session: id, Time: at, Link: link}
	p.first[key] = p.recent.PushBack(entry)
	if link.Prompt == "" {
		return nil
	}
	if p.byPrompt == nil {
		p.byPrompt = make(map[string][]titlePrompt)
	}
	p.byPrompt[scope+":"+link.Prompt] = append(p.byPrompt[scope+":"+link.Prompt], entry)
	return &link
}

func titleReplyDigest(body []byte, shape *titleShape) string {
	if !jsonread.ValidBytes(body) {
		completed := false
		readSSE(strings.NewReader(string(body)), func(_, data string) error {
			switch gjson.Get(data, "type").String() {
			case "response.completed":
				completed = true
			case "response.incomplete", "response.failed", "error":
				completed = false
			}
			return nil
		})
		if !completed {
			return ""
		}
	} else if status := topGet(body, "status").String(); status != "" && status != "completed" {
		return ""
	}
	res, err := compactReply(body)
	if err != nil || res.Error != nil {
		return ""
	}
	text := messageText(res)
	if shape != nil {
		text = titleJSON(text, *shape)
	} // exactly the title handed to Codex

	// A native reply must really contain the structured title Codex accepts.
	if !jsonread.Valid(text) {
		return ""
	}
	title := gjson.Get(text, "title")
	if title.Type != gjson.String {
		return ""
	}
	return sessions.CodexTitleDigest(title.String())
}

// ResolveTitleParents checks completed title replies against actual Codex name
// writes. It operates on copies for the GUI only, never on gateway routing.
// An explicit parent wins. Missing, conflicting or old evidence fails closed.
func (s *Server) ResolveTitleParents(rows []Route) []Route {
	needed := false
	for _, r := range rows {
		if isTitleKind(r.Kind) && r.TitleLink != nil {
			needed = true
			break
		}
	}
	if !needed {
		return rows
	}
	s.titlePrompts.Lock()
	first := []titlePrompt{}
	seen := map[string]bool{}
	for _, r := range rows {
		if !isTitleKind(r.Kind) || r.TitleLink == nil {
			continue
		}
		key := r.TitleLink.Scope + ":" + r.TitleLink.Prompt
		if !seen[key] {
			first = append(first, s.titlePrompts.byPrompt[key]...)
			seen[key] = true
		}
	}
	s.titlePrompts.Unlock()
	return resolveTitleParents(rows, first, sessions.CodexTitleRecipients)
}

func resolveTitleParents(rows []Route, first []titlePrompt, applications func([]string) map[string][]sessions.TitleApplication) []Route {
	out := clearInferredParents(rows)
	byPrompt := map[string]map[string]time.Time{}
	add := func(p titlePrompt) {
		if p.Link.Prompt == "" || p.Link.Scope == "" || p.Session == "" {
			return
		}
		key := p.Link.Scope + ":" + p.Link.Prompt
		if byPrompt[key] == nil {
			byPrompt[key] = map[string]time.Time{}
		}
		old, ok := byPrompt[key][p.Session]
		if !ok || p.Time.Before(old) {
			byPrompt[key][p.Session] = p.Time
		}
	}
	for _, p := range first {
		add(p)
	}
	for _, r := range rows {
		if r.Agent == "codex" && r.Kind == "" && r.TitleLink != nil {
			add(titlePrompt{r.Session, r.Time, *r.TitleLink})
		}
	}
	digests := map[string]bool{}
	for _, r := range out {
		if r.Agent != "codex" || !isTitleKind(r.Kind) || r.TitleLink == nil || r.TitleLink.Reply == "" || !r.Done || r.Status >= 400 || r.Error != "" {
			continue
		}
		digests[r.TitleLink.Reply] = true
	}
	if len(digests) == 0 {
		return out
	}
	want := make([]string, 0, len(digests))
	for digest := range digests {
		want = append(want, digest)
	}
	applied := applications(want)
	for i := range out {
		r := &out[i]
		if r.ParentSession != "" || r.Agent != "codex" || !isTitleKind(r.Kind) || r.TitleLink == nil || r.TitleLink.Reply == "" || !r.Done || r.Status >= 400 || r.Error != "" {
			continue
		}
		parent := ""
		// The name write must follow this request and promptly follow its reply.
		// Time is corroborating evidence, never the sole matching key.
		end := r.Time.Add(time.Duration(r.Millis)*time.Millisecond + 2*time.Minute)
		for id, writes := range applied {
			for _, a := range writes {
				if a.Digest != r.TitleLink.Reply || a.Updated.Before(r.Time) || a.Updated.After(end) {
					continue
				}
				if parent != "" && parent != id {
					parent = "!ambiguous"
					break
				}
				parent = id
				break
			}
			if parent == "!ambiguous" {
				break
			}
		}
		at, known := byPrompt[r.TitleLink.Scope+":"+r.TitleLink.Prompt][parent]
		if parent != "" && parent != "!ambiguous" && parent != r.Session && known && !at.After(end) {
			r.ParentSession, r.ParentMatched = parent, true
		}
	}
	return out
}

func clearInferredParents(rows []Route) []Route {
	out := append([]Route{}, rows...)
	for i := range out {
		if out[i].ParentMatched {
			out[i].ParentSession, out[i].ParentMatched = "", false
		}
	}
	return out
}
