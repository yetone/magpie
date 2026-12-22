package browsermcp

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestArtifactPathsMapsPhase2Tools(t *testing.T) {
	toWin := func(p string) string {
		if strings.HasPrefix(p, "/home/u/") {
			return `\\wsl$\Ubuntu` + strings.ReplaceAll(p, "/", `\`)
		}
		return p
	}
	cases := []struct {
		name string
		tool string
		args map[string]any
		want string
	}{
		{
			name: "publish root and file_paths",
			tool: "publish_artifact",
			args: map[string]any{"root": "/home/u/proj", "file_paths": []string{"/home/u/proj/a.png"}},
			want: `\\wsl$\Ubuntu\home\u\proj\a.png`,
		},
		{
			name: "read out_dir",
			tool: "read_artifact",
			args: map[string]any{"id": "aaaaaaaaaaaaaaaaaaaaaaaaaa", "out_dir": "/home/u/out"},
			want: `\\wsl$\Ubuntu\home\u\out`,
		},
		{
			name: "data file_path and out_dir",
			tool: "artifact_data",
			args: map[string]any{"id": "aaaaaaaaaaaaaaaaaaaaaaaaaa", "action": "batch", "file_path": "/home/u/seed.json", "out_dir": "/home/u/dump"},
			want: `\\wsl$\Ubuntu\home\u\seed.json`,
		},
		{
			name: "check out_dir",
			tool: "artifact_check",
			args: map[string]any{"id": "aaaaaaaaaaaaaaaaaaaaaaaaaa", "action": "preview", "out_dir": "/home/u/shots"},
			want: `\\wsl$\Ubuntu\home\u\shots`,
		},
	}
	for _, tc := range cases {
		raw, _ := json.Marshal(map[string]any{
			"jsonrpc": "2.0", "id": 1, "method": "tools/call",
			"params": map[string]any{"name": tc.tool, "arguments": tc.args},
		})
		got := string(artifactPaths(raw, toWin))
		var parsed struct {
			Params struct {
				Arguments map[string]any `json:"arguments"`
			} `json:"params"`
		}
		if err := json.Unmarshal([]byte(got), &parsed); err != nil {
			t.Fatalf("%s: unmarshal: %v", tc.name, err)
		}
		pretty, _ := json.Marshal(parsed.Params.Arguments)
		if !strings.Contains(string(pretty), strings.ReplaceAll(tc.want, `\`, `\\`)) {
			t.Errorf("%s: got %s, want %q", tc.name, pretty, tc.want)
		}
	}
}
