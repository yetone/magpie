package tuitools

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"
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
	srv    *http.Server
	onCall func(Call)
	onDrop func(id string)
	listed chan struct{}
	closed chan struct{}

	mu      sync.Mutex
	waiting map[string]chan callbackResponse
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
	dir, err := os.MkdirTemp("", "magpie-tools-")
	if err != nil {
		return nil, err
	}
	var tok [24]byte
	_, _ = rand.Read(tok[:])
	b := &Bridge{
		dir:     dir,
		token:   hex.EncodeToString(tok[:]),
		onCall:  onCall,
		onDrop:  onDrop,
		listed:  make(chan struct{}),
		closed:  make(chan struct{}),
		waiting: map[string]chan callbackResponse{},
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
	b.srv = &http.Server{Handler: http.HandlerFunc(b.serve), ReadHeaderTimeout: 10 * time.Second}
	go b.srv.Serve(b.ln)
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

func (b *Bridge) serve(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost || subtle.ConstantTimeCompare([]byte(r.URL.Path), []byte("/"+b.token)) != 1 {
		http.NotFound(w, r)
		return
	}
	var req callbackRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 32<<20)).Decode(&req); err != nil || req.Name == "" {
		http.Error(w, "not a tool call", http.StatusBadRequest)
		return
	}
	if req.ToolCallID == "" {
		req.ToolCallID = newCallID()
	}
	answer := make(chan callbackResponse, 1)
	b.mu.Lock()
	if b.ended {
		b.mu.Unlock()
		http.Error(w, "the run ended", http.StatusServiceUnavailable)
		return
	}
	if _, dup := b.waiting[req.ToolCallID]; dup {
		req.ToolCallID = newCallID()
	}
	id := req.ToolCallID
	b.waiting[id] = answer
	b.mu.Unlock()
	args := req.Arguments
	if len(args) == 0 {
		args = json.RawMessage("{}")
	}
	go b.onCall(Call{ID: id, Name: req.Name, Arguments: args})
	select {
	case res := <-answer:
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(res)
	case <-r.Context().Done():
		if b.drop(id) && b.onDrop != nil {
			go b.onDrop(id)
		}
	case <-b.closed:
		http.Error(w, "the run ended", http.StatusServiceUnavailable)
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
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		_ = b.srv.Shutdown(ctx)
		cancel()
		_ = b.srv.Close()
		os.RemoveAll(b.dir)
	})
}
