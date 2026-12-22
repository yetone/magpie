package sessions

import (
	"bufio"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/dirent"
)

// Antigravity CLI's (agy's) calls (#2097, parkavenue9639: a call agy made
// without magpie was counted nowhere). Each conversation keeps a transcript
// of its steps in
// ~/.gemini/antigravity-cli/brain/<conversation id>/.system_generated/logs/transcript_full.jsonl,
// one JSON object a line. A model's step, as agy 1.2.16 writes it (tried in
// a sandbox against a fake Gemini endpoint):
//
//	{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE",
//	 "created_at":"2026-10-14T06:12:41Z","input_tokens":702,"cache_read_tokens":300,
//	 "output_tokens":9,"content":"…"}
//
// Those are the step's own counts: input_tokens is the prompt less what was
// read from the cache, and output_tokens holds the thoughts as well as the
// answer, as the gateway counts a Gemini reply. created_at is when the step
// began, to the second. A transcript an older agy wrote has the same lines
// without the token fields; they are left out, not counted as zero.
//
// A newer agy's step names the model the user picked, level and all, after
// created_at: "model":"gemini-4-neon-high" (all 162 model steps with tokens
// in this Mac's transcripts of 11-12 to 12-18, agy up to 1.6.1). That is
// the call's Requested, as Claude Code's identity note is (huipeng on
// Discord: Usage → Requests showed agy's own calls with an empty Requested
// and only Served, across 322 conversations whose every step named its
// model). A step that names none, as agy 1.2.16's above, leaves Requested
// empty. The step names no account.
//
// The model that served the step is in the conversation's database,
// conversations/<conversation id>.db beside brain/, the layout the
// Antigravity app keeps (antigravity_app.go: agy's language server is the
// app's): a step's metadata field 20.3 is its generator's gen_metadata idx,
// and the generator's field 1.19 the served model's id ("gemini-4-argon";
// agy 1.5.6's real rows on #3147 and #4805; this Mac's gemini-4-neon for a
// step that asked for gemini-4-neon-high). That is the call's Model, which
// the ledger reads as served. A generator also names the step it answered
// in its field 1.20, a list of {1 key, 2 value}: "last_step_index" n is
// step n+1, which stands when the step's own row can't be read. A call
// whose served model can't be read keeps none there (DvnT662 on X: Usage →
// Requests showed agy's own calls with no model), and is named by its
// Requested alone. The provider stays unknown. A step agy sent through
// magpie is the gateway's to count: usage's matcher pairs it with the
// gateway's record by its tokens and time (agy sends no session header).
//
// How long a step's call took, and how long to its first token, are its
// steps row's too (stepTimesOf; guyng35955 on X: Usage → Requests had no
// first-token time, duration or speed for agy's own calls). The
// transcript's created_at is to the second only.

// AgyDir is agy's data folder, ~/.gemini/antigravity-cli.
func AgyDir() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".gemini", "antigravity-cli")
}

// T3 Code (pingdotgg/t3code) runs agy for each Antigravity instance of
// its own, as an ACP server on the instance's Google sign-in:
// `agy acp --gemini-dir <profile> --app-data-dir antigravity-acp`, the
// profile being <T3 Code's folder>/userdata/providers/antigravity/<sha256
// of the instance id> (antigravityAuthSupport.ts), T3 Code's folder
// $T3CODE_HOME or ~/.t3 (dev in place of userdata for a T3 Code run from
// its dev server). agy writes each conversation there as it does in its own folder
// (agy 1.5.10 in a sandbox against a fake Gemini endpoint:
// brain/<id>/.system_generated/logs/transcript_full.jsonl and
// conversations/<id>.db under antigravity-acp), and its requests go to
// Google, not through magpie, so they are counted from those files
// (zzzkl on X: agy's calls in T3 Code weren't on Usage → Requests, a
// plain agy's were), and listed on Sessions, read only, so Memory reads
// what was said in them too (SSNQT on X: T3 Code's Antigravity chats
// never reached Memory).
func t3AgyDirs() []string {
	home, _ := os.UserHomeDir()
	return t3AgyDirsIn(appdir.T3Code(home))
}

