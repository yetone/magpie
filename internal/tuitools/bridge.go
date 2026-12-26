package tuitools

import (
	"bufio"
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/appdir"
)

// Call is a tool call the agent made, held until it is answered.
type Call struct {
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
}

// Result answers a Call. Content is the MCP result's content: a string is
// one text block; anything else goes as given (a list of MCP content
// blocks). Tools, when set, replace the tools offered before the agent is
// given the result, as a ToolSearch that loaded one mid-turn needs.
type Result struct {
	ID      string          `json:"id"`
	Content json.RawMessage `json:"content"`
	IsError bool            `json:"isError,omitempty"`
	Tools   json.RawMessage `json:"tools,omitempty"`
}

// listedPoll is how often a Bridge looks for the file the tool server
// writes once the agent listed its tools.
var listedPoll = 25 * time.Millisecond

// Bridge is the far end of RunMCP's callback for a run that no gateway
// holds: it listens on loopback, under a path no one else knows, and hands
// each call to OnCall, holding the tool server's request until Answer is
// given the call's id. Its files (the callback's address, the tools, the
// listed mark) sit in a folder of its own, 0700, gone with Close.
type Bridge struct {
	dir    string
	token  string
	ln     net.Listener
	onCall func(Call)
	onDrop func(id string)
	listed chan struct{}
	closed chan struct{}

	mu      sync.Mutex
	waiting map[string]chan callbackResponse
	conns   map[net.Conn]struct{}
	serving sync.WaitGroup
	ended   bool
	once    sync.Once
}

// NewBridge starts a bridge offering tools (MCP tools: name, description,
// inputSchema). onCall is told each call the agent makes, onDrop each call
// the agent gave up waiting for (its tool server gone); both are called on
// goroutines of their own.
func NewBridge(tools json.RawMessage, onCall func(Call), onDrop func(id string)) (*Bridge, error) {
	if err := checkTools(tools); err != nil {
		return nil, err
	}
	var tok [24]byte
	if err := randomBytes(tok[:]); err != nil {
		return nil, err
	}
	dir, err := appdir.MkdirTemp("", "tui-tools-")
	if err != nil {
		return nil, err
	}
	b := &Bridge{
		dir:     dir,
		token:   hex.EncodeToString(tok[:]),
		onCall:  onCall,
		onDrop:  onDrop,
		listed:  make(chan struct{}),
		closed:  make(chan struct{}),
		waiting: map[string]chan callbackResponse{},
		conns:   map[net.Conn]struct{}{},
	}
	fail := func(err error) (*Bridge, error) {
		os.RemoveAll(dir)
		return nil, err
	}
	if err := os.WriteFile(b.toolsFile(), tools, 0o600); err != nil {
		return fail(err)
	}
	b.ln, err = net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return fail(err)
	}
	url := fmt.Sprintf("http://%s/%s", b.ln.Addr(), b.token)
	if err := os.WriteFile(b.callbackFile(), []byte(url), 0o600); err != nil {
		b.ln.Close()
		return fail(err)
	}
	go b.accept()
	go b.watchListed()
	return b, nil
}

func checkTools(tools json.RawMessage) error {
	var list []tool
	if err := json.Unmarshal(tools, &list); err != nil {
		return fmt.Errorf("tools: %w", err)
	}
	for _, t := range list {
		if t.Name == "" {
			return errors.New("tools: a tool without a name")
		}
	}
	return nil
}

func (b *Bridge) toolsFile() string    { return filepath.Join(b.dir, "tools.json") }
func (b *Bridge) callbackFile() string { return filepath.Join(b.dir, "callback") }
func (b *Bridge) listedFile() string   { return filepath.Join(b.dir, "listed") }

// Args are the tool server's arguments after exe: Command, then its files.
// The token is in the callback's file, never on a command line.
func (b *Bridge) Args() []string {
	return []string{Command, b.callbackFile(), b.toolsFile(), b.listedFile()}
}

// Listed is closed once the agent has listed the tools: a message sent
// before then may find none of them.
func (b *Bridge) Listed() <-chan struct{} { return b.listed }

func (b *Bridge) watchListed() {
	t := time.NewTicker(listedPoll)
	defer t.Stop()
	for {
		if _, err := os.Stat(b.listedFile()); err == nil {
			close(b.listed)
			return
		}
		select {
		case <-t.C:
		case <-b.closed:
			return
		}
	}
}

// headerWait is how long a connection has to send its request's header.
const headerWait = 10 * time.Second

func (b *Bridge) accept() {
	pause := 5 * time.Millisecond
	for {
		c, err := b.ln.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			// out of files, say: try again, as net/http's server does
			select {
			case <-time.After(pause):
			case <-b.closed:
				return
			}
			pause = min(2*pause, time.Second)
			continue
		}
		pause = 5 * time.Millisecond
		b.mu.Lock()
		if b.ended {
			b.mu.Unlock()
			c.Close()
			continue
		}
		b.conns[c] = struct{}{}
		b.serving.Add(1)
		b.mu.Unlock()
		go func() {
			defer func() {
				c.Close()
				b.mu.Lock()
				delete(b.conns, c)
				b.mu.Unlock()
				b.serving.Done()
			}()
			b.serve(c)
		}()
	}
}

