package sessions

import (
	"database/sql"
	"encoding/json"
	"sort"
	"strings"
	"sync"
)

// ZCode's calls: the same OpenCode tables its reader uses (zcode.go), one
// call per assistant message, with the AI SDK's tokens — input with the
// cache in it, output with the reasoning. A message's model is read the way
// the tables hold it: modelID, or model.id under a message written by a newer
// ZCode, and the provider the reply came from beside it. The rows are read
// here rather than taken from the session summary, because the summary counts
// a reply once however many of its lines carry it, while each assistant
// message is a call of its own.
//
// As with dsh, the Sessions page read these all along and the usage ledger
// did not, so ZCode's tokens never reached the Usage page.
//
// A reply through magpie's gateway is left out here as OpenCode's is
// (ocGatewayProvider): ZCode records the provider it was told to use, and
// the route magpie writes says "magpie", so unlike dsh's this one is a
// provider id magpie itself chose and can be trusted to mean the gateway.
// A provider the user added by hand at the gateway's address is the gateway
// too, by its address (zcodeGateway, calls_zcode_gateway.go).

// zcCallList is the last listing of ZCode's database, kept while the
// database and its WAL are as they were. Its lock is the one ocCallList
// uses: callSources runs on more than one read at a time, and two of them
// finding the stamp changed would write this at once.
var zcCallList struct {
	sync.Mutex
	stamp string
	files []file
}

// zcodeCallFiles are ZCode's sessions as call sources.
func zcodeCallFiles() []file {
	if !Reads("zcode") {
		return nil
	}
	path := zcodeDB()
	if !fileExists(path) {
		return nil
	}
	stamp := ocStamp(path)
	zcCallList.Lock()
	defer zcCallList.Unlock()
	if stamp != "" && stamp == zcCallList.stamp {
		return append([]file(nil), zcCallList.files...)
	}
	var out []file
	withOCCallDB(path, func(db *sql.DB) {
		out = openCodeDBFilesIn("zcode", path, db, "COUNT(m.id) + COALESCE(SUM(m.time_updated), 0)")
	})
	for i := range out {
		out[i].w().oc = nil // the handle is not kept; a read opens it again
	}
	zcCallList.stamp, zcCallList.files = stamp, out
	return append([]file(nil), out...)
}

// readZCodeCalls reads a session's calls whole, as readOpenCodeCalls does.
// ZCode is OpenCode's tables with a title source of its own, so its store is
// zcDB: the model id is modelId or the older modelID, and its tokens the AI
// SDK's.
func readZCodeCalls(f file) (*callFile, bool) {
	st := &callFile{Agent: "zcode", Path: f.path, Session: strings.TrimPrefix(f.key, "zcode:")}
	i := strings.LastIndex(f.path, "#")
	if i < 0 {
		return st, false
	}
	path, sid := f.path[:i], f.path[i+1:]
	var info ocInfo
	var msgs [][]byte
	var copies []bool
	if !withOCCallDB(path, func(db *sql.DB) {
		var store ocStore = zcDB{ocDB{db}}
		if ocHasTable(db, "session_v2") {
			var n int
			if db.QueryRow(`SELECT COUNT(*) FROM session_v2 WHERE id = ?`, sid).Scan(&n) == nil && n > 0 {
				store = ocV2DB{db}
			}
		}
		info, _ = store.info(sid)
		msgs = store.messages(sid)
		// a copy of a message still in the database (zcDB.copied): the
		// original's session counts its call. Marked by row, not by id: a
		// row's id is in its own column and not in its data, so every
		// message here reads with an empty ID, and one copy marked by id
		// left out the whole session, a fork's own replies too (Sky,
		// skyhuang1994: a fork's 11,409 calls of its own, 3.49B tokens).
		copies = make([]bool, len(msgs))
		if z, ok := store.(zcDB); ok {
			for i, b := range msgs {
				var m ocMessage
				if json.Unmarshal(b, &m) == nil && m.Role == "assistant" && z.copied(m) {
					copies[i] = true
				}
			}
		}
	}) {
		return st, false
	}
	if st.Session == "" {
		st.Session = info.ID
	}
	// one reading of ZCode's provider files for the whole session, not one
	// a message: just after one was written each look reads it whole
	gateway := zcodeGatewayIDs()
	for i, b := range msgs {
		var m ocMessage
		if json.Unmarshal(b, &m) != nil || m.Role != "assistant" || zcodeGatewayIn(gateway, m.ProviderID) || copies[i] {
			continue
		}
		if c, ok := ocCall(st, m, info.Directory); ok {
			c.Agent = "zcode"
			// a request names its session without the prefix the database
			// gives it (zcodeBareID), and a call is paired with the
			// gateway's record of it by that session: under sess_… none was,
			// and a call magpie had routed was counted again as a local
			// session's (nori_tsukiji on X)
			c.Session = zcodeBareID(c.Session)
			st.Calls = append(st.Calls, c)
		}
	}
	sort.SliceStable(st.Calls, func(i, j int) bool {
		if !st.Calls[i].Time.Equal(st.Calls[j].Time) {
			return st.Calls[i].Time.Before(st.Calls[j].Time)
		}
		return st.Calls[i].Msg < st.Calls[j].Msg
	})
	return st, true
}