// t3AgyDirsIn are the agy profiles in the T3 Code folder base.
func t3AgyDirsIn(base string) []string {
	var out []string
	for _, state := range []string{"userdata", "dev"} {
		root := filepath.Join(base, state, "providers", "antigravity")
		dirs, _ := os.ReadDir(root)
		for _, d := range dirs {
			if dirent.IsFolder(root, d) {
				out = append(out, filepath.Join(root, d.Name(), "antigravity-acp"))
			}
		}
	}
	return out
}

// agySource is an agy data folder the Sessions page lists: whether its
// conversations are read only, the prefix their ids take, and the folder
// the page names for it when not dir itself (one of Orca's chats' slots
// goes by the folder of them all, and one of T3 Code's profiles by the
// folder of its instances').
type agySource struct {
	dir, prefix, shown string
	readOnly           bool
}

// agySources are the folders whose conversations the Sessions page
// lists, and Memory reads: agy's own (AgyDir), the folder its ACP server
// keeps them in for an editor that asks for antigravity-acp (Android
// Studio's, #8355), each isolated account Cindy gives agy
// (cindyAgyDirs), each folder Orca runs agy in for its chats
// (orcaAgyDirs) and each profile T3 Code runs agy on (t3AgyDirs). All
// but agy's own are read only: their account state belongs to the app,
// and agy's usual --conversation would open its own folder. Cindy's are
// read only while Cindy's sessions are read too, as what is in them is
// Cindy's (cindyRan), and their ids take a prefix of the account's, as
// Cindy copies one conversation into several accounts. The others keep
// agy's own ids: Orca moves a conversation into the folder of the chat
// that resumes it, and finds it again by that id.
func agySources() []agySource {
	out := []agySource{{dir: AgyDir()}, {dir: agyAcpDir(), readOnly: true}}
	if Reads("cindy") {
		for _, d := range cindyAgyDirs() {
			out = append(out, agySource{dir: d, prefix: cindyAgyPrefix(d), readOnly: true})
		}
	}
	for _, d := range orcaAgyDirs() {
		out = append(out, agySource{dir: d, shown: orcaAgyShown(d), readOnly: true})
	}
	for _, d := range t3AgyDirs() {
		out = append(out, agySource{dir: d, shown: t3AgyShown(d), readOnly: true})
	}
	return out
}

// agyAcpDir is the folder agy's ACP server keeps conversations in for
// an editor that runs it with --app-data-dir antigravity-acp beside
// agy's own (Android Studio's Google Antigravity, #8355); `agy acp`'s
// own default is agy's folder.
func agyAcpDir() string { return filepath.Join(filepath.Dir(AgyDir()), "antigravity-acp") }

// t3AgyShown is the folder of T3 Code's Antigravity instances that the
// profile dir (<instance>/antigravity-acp) is in.
func t3AgyShown(dir string) string { return filepath.Dir(filepath.Dir(dir)) }

// agyDataDirs are the folders agy keeps conversations in on this
// computer, those of agySources.
func agyDataDirs() []string {
	src := agySources()
	out := make([]string, len(src))
	for i, s := range src {
		out[i] = s.dir
	}
	return out
}

// agyCallFiles are each conversation's transcript_full.jsonl, in every
// folder agy keeps them in (agyDataDirs). A file's size and time take in
// its conversation's database and write-ahead log, so a model agy writes
// there after the step is read still reads the calls again.
func agyCallFiles() []file {
	if !Reads("agy") {
		return nil
	}
	var out []file
	for _, src := range agySources() {
		fs := agyTranscripts(src.dir)
		if src.prefix != "" {
			for j := range fs {
				fs[j].key = "agy:" + src.prefix + strings.TrimPrefix(fs[j].key, "agy:")
			}
		}
		out = append(out, fs...)
	}
	for i := range out {
		agyCallStat(&out[i])
	}
	return out
}

