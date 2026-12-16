package proc

import (
	"encoding/binary"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// guiExe reports whether the program at path is a Windows program of the
// GUI subsystem (IMAGE_SUBSYSTEM_WINDOWS_GUI in its PE header), or a
// .cmd/.bat batch wrapper that launches such a GUI .exe without setting
// ELECTRON_RUN_AS_NODE=1.
//
// OpenCode's desktop app is OpenCode.exe in
// %LOCALAPPDATA%\Programs\ai.opencode.desktop, an Electron program; with
// that folder on PATH, Windows' case-blind search finds it as opencode,
// and magpie's version check put OpenCode's window up at every start and
// after each update (saint carol on Discord). DeepSeek Harness ships a
// dsh.cmd wrapper that launches DeepSeek Harness.exe without
// ELECTRON_RUN_AS_NODE=1, which popped up its Electron window every
// version poll (haihao2333 on Discord). Console CLIs, npm/bun/scoop
// shims running node.exe, and Electron CLI wrappers that set
// ELECTRON_RUN_AS_NODE=1 (VS Code, Cursor, Antigravity) are allowed.
func guiExe(path string) bool {
	if path == "" {
		return false
	}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".cmd", ".bat":
		return guiBatch(path)
	}
	return guiPEFile(path)
}

func guiPEFile(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	var b [4096]byte
	n, _ := io.ReadFull(f, b[:])
	return guiPE(b[:n])
}

const maxBatchInspect = 16 << 10

// guiBatch reports whether a Windows .cmd/.bat script launches a GUI PE
// executable without setting ELECTRON_RUN_AS_NODE=1.
func guiBatch(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxBatchInspect))
	if err != nil || len(b) == 0 {
		return false
	}
	dir := filepath.Dir(path)
	lines := strings.Split(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n")
	vars := map[string]string{}
	var candidates []string

	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "@") {
			line = strings.TrimSpace(line[1:])
		}
		low := strings.ToLower(line)
		if low == "rem" || strings.HasPrefix(low, "rem ") || strings.HasPrefix(low, "rem\t") || strings.HasPrefix(low, "::") {
			continue
		}
		if name, val, ok := parseBatchSet(line); ok {
			if strings.EqualFold(name, "ELECTRON_RUN_AS_NODE") && strings.TrimSpace(val) == "1" {
				return false
			}
			expanded := expandBatchVars(val, dir, vars)
			vars[strings.ToLower(name)] = expanded
			if strings.HasSuffix(strings.ToLower(expanded), ".exe") {
				candidates = append(candidates, expanded)
			}
			continue
		}
		for _, tok := range batchTokens(line) {
			expanded := expandBatchVars(tok, dir, vars)
			if strings.HasSuffix(strings.ToLower(expanded), ".exe") {
				candidates = append(candidates, expanded)
			}
		}
	}

	for _, cand := range candidates {
		if resolved := resolveBatchExe(dir, cand); resolved != "" && guiPEFile(resolved) {
			return true
		}
	}
	return false
}

// parseBatchSet parses `set VAR=VAL` or `set "VAR=VAL"` lines.
func parseBatchSet(line string) (name, val string, ok bool) {
	if len(line) < 4 || !strings.EqualFold(line[:3], "set") || (line[3] != ' ' && line[3] != '\t') {
		return "", "", false
	}
	rest := strings.TrimSpace(line[4:])
	if strings.HasPrefix(rest, "/") {
		return "", "", false
	}
	if strings.HasPrefix(rest, `"`) {
		if end := strings.LastIndexByte(rest, '"'); end > 0 {
			rest = rest[1:end]
		}
	}
	k, v, hasEq := strings.Cut(rest, "=")
	k = strings.TrimSpace(k)
	if !hasEq || k == "" || strings.ContainsAny(k, " \t\"") {
		return "", "", false
	}
	return k, strings.Trim(strings.TrimSpace(v), `"`), true
}

// batchTokens splits a batch line into quoted strings and unquoted words.
func batchTokens(line string) []string {
	var out []string
	i := 0
	for i < len(line) {
		for i < len(line) && (line[i] == ' ' || line[i] == '\t') {
			i++
		}
		if i >= len(line) {
			break
		}
		if line[i] == '"' {
			start := i + 1
			i++
			for i < len(line) && line[i] != '"' {
				i++
			}
			out = append(out, line[start:i])
			if i < len(line) {
				i++
			}
		} else {
			start := i
			for i < len(line) && line[i] != ' ' && line[i] != '\t' && line[i] != '"' {
				i++
			}
			out = append(out, line[start:i])
		}
	}
	return out
}

// expandBatchVars substitutes %~dp0, %dp0%, and %VAR% references using
// vars defined earlier in the script or the current process environment.
func expandBatchVars(s, dir string, vars map[string]string) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		if s[i] != '%' {
			b.WriteByte(s[i])
			i++
			continue
		}
		if i+5 <= len(s) && strings.EqualFold(s[i:i+5], "%~dp0") {
			b.WriteString(dir)
			b.WriteByte('/')
			i += 5
			continue
		}
		end := strings.IndexByte(s[i+1:], '%')
		if end < 0 {
			b.WriteByte(s[i])
			i++
			continue
		}
		key := s[i+1 : i+1+end]
		low := strings.ToLower(key)
		switch {
		case low == "dp0":
			b.WriteString(dir)
			b.WriteByte('/')
		case vars[low] != "":
			b.WriteString(vars[low])
		default:
			if ev := os.Getenv(key); ev != "" {
				b.WriteString(ev)
			} else {
				b.WriteString(s[i : i+2+end])
			}
		}
		i += end + 2
	}
	return b.String()
}

func resolveBatchExe(dir, cand string) string {
	if strings.Contains(cand, "%") {
		return ""
	}
	norm := strings.ReplaceAll(cand, `\`, "/")
	if !filepath.IsAbs(norm) && !(len(norm) >= 2 && norm[1] == ':') {
		norm = filepath.Join(dir, filepath.FromSlash(norm))
	} else {
		norm = filepath.FromSlash(norm)
	}
	return filepath.Clean(norm)
}

const peSubsystemGUI = 2

// guiPE reads the subsystem from a PE image's first bytes: DOS header,
// PE signature at e_lfanew, the 20-byte COFF header, then the optional
// header, whose Subsystem is at 68 in PE32 and PE32+ alike.
func guiPE(b []byte) bool {
	if len(b) < 0x40 || b[0] != 'M' || b[1] != 'Z' {
		return false
	}
	pe := int(binary.LittleEndian.Uint32(b[0x3c:]))
	opt := pe + 4 + 20
	if pe < 0x40 || opt+70 > len(b) || string(b[pe:pe+4]) != "PE\x00\x00" {
		return false
	}
	if magic := binary.LittleEndian.Uint16(b[opt:]); magic != 0x10b && magic != 0x20b {
		return false
	}
	return binary.LittleEndian.Uint16(b[opt+68:]) == peSubsystemGUI
}
