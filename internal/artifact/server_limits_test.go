package artifact

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

// serverPage publishes a page with the server capability, and its reducer
// if it has one.
func serverPage(t *testing.T, reducer string) (*Artifact, Viewer) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	p := Publish{
		Title: "Synced", Page: []byte("<h1>Synced</h1>"),
		Capabilities: map[string]json.RawMessage{"server": json.RawMessage(`{}`)},
	}
	if reducer != "" {
		p.Capabilities["server"] = json.RawMessage(`{"entry":"_server.js"}`)
		p.Files = map[string][]byte{"_server.js": []byte(reducer)}
	}
	a, err := PublishPage(p)
	if err != nil {
		t.Fatal(err)
	}
	who, err := LocalViewer()
	if err != nil {
		t.Fatal(err)
	}
	return a, who
}

const endlessReducer = `module.exports = { reduce(st, op) { if (op.key === "hang") for (;;) {} st[op.key] = op.value; return st } }`

// A reducer that doesn't end holds up nothing but its own page's syncs: the
// store, which every artifact goes through, is free while it runs.
func TestServerReducerHoldsNoStore(t *testing.T) {
	a, who := serverPage(t, endlessReducer)
	ctx, cancel := context.WithCancel(context.Background())
	ended := make(chan error, 1)
	go func() {
		_, err := SyncServerOps(ctx, a.ID, 0, 0, []ServerOp{{ID: "1", Key: "hang", Value: 1}}, who)
		ended <- err
	}()
	// it runs once it has one of the places scripts run in
	for len(vmTurns) == 0 {
		select {
		case err := <-ended:
			t.Fatalf("the sync ended before its reducer ran: %v", err)
		case <-time.After(time.Millisecond):
		}
	}
	free := make(chan error, 1)
	go func() {
		_, err := PutServerFile(a.ID, 0, "a.txt", "", "written meanwhile")
		if err == nil {
			_, err = PublishPage(Publish{Title: "Another", Page: []byte("<p>another")})
		}
		free <- err
	}()
	select {
	case err := <-free:
		if err != nil {
			t.Fatal(err)
		}
	case <-ended:
		t.Fatal("the store waited for the reducer to end")
	}
	cancel()
	if err := <-ended; err == nil {
		t.Fatal("a reducer that never ends made a state")
	}
	s, err := GetServerState(a.ID, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.State) != 0 || s.Files["a.txt"].Text != "written meanwhile" {
		t.Fatalf("state %v, files %v", s.State, s.Files)
	}
}