// agyCallStat adds the transcript f's conversation database and its
// write-ahead log to f's size and time, as a call source.
func agyCallStat(f *file) {
	for _, p := range agyDBFiles(f.path) {
		if fi, err := os.Stat(p); err == nil {
			f.size += fi.Size()
			if fi.ModTime().After(f.mod.Time()) {
				f.mod = modOf(fi.ModTime())
			}
		}
	}
}

// agyConversationDB is the database of the conversation whose transcript
// is at transcript: <data folder>/conversations/<id>.db for
// <data folder>/brain/<id>/.system_generated/logs/transcript_full.jsonl.
func agyConversationDB(transcript string) string {
	conv := filepath.Dir(filepath.Dir(filepath.Dir(transcript)))
	return filepath.Join(filepath.Dir(filepath.Dir(conv)), "conversations", filepath.Base(conv)+".db")
}

// agyDBFiles are the database of transcript's conversation and its
// write-ahead log.
func agyDBFiles(transcript string) []string {
	db := agyConversationDB(transcript)
	return []string{db, db + "-wal"}
}

// agyStepModels is the model of each step of a conversation's database,
// by the step's index; nil when the database can't be read.
func agyStepModels(path string) map[int]string {
	models, _ := agyStepsOf(path)
	return models
}

// agyStepsOf is the model of each step of a conversation's database, and
// how long each step's model call took (stepTimesOf), by the step's index;
// nil when the database can't be read.
func agyStepsOf(path string) (map[int]string, map[int]stepTimes) {
	if _, err := os.Stat(path); err != nil {
		return nil, nil
	}
	db, done, err := openAppStore(path)
	if err != nil {
		return nil, nil
	}
	defer done()
	tx, err := db.BeginTx(context.Background(), &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, nil
	}
	defer tx.Rollback()
	out := map[int]string{}
	times := map[int]stepTimes{}
	gens := map[int64]string{}
	rows, err := tx.Query("SELECT idx, data FROM gen_metadata WHERE data IS NOT NULL")
	if err != nil {
		return nil, nil
	}
	for rows.Next() {
		var idx int64
		var b []byte
		if rows.Scan(&idx, &b) != nil {
			continue
		}
		m := agAppModel(b)
		if m == "" {
			continue
		}
		gens[idx] = m
		if step, ok := agyGenStep(b); ok {
			out[step] = m
		}
	}
	rows.Close()
	rows, err = tx.Query("SELECT idx, metadata FROM steps WHERE metadata IS NOT NULL")
	if err != nil {
		return out, times
	}
	defer rows.Close()
	for rows.Next() {
		var idx int64
		var b []byte
		if rows.Scan(&idx, &b) != nil {
			continue
		}
		// a step's place names its generator, generator 0 by leaving it
		// out (as antigravityRead reads it)
		var gen int64
		if pbWalk(b, func(num int, v uint64, d []byte) {
			if num == 20 && d != nil {
				_ = pbWalk(d, func(n int, v uint64, d []byte) {
					if n == 3 && d == nil {
						gen = int64(v)
					}
				})
			}
		}) != nil {
			continue
		}
		if m, ok := gens[gen]; ok {
			out[int(idx)] = m
		}
		if t := stepTimesOf(b); t.millis > 0 {
			times[int(idx)] = t
		}
	}
	return out, times
}

// agyGenStep is the step a generator answered: its "last_step_index" n,
// in field 1.20, is step n+1.
func agyGenStep(b []byte) (int, bool) {
	step, ok := 0, false
	_ = pbWalk(b, func(num int, v uint64, d []byte) {
		if num != 1 || d == nil {
			return
		}
		_ = pbWalk(d, func(n int, v uint64, d []byte) {
			if n != 20 || d == nil {
				return
			}
			var key, val string
			_ = pbWalk(d, func(n int, v uint64, d []byte) {
				switch {
				case d == nil:
				case n == 1:
					key = string(d)
				case n == 2:
					val = string(d)
				}
			})
			if key == "last_step_index" {
				if i, err := strconv.Atoi(strings.TrimSpace(val)); err == nil && i >= 0 {
					step, ok = i+1, true
				}
			}
		})
	})
	return step, ok
}

