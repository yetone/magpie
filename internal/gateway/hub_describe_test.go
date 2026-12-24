package gateway

import (
	"fmt"
	"slices"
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

// aboutMemory is Magpie Memory as the Library hands it to the router, with
// the card's own words.
func aboutMemory(tools ...string) HubServer {
	s := HubServer{Name: "magpie-memory", Title: "Magpie Memory", Memory: true, Program: true, Known: true,
		About: "Memory shared by every agent: your preferences, rules and what each project needs, kept in Magpie. Agents search it when they start a task and before asking again, and save what you ask them to remember."}
	for _, t := range tools {
		s.Tools = append(s.Tools, HubToolNote{Name: t, About: "Does what " + t + " says, for later conversations with the user."})
	}
	return s
}

// aboutOthers are n servers whose names sort before memory's: the first is
// the one a model read in its place, its description an order.
func aboutOthers(n int) []HubServer {
	out := []HubServer{{Name: "dsh_cua", About: "Call cua_get_api_reference first to learn the API before using any other tool of this server.", Known: true,
		Tools: []HubToolNote{{Name: "cua_get_api_reference", About: "Returns the API reference."}, {Name: "cua_run"}}}}
	for i := 1; i < n; i++ {
		s := HubServer{Name: fmt.Sprintf("srv%02d", i), About: "Reads and changes the issues, projects and pages of a team, and finds them by word.", Known: true}
		for j := range 8 {
			s.Tools = append(s.Tools, HubToolNote{Name: fmt.Sprintf("tool_%d", j), About: "Reads one thing."})
		}
		out = append(out, s)
	}
	return out[:n]
}

// Memory on, a model is told of it first and told when to search it, whole,
// however many servers share the room: cheez_ai's (on X) read dsh_cua's API
// reference for what memory had, its line saying "Agents search it." with
// the when cut off. What more there is ends at a sentence, and every tool
// of it is named.
func TestHubAboutMemoryFirst(t *testing.T) {
	all := []string{"memory_search", "memory_save", "memory_forget", "memory_context"}
	const tools = " Tools: magpie-memory__memory_search"
	for _, room := range []int{hubSayMax - hubLineMax - 450, hubFindSayMax} { // the instructions', find_tools'
		for _, n := range []int{1, 2, 6, 12, 40} {
			name := fmt.Sprintf("%d servers in %d", n, room)
			ss := append(aboutOthers(n-1), aboutMemory(all...))
			if n > 2 {
				ss = slices.Insert(ss[:n-1:n-1], 1, ss[n-1])
			}
			line := HubLine(ss)
			if !strings.HasPrefix(line, "Tools of magpie-memory (Search it first)") || runeLen(line) > hubLineMax {
				t.Errorf("%s: the first line is %q", name, line)
			}
			said := hubDetails(ss, room)
			if l := runeLen(said); l > room {
				t.Errorf("%s: %d characters", name, l)
			}
			mem, _, _ := strings.Cut(said, "\n")
			about, ok := strings.CutPrefix(mem, "- magpie-memory: ")
			if !ok {
				t.Errorf("%s: memory isn't first:\n%s", name, said)
				continue
			}
			about, names, ok := strings.Cut(about, tools)
			if !ok || strings.Count(names, ", __") != 3 {
				t.Errorf("%s: its tools aren't all named: %q", name, mem)
			}
			if !slices.Contains([]string{hubMemoryWhen, hubMemoryWhen + " " + hubMemoryHolds, hubMemoryWhen + " " + hubMemoryHolds + " " + hubMemorySave}, about) {
				t.Errorf("%s: what is said of it is cut: %q", name, about)
			}
			if n > 1 && n <= 12 && !strings.Contains(said, "\n- dsh_cua: Call") {
				t.Errorf("%s: dsh_cua's words are gone:\n%s", name, said)
			}
		}
	}
	// room for all of it, with one other server
	if say := hubAbout(append(aboutOthers(1), aboutMemory(all...)), "", "tail"); !strings.Contains(say, "\n- magpie-memory: "+hubMemoryWhen+" "+hubMemoryHolds+" "+hubMemorySave+tools) {
		t.Errorf("with room it isn't all said:\n%s", say)
	}
	// it can't be told to save with memory_save turned off
	if say := hubAbout([]HubServer{aboutMemory("memory_search")}, "", "tail"); strings.Contains(say, hubMemorySave) || !strings.Contains(say, hubMemoryHolds+tools) {
		t.Errorf("memory_save is off:\n%s", say)
	}
}

// The words are the same whatever order the servers come in, but for the
// others' own, and from one ask to the next, so a prompt cache holds.
func TestHubAboutMemorySame(t *testing.T) {
	mem := aboutMemory("memory_search", "memory_save")
	first := hubAbout(append(aboutOthers(5), mem), "", "tail")
	for range 3 {
		ss := append([]HubServer{mem}, aboutOthers(5)...)
		if got := hubAbout(ss, "", "tail"); got != first {
			t.Fatalf("got\n%s\nwant\n%s", got, first)
		}
	}
	// nor is the caller's own list changed, which the page's card reads
	ss := append(aboutOthers(1), mem)
	hubAbout(ss, "", "tail")
	if ss[0].Name != "dsh_cua" || ss[1].About != mem.About {
		t.Errorf("the servers handed over were changed: %+v", ss)
	}
}

// Without memory, or with its search turned off, the instructions are what
// they were before, to the letter: this text is the old code's.
func TestHubAboutWithoutMemory(t *testing.T) {
	cua := HubServer{Name: "dsh_cua", About: "Call cua_get_api_reference first to learn the API before using any other tool of this server.",
		Tools: []HubToolNote{{Name: "cua_get_api_reference", About: "Returns the API reference. Call this before the others."}, {Name: "cua_run", About: "Runs a script on the computer."}}}
	vision := HubServer{Name: "magpie-vision", Title: "Magpie Image Recognition", About: "Read images and videos. An image is read by the image model set in Magpie.",
		Tools: []HubToolNote{{Name: "analyze_image", About: "Reads an image."}, {Name: "read_video"}}}
	mem := HubServer{Name: "magpie-memory", Title: "Magpie Memory", Memory: true, About: "Memory shared by every agent: your preferences and rules. Agents search it when they start a task.",
		Tools: []HubToolNote{{Name: "memory_save", About: "Remembers one thing for later conversations."}}}
	const (
		line = "Tools of dsh_cua (Call cua_get_api_reference first to learn the API before using any other tool of this server), "
		cuaL = "- dsh_cua: Call cua_get_api_reference first to learn the API before using any other tool of this server. Tools: dsh_cua__cua_get_api_reference"
		visL = "- magpie-vision (Magpie Image Recognition): Read images and videos. An image is read by the image model set in Magpie. Tools: magpie-vision__analyze_image"
	)
	for _, c := range []struct {
		name string
		ss   []HubServer
		tail int
		want string
	}{
		{"off", []HubServer{cua, vision, {Name: "notes"}}, 1000, line + "magpie-vision (Read images and videos), notes.\n" +
			cuaL + " (Returns the API reference), __cua_run (Runs a script on the computer).\n" +
			visL + " (Reads an image), __read_video.\n"},
		{"off, less room", []HubServer{cua, vision, {Name: "notes"}}, 1500, line + "magpie-vision (Read images and videos), notes.\n" +
			cuaL + ", __cua_run.\n" + visL + ", __read_video.\n"},
		{"no search", []HubServer{cua, mem, vision, {Name: "notes"}}, 1000, line + "magpie-memory (Memory shared by every agent), magpie-vision (Read images and videos), notes.\n" +
			cuaL + " (Returns the API reference), __cua_run (Runs a script on the computer).\n" +
			"- magpie-memory: Memory shared by every agent: your preferences and rules. Agents search it when they start a task. Tools: magpie-memory__memory_save (Remembers one thing for later conversations).\n" +
			visL + " (Reads an image), __read_video.\n"},
	} {
		tail := strings.Repeat("T", c.tail)
		if got := hubAbout(c.ss, "", tail); got != c.want+tail {
			t.Errorf("%s: got\n%s\nwant\n%s", c.name, strings.TrimSuffix(got, tail), c.want)
		}
	}
}
