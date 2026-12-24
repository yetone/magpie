//go:build darwin || linux

package tuihelper

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
	"github.com/yetone/magpie/internal/tuitools"
)

// fakeAgentEnv makes the test binary an agent with an MCP client: it
// starts the tool server the variable names ({"command", "args"}), lists
// its tools, and calls "read" with each line typed to it.
const fakeAgentEnv = "TUIHELPER_FAKE_AGENT"

func TestMain(m *testing.M) {
	testenv.Offline()
	// the tool server the helper names is this binary, as it is magpie's
	if len(os.Args) > 1 && os.Args[1] == tuitools.Command {
		if err := tuitools.RunMCP(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	if spec := os.Getenv(fakeAgentEnv); spec != "" {
		if err := fakeAgent(spec); err != nil {
			fmt.Println("fake agent:", err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func fakeAgent(spec string) error {
	var s mcpServer
	if err := json.Unmarshal([]byte(spec), &s); err != nil {
		return err
	}
	cmd := exec.Command(s.Command, s.Args...)
	in, _ := cmd.StdinPipe()
	outR, _ := cmd.StdoutPipe()
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		return err
	}
	defer cmd.Process.Kill()
	rpc := bufio.NewScanner(outR)
	rpc.Buffer(make([]byte, 64<<10), 16<<20)
	id := 0
	ask := func(method string, params any) (map[string]any, error) {
		id++
		b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params})
		if _, err := in.Write(append(b, '\n')); err != nil {
			return nil, err
		}
		for rpc.Scan() {
			var m map[string]any
			if json.Unmarshal(rpc.Bytes(), &m) == nil && m["id"] == float64(id) {
				return m, nil
			}
		}
		return nil, fmt.Errorf("the tool server ended")
	}
	if _, err := ask("initialize", map[string]any{}); err != nil {
		return err
	}
	list, err := ask("tools/list", map[string]any{})
	if err != nil {
		return err
	}
	tools, _ := list["result"].(map[string]any)["tools"].([]any)
	fmt.Printf("ready with %d tools\n", len(tools))
	typed := bufio.NewScanner(os.Stdin)
	for typed.Scan() {
		res, err := ask("tools/call", map[string]any{"name": "read", "arguments": map[string]any{"path": strings.TrimSpace(typed.Text())}})
		if err != nil {
			return err
		}
		if e, ok := res["error"]; ok {
			fmt.Printf("call failed %v\n", e)
			continue
		}
		r := res["result"].(map[string]any)
		text := r["content"].([]any)[0].(map[string]any)["text"]
		fmt.Printf("got [%v] error=%v\n", text, r["isError"])
	}
	return nil
}
