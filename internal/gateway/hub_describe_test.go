package gateway

import (
	"fmt"
	"strings"
	"testing"
)

// However many servers and tools there are, the instructions stay within
// hubSayMax with the tail whole, and every server magpie knows anything
// of is named on a line of its own.
func TestHubAboutBounded(t *testing.T) {
	const tail = "The tools of every MCP server in magpie's Library, each named <server>__<tool>."
	for _, n := range []int{1, 3, 12, 40} {
		for _, tools := range []int{0, 2, 30, 200} {
			ss := make([]HubServer, n)
			for i := range ss {
				ss[i] = HubServer{Name: fmt.Sprintf("srv%02d", i), About: strings.Repeat("Reads and writes things for you. ", 6), Known: true}
				for j := range tools {
					ss[i].Tools = append(ss[i].Tools, HubToolNote{Name: fmt.Sprintf("tool_%03d", j), About: strings.Repeat("word ", 60)})
				}
			}
			say := hubAbout(ss, "This router: Los Angeles.", tail)
			if l := runeLen(say); l > hubSayMax {
				t.Errorf("%d servers × %d tools: %d characters", n, tools, l)
			}
			if !strings.HasSuffix(say, tail) {
				t.Errorf("%d servers × %d tools: the tail is cut:\n%s", n, tools, say)
			}
			if n <= 12 {
				for _, s := range ss {
					if !strings.Contains(say, "\n- "+s.Name) {
						t.Errorf("%d servers × %d tools: %s has no line:\n%s", n, tools, s.Name, say)
					}
				}
			}
		}
	}
}

// A server's line names its tools with the first clause of each; a
// router's "[name] " before a description is left out, and a server
// magpie knows nothing of has no line.
func TestHubServerLine(t *testing.T) {
	s := HubServer{Name: "la", Title: "Magpie MCP hub · Los Angeles", Tools: []HubToolNote{
		{Name: "fetch__fetch", About: "[Los Angeles] Fetches a URL, and more."},
		{Name: "x", About: ""},
	}}
	if got, want := hubServerLine(s, 1000), "- la (Magpie MCP hub · Los Angeles): Tools: la__fetch__fetch (Fetches a URL), __x."; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if got := hubServerLine(HubServer{Name: "bare"}, 1000); got != "" {
		t.Errorf("a server known by name only has a line: %q", got)
	}
	if got := hubServerLine(s, 30); runeLen(got) > 30 {
		t.Errorf("%q is over 30", got)
	}
}

// What a server is for, cut where a sentence of it ends, ends once: a
// model was told "kept in Magpie.. Tools: …".
func TestHubServerLineCutAtASentence(t *testing.T) {
	s := HubServer{Name: "notes", About: "Keeps notes. Finds them: by word, by day; by tag. Saves new ones too, each with its day.", Tools: []HubToolNote{{Name: "search"}, {Name: "save"}, {Name: "list_all_the_notes_of_a_day"}}}
	seen := map[string]bool{}
	for room := 40; room < 200; room++ {
		line := hubServerLine(s, room)
		if strings.Contains(line, "..") || strings.Contains(line, ":.") || strings.Contains(line, ";.") {
			t.Errorf("room %d: %q", room, line)
		}
		about, _, _ := strings.Cut(strings.TrimPrefix(line, "- notes: "), " Tools:")
		seen[about] = true
	}
	for _, want := range []string{"Keeps notes.", "Keeps notes. Finds them.", "Keeps notes. Finds them: by word, by day."} {
		if !seen[want] {
			t.Errorf("no room cut it to %q: %v", want, seen)
		}
	}
}

// A server's line names its first tool whole, as it is called, and the
// others by their part of that name, which with the server's part before
// it is theirs: told "magpie-memory … Tools: memory_search", a model in an
// agent's code mode called tools["magpie-memory"].memory_search, which no
// one gives (cheez_ai on X). However short the line is cut, each name in it
// leads to a tool that is listed, and call_tool and run_code take it as it
// is written. A title that only spells the name another way isn't said.
func TestHubServerLineNamesToolsAsCalled(t *testing.T) {
	mem := HubServer{Name: "magpie-memory", Title: "Magpie Memory", About: "Memory shared by every agent.", Tools: []HubToolNote{
		{Name: "memory_search"}, {Name: "memory_save", About: "Saves a memory. Ask first."}, {Name: "memory_forget"}, {Name: "memory_context"}}}
	if got, want := hubServerLine(mem, 1000), "- magpie-memory: Memory shared by every agent. Tools: magpie-memory__memory_search, __memory_save (Saves a memory), __memory_forget, __memory_context."; got != want {
		t.Errorf("got  %q\nwant %q", got, want)
	}

	withHub(t, &fakeHub{on: true})
	long := strings.Repeat("a-long-server-name-", 4)
	for _, s := range []HubServer{mem, {Name: "my server.v2", Tools: []HubToolNote{{Name: "a.b"}, {Name: "c d"}, {Name: "e"}}},
		{Name: "exa", Tools: []HubToolNote{{Name: strings.Repeat("x", 80)}, {Name: strings.Repeat("y", 80)}}},
		{Name: long, Tools: []HubToolNote{{Name: "one"}}}} {
		var raw []HubTool
		for _, n := range s.Tools {
			raw = append(raw, HubTool{Server: s.Name, Tool: n.Name})
		}
		ts := hubNamed(raw)
		for room := 40; room < 400; room += 20 {
			line := hubServerLine(s, room)
			_, said, ok := strings.Cut(strings.TrimSuffix(line, "."), "Tools: ")
			if !ok {
				continue
			}
			said, _, _ = strings.Cut(said, ", and ")
			for i, n := range strings.Split(said, ", ") {
				n, _, _ = strings.Cut(n, " (")
				if i == 0 && n != ts[0].name {
					t.Errorf("room %d: the first tool isn't named whole in %q, want %q", room, line, ts[0].name)
				}
				if whole := unsafeToolChars.ReplaceAllString(s.Name, "-") + n; i > 0 && whole != ts[i].name {
					t.Errorf("room %d: %q in %q isn't the end of %q", room, n, line, ts[i].name)
				}
				if got, ok := hubCallNamed(t.Context(), ts, "", n); !ok || got.name != ts[i].name {
					t.Errorf("room %d: %q calls %q (%v), want %q", room, n, got.name, ok, ts[i].name)
				}
			}
		}
	}
}

// Another magpie's first line keeps each server's words in brackets, so
// its clause isn't cut inside them.
func TestHubClauseBrackets(t *testing.T) {
	for in, want := range map[string]string{
		"Tools of fetch (Fetch a page, as Markdown), time.": "Tools of fetch (Fetch a page, as Markdown)",
		"Search [docs: all of them]. Then more.":            "Search [docs: all of them]",
		"Plain words, then more":                            "Plain words",
	} {
		if got := hubClause(in); got != want {
			t.Errorf("hubClause(%q) = %q, want %q", in, got, want)
		}
	}
}

// Another magpie's router says "Tools of a (…), b." of itself; the first
// line names it with what follows, not "Tools of" twice.
func TestHubLineOfARouter(t *testing.T) {
	got := HubLine([]HubServer{{Name: "la", About: "Tools of notes (Notes the team keeps), time."}})
	if want := "Tools of la (notes (Notes the team keeps))."; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