// serve answers a connection's one request: a tool call, POSTed to the
// token's path, held until it is answered, the caller hangs up or the
// bridge closes.
func (b *Bridge) serve(c net.Conn) {
	req, err := readRequest(c, bufio.NewReader(c), headerWait, func(method, path string) bool {
		return method == "POST" && sameSecret(path, "/"+b.token)
	})
	if errors.Is(err, errNotHere) {
		_ = writeAnswer(c, 404, textPlain, []byte("404 page not found\n"))
		return
	}
	if err != nil {
		_ = writeAnswer(c, 400, textPlain, []byte("400 Bad Request\n"))
		return
	}
	var call callbackRequest
	if err := json.NewDecoder(bytes.NewReader(req.body)).Decode(&call); err != nil || call.Name == "" {
		_ = writeAnswer(c, 400, textPlain, []byte("not a tool call\n"))
		return
	}
	if call.ToolCallID == "" {
		call.ToolCallID = newCallID()
	}
	answer := make(chan callbackResponse, 1)
	b.mu.Lock()
	if b.ended {
		b.mu.Unlock()
		_ = writeAnswer(c, 503, textPlain, []byte("the run ended\n"))
		return
	}
	if _, dup := b.waiting[call.ToolCallID]; dup {
		call.ToolCallID = newCallID()
	}
	id := call.ToolCallID
	b.waiting[id] = answer
	b.mu.Unlock()
	args := call.Arguments
	if len(args) == 0 {
		args = json.RawMessage("{}")
	}
	// the caller sends nothing more: a read ends when it hangs up (its
	// tool server gone), or when the answer was written and c closed
	gone := make(chan struct{})
	go func() {
		var buf [512]byte
		for {
			if _, err := c.Read(buf[:]); err != nil {
				close(gone)
				return
			}
		}
	}()
	go b.onCall(Call{ID: id, Name: call.Name, Arguments: args})
	select {
	case res := <-answer:
		body, _ := json.Marshal(res)
		_ = writeAnswer(c, 200, "application/json", append(body, '\n'))
	case <-gone:
		if b.drop(id) && b.onDrop != nil {
			go b.onDrop(id)
		}
	case <-b.closed:
		_ = writeAnswer(c, 503, textPlain, []byte("the run ended\n"))
	}
}

// drop forgets a call no one waits for; false when it was answered.
func (b *Bridge) drop(id string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	_, ok := b.waiting[id]
	delete(b.waiting, id)
	return ok
}

// Answer gives the agent a call's result.
func (b *Bridge) Answer(r Result) error {
	res := callbackResponse{IsError: r.IsError}
	var text string
	switch {
	case len(r.Content) == 0 || string(r.Content) == "null":
		res.Content = []map[string]any{{"type": "text", "text": ""}}
	case json.Unmarshal(r.Content, &text) == nil:
		res.Content = []map[string]any{{"type": "text", "text": text}}
	default:
		res.Content = r.Content
	}
	if len(r.Tools) > 0 {
		if err := checkTools(r.Tools); err != nil {
			return err
		}
		if err := json.Unmarshal(r.Tools, &res.Tools); err != nil {
			return err
		}
		// a tool server started again later reads them too
		if err := os.WriteFile(b.toolsFile(), r.Tools, 0o600); err != nil {
			return err
		}
	}
	b.mu.Lock()
	answer, ok := b.waiting[r.ID]
	delete(b.waiting, r.ID)
	b.mu.Unlock()
	if !ok {
		return fmt.Errorf("no call %q is waiting", r.ID)
	}
	answer <- res
	return nil
}

// Close ends the bridge: calls still held are refused, and its files go.
// A nil Bridge has nothing to close.
func (b *Bridge) Close() {
	if b == nil {
		return
	}
	b.once.Do(func() {
		b.mu.Lock()
		b.ended = true
		b.mu.Unlock()
		close(b.closed)
		b.ln.Close()
		// held calls are answered (closed, above); a second for them to go
		served := make(chan struct{})
		go func() { b.serving.Wait(); close(served) }()
		select {
		case <-served:
		case <-time.After(time.Second):
		}
		b.mu.Lock()
		for c := range b.conns {
			c.Close()
		}
		b.mu.Unlock()
		os.RemoveAll(b.dir)
	})
}

// sameSecret says whether a and b are equal, in a time that depends on
// their length only.
func sameSecret(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	var d byte
	for i := 0; i < len(a); i++ {
		d |= a[i] ^ b[i]
	}
	return d == 0
}