type agyStep struct {
	Step      *int   `json:"step_index"`
	Source    string `json:"source"`
	CreatedAt string `json:"created_at"`
	Model     string `json:"model"` // the model asked for; a newer agy's only
	Input     *int   `json:"input_tokens"`
	CacheRead *int   `json:"cache_read_tokens"`
	Output    *int   `json:"output_tokens"`
}

var agyTokens = []byte(`"output_tokens"`)

// readAgyCalls reads a transcript whole: agy may write a step's line again
// as it finishes, and a step is counted once by its index.
func readAgyCalls(f file) (*callFile, bool) {
	r, err := os.Open(f.path)
	if err != nil {
		return &callFile{Path: f.path, Agent: "agy"}, false
	}
	defer r.Close()
	st := &callFile{Agent: "agy", Path: f.path, Session: strings.TrimPrefix(f.key, "agy:")}
	at := map[int]int{} // a step's index → its call in st.Calls
	br := bufio.NewReaderSize(r, scanBuffer(r, 0))
	for {
		b, err := br.ReadBytes('\n')
		if err != nil && (!errors.Is(err, io.EOF) || len(bytes.TrimSpace(b)) == 0) {
			break
		}
		b = bytes.TrimSpace(b)
		if len(b) > 0 && len(b) <= maxLine && bytes.Contains(b, agyTokens) {
			var s agyStep
			if json.Unmarshal(b, &s) == nil {
				if c, ok := agyCall(st, s); ok {
					if i, seen := at[*s.Step]; seen {
						st.Calls[i] = c
					} else {
						at[*s.Step] = len(st.Calls)
						st.Calls = append(st.Calls, c)
					}
				}
			}
		}
		if err != nil {
			break
		}
	}
	if len(at) > 0 {
		models, times := agyStepsOf(agyConversationDB(f.path))
		for step, i := range at {
			if models != nil {
				st.Calls[i].Model = models[step]
			}
			t := times[step]
			st.Calls[i].TTFT, st.Calls[i].Millis = t.ttft, t.millis
		}
	}
	return st, true
}

// agyCall is a model's step as a call.
// agyLevels are the thinking levels agy writes after the id of the model
// a step asked for: gemini-4-neon-xhigh, gemini-4-hydrogen-low,
// claude-opus-5-5-high (this Mac's transcripts, agy up to 1.6.1, and
// huipeng's on Discord). agy's transcript has no effort field of its own.
var agyLevels = []string{"minimal", "low", "medium", "high", "xhigh", "max"}

// agyModelEffort splits the model a step asked for into the model and the
// level it was asked at, so Usage counts gemini-4-neon once whatever its
// level (huipeng on Discord: Usage → Overview → Models had a row for each
// of gemini-4-neon-xhigh, -high and -low), as it does Codex's and Claude
// Code's calls, whose effort is a field of its own. An id that ends in no
// level is itself with none.
func agyModelEffort(id string) (model, effort string) {
	for _, l := range agyLevels {
		if m, ok := strings.CutSuffix(id, "-"+l); ok && m != "" {
			return m, l
		}
	}
	return id, ""
}

func agyCall(st *callFile, s agyStep) (Call, bool) {
	if s.Source != "MODEL" || s.Step == nil || s.Input == nil || s.Output == nil {
		return Call{}, false
	}
	t, err := time.Parse(time.RFC3339, s.CreatedAt)
	if err != nil {
		return Call{}, false
	}
	model, effort := agyModelEffort(strings.TrimSpace(s.Model))
	c := Call{Agent: "agy", Time: t, Session: st.Session, File: st.Path, Requested: st.str(model), Effort: st.str(effort), Tokens: Tokens{Input: *s.Input, Output: *s.Output}}
	if s.CacheRead != nil {
		c.CacheRead = *s.CacheRead
	}
	if c.Tokens.zero() {
		return Call{}, false
	}
	c.Msg = st.str("agy:" + st.Session + ":" + strconv.Itoa(*s.Step))
	return c, true
}
