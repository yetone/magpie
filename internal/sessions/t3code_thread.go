package sessions

import (
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/appdir"
)

// T3 Code (pingdotgg/t3code) names a thread by an id of its own, the one
// its "Copy thread ID" gives, and runs it in an agent's session under the
// agent's id, so `magpie sessions show` with a thread's id found nothing
// (target_current_ on X). Which session it is stands in its database,
// statev2.sqlite in userdata of its folder (dev for its dev server;
// ServerConfig's deriveServerPaths): the row of
// orchestration_v2_projection_provider_threads with its thread_id has the
// driver, and in payload_json the agent's own id, nativeThreadRef.nativeId
// (OrchestrationV2ProviderThread in its contracts). A thread handed from
// one agent to another has a row for each, and
// orchestration_v2_projection_threads names the one it is in now
// (active_provider_thread_id).

// t3Drivers are magpie's ids of the agents T3 Code calls otherwise
// (ProviderDriverKind in its contracts); the rest go by one id in both.
var t3Drivers = map[string]string{
	"claudeAgent":   "claude",
	"antigravity":   "agy",
	"githubCopilot": "copilot",
}

// ErrT3Unread: T3 Code's database is here and couldn't be looked in, so
// whether an id is a thread's of its own isn't known.
var ErrT3Unread = errors.New("couldn't look among T3 Code's threads")

// FindT3Thread is the session T3 Code runs its thread in. None is found
// for an id no T3 Code thread here has, or one that has no agent's
// session yet; what stops the look, or keeps the session from being
// shown, is the error.
func FindT3Thread(thread string) (Session, bool, error) {
	refs, err := t3ThreadSessions(thread)
	if err != nil || len(refs) == 0 {
		return Session{}, false, err
	}
	if len(refs) > 1 {
		return Session{}, false, fmt.Errorf("T3 Code's thread %s is in more than one session, name one (the first is the one it is in now): %s", thread, strings.Join(refs, ", "))
	}
	agent, id, _ := strings.Cut(refs[0], ":")
	if !Reads(agent) {
		return Session{}, false, fmt.Errorf("T3 Code's thread %s is %s: %w", thread, refs[0], ErrNotRead)
	}
	s, found := FindOne(agent, id)
	if !found {
		return Session{}, false, fmt.Errorf("T3 Code's thread %s is %s, and no such session is here", thread, refs[0])
	}
	return s, true, nil
}

// t3ThreadSessions are the sessions T3 Code ran thread in, each as
// agent:id, the one it is in now first. An error is a database of T3
// Code's that is here and couldn't be looked in, with none found in
// another. T3 Code's sessions turned off, or no agent's read at all
// (OwnOff), it isn't opened.
func t3ThreadSessions(thread string) ([]string, error) {
	if on, set := currentReads().Agents["t3code"]; thread == "" || ownOff() || set && !on {
		return nil, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, nil
	}
	var refs []string
	var failed error
	for _, state := range []string{"userdata", "dev"} {
		dir := filepath.Join(appdir.T3Code(home), state)
		db := filepath.Join(dir, "statev2.sqlite")
		_, err := os.Stat(db)
		if errors.Is(err, fs.ErrNotExist) {
			// before its V2 T3 Code kept its threads in another database, with
			// other tables; V2 copies them on its first start
			old := filepath.Join(dir, "state.sqlite")
			if _, err := os.Stat(old); err == nil {
				failed = errors.Join(failed, fmt.Errorf("%s is from before T3 Code V2, which magpie can't look in", old))
			}
			continue
		}
		var got []string
		if err == nil {
			got, err = t3ThreadIn(db, thread)
		}
		if err != nil {
			failed = errors.Join(failed, fmt.Errorf("%s: %w", db, err))
			continue
		}
		for _, ref := range got {
			if !slices.Contains(refs, ref) {
				refs = append(refs, ref)
			}
		}
	}
	if len(refs) > 0 || failed == nil {
		return refs, nil
	}
	return nil, fmt.Errorf("%w: %w", ErrT3Unread, failed)
}

// t3ThreadIn reads thread's sessions from T3 Code's database at path,
// writing nothing beside it (OpenUntouched). A session T3 Code keeps for
// a subagent of the thread (owner_node_id) is not the thread's, unless it
// has no other: a subagent's own thread.
func t3ThreadIn(path, thread string) ([]string, error) {
	db, done, err := OpenUntouched(path)
	if err != nil {
		return nil, err
	}
	defer done()
	rows, err := db.Query(`SELECT COALESCE(p.driver, p.provider), p.payload_json, p.owner_node_id
		FROM orchestration_v2_projection_provider_threads p
		LEFT JOIN orchestration_v2_projection_threads t ON t.thread_id = p.thread_id
		WHERE p.thread_id = ?
		ORDER BY COALESCE(p.provider_thread_id = t.active_provider_thread_id, 0) DESC, p.updated_at DESC`, thread)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var own, subs []string
	for rows.Next() {
		var driver, payload string
		var owner sql.NullString
		if err := rows.Scan(&driver, &payload, &owner); err != nil {
			return nil, err
		}
		ref := t3SessionRef(driver, gjson.Get(payload, "nativeThreadRef.nativeId").String())
		switch {
		case ref == "":
		case owner.String != "":
			subs = append(subs, ref)
		default:
			own = append(own, ref)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(own) == 0 {
		return subs, nil
	}
	return own, nil
}

// t3SessionRef is the session as magpie names it: the agent T3 Code's
// driver runs and the id native is there. Pi's is the path of its session
// file (packages/provider-pi's adapter), <when>_<id>.jsonl.
func t3SessionRef(driver, native string) string {
	if driver == "" || native == "" {
		return ""
	}
	if id := t3Drivers[driver]; id != "" {
		driver = id
	}
	if driver == "pi" && strings.HasSuffix(native, ".jsonl") {
		native = strings.TrimSuffix(native[strings.LastIndexAny(native, `/\`)+1:], ".jsonl")
		native = native[strings.LastIndex(native, "_")+1:]
	}
	return driver + ":" + native
}