// What changes while the reducer runs isn't lost: the ops are applied to it.
func TestServerSyncKeepsWhatChangedMeanwhile(t *testing.T) {
	a, who := serverPage(t, "")
	s, err := readServer(a.ID, "artifact")
	if err != nil {
		t.Fatal(err)
	}
	was := s.Seq
	if _, err := applyServerOps(s, []ServerOp{{ID: "1", Key: "a", Value: 1}}, who); err != nil {
		t.Fatal(err)
	}
	if _, err := PutServerFile(a.ID, 0, "a.txt", "", "kept"); err != nil {
		t.Fatal(err)
	}
	if ok, err := writeServerOver(a.ID, was, s); err != nil || ok {
		t.Fatalf("written over a newer state: %v, %v", ok, err)
	}
	done := make(chan error, 8)
	for i := range 8 {
		go func() {
			_, err := SyncServerOps(context.Background(), a.ID, 0, 0, []ServerOp{{ID: fmt.Sprint("k", i), Key: fmt.Sprint("k", i), Value: i}}, who)
			done <- err
		}()
	}
	for range 8 {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	got, err := GetServerState(a.ID, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.State) != 8 || got.Files["a.txt"].Text != "kept" || got.Seq != 9 {
		t.Fatalf("seq %d, state %v, files %v", got.Seq, got.State, got.Files)
	}
	if len(serverTurns) != 0 {
		t.Fatalf("turns left behind: %v", serverTurns)
	}
}

func isQuota(err error) bool {
	var e *DBError
	return errors.As(err, &e) && e.Code == "quota_exceeded"
}

func TestServerStateHasATotal(t *testing.T) {
	a, who := serverPage(t, "")
	mib := strings.Repeat("v", 1000<<10)
	set := func(id, key string, v any) error {
		_, err := SyncServerOps(context.Background(), a.ID, 0, 1<<40, []ServerOp{{ID: id, Key: key, Value: v}}, who)
		return err
	}
	n := 0
	for ; n < 20; n++ {
		if err := set(fmt.Sprint("s", n), fmt.Sprint("k", n), mib); err != nil {
			if !isQuota(err) || !strings.HasPrefix(err.Error(), "quota_exceeded: ") {
				t.Fatalf("refused with %v", err)
			}
			break
		}
	}
	if n != 8 {
		t.Fatalf("%d values of 1000 KiB kept", n)
	}
	// a file is counted with them, and refused for what it is
	if _, err := PutServerFile(a.ID, 0, "a.txt", "", strings.Repeat("f", 250<<10)); !isQuota(err) {
		t.Fatalf("a file over the total: %v", err)
	}
	fi, err := os.Stat(serverStatePath(a.ID))
	if err != nil {
		t.Fatal(err)
	}
	if fi.Size() > maxServerBytes+maxServerJournalBytes+1<<10 {
		t.Fatalf("server.json is %d bytes", fi.Size())
	}
	// what makes it smaller is taken
	if err := set("d", "k0", ""); err != nil {
		t.Fatal(err)
	}
	if err := set("again", "k0", mib); err != nil {
		t.Fatal(err)
	}

	long := strings.Repeat("x", maxServerTextLen+1)
	_, err = SyncServerOps(context.Background(), a.ID, 0, 0, []ServerOp{{ID: "t", Kind: "text", Key: "t", TextOp: &ServerTextOp{Set: &long}}}, who)
	if !isQuota(err) {
		t.Fatalf("a text over its size: %v", err)
	}
}

// "Clear stored data" clears what a page synced too, and is offered for it.
func TestClearDataClearsServerState(t *testing.T) {
	a, who := serverPage(t, "")
	if st, err := StorageStats(a.ID); err != nil || st.DBBytes != 0 {
		t.Fatalf("stats before: %+v, %v", st, err)
	}
	if _, err := SyncServerOps(context.Background(), a.ID, 0, 0, []ServerOp{{ID: "1", Key: "k", Value: "a secret note"}}, who); err != nil {
		t.Fatal(err)
	}
	if _, err := PutServerFile(a.ID, 0, "a.txt", "", "a secret file"); err != nil {
		t.Fatal(err)
	}
	if st, err := StorageStats(a.ID); err != nil || st.DBBytes == 0 {
		t.Fatalf("stats: %+v, %v", st, err)
	}
	seqs, stop := WatchServer(a.ID)
	defer stop()
	if err := ClearData(a.ID); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(serverStatePath(a.ID))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "secret") || strings.Contains(string(b), who.ID) {
		t.Fatalf("still kept: %s", b)
	}
	if st, err := StorageStats(a.ID); err != nil || st.DBBytes != 0 {
		t.Fatalf("stats after: %+v, %v", st, err)
	}
	if seq := <-seqs; seq != 3 {
		t.Fatalf("an open page was told of seq %d", seq)
	}
	// one that can't be read is cleared too
	if err := os.WriteFile(serverStatePath(a.ID), []byte(`{"state": {"k": "a secret`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := ClearData(a.ID); err != nil {
		t.Fatal(err)
	}
	if s, err := GetServerState(a.ID, 0, 0); err != nil || len(s.State) != 0 {
		t.Fatalf("%+v, %v", s, err)
	}
}

func TestScriptsOfArtifactsAreBounded(t *testing.T) {
	for range cap(vmTurns) {
		vmTurns <- struct{}{}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, _, err := runMoeJSAsync(ctx, `__epResolve(1)`, nil)
	for range cap(vmTurns) {
		<-vmTurns
	}
	if err == nil || !strings.Contains(err.Error(), "too many scripts") {
		t.Fatalf("one more than there are places: %v", err)
	}
	if v, _, err := runMoeJSAsync(context.Background(), `__epResolve(1)`, nil); err != nil || fmt.Sprint(v) != "1" {
		t.Fatalf("with a place: %v, %v", v, err)
	}

	a, who := serverPage(t, "//"+strings.Repeat("x", maxHandlerSize)+"\nmodule.exports = (st) => st")
	_, err = SyncServerOps(context.Background(), a.ID, 0, 0, []ServerOp{{ID: "1", Key: "k", Value: 1}}, who)
	if err == nil || !strings.Contains(err.Error(), "at most 1 MiB") {
		t.Fatalf("a reducer over its size: %v", err)
	}
}
