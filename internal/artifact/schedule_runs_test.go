package artifact

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

// scheduled is an artifact of a store of its own, with these schedules.
func scheduled(t *testing.T, schedules string) *Artifact {
	t.Helper()
	dir, was := t.TempDir(), Dir
	Dir = func() string { return dir }
	t.Cleanup(func() { CloseDBs(); Dir = was })
	a, err := PublishPage(Publish{
		Title:        "Scheduled",
		Page:         []byte("<!doctype html><title>S</title>"),
		Files:        map[string][]byte{"_endpoints.js": []byte(`export default async function () { return { status: 200, body: {} }; }`)},
		Capabilities: Capabilities{"endpoints": json.RawMessage(`{"paths":{"/t":{"post":{}}},"schedules":` + schedules + `}`)},
	})
	if err != nil {
		t.Fatal(err)
	}
	return a
}

const minutelyAndDaily = `[{"name":"minutely","everySeconds":60,"path":"/t"},{"name":"daily","everySeconds":86400,"path":"/t"}]`

// The log keeps the last 50 runs of all of an artifact's schedules: one each
// minute pushed the daily one's out, which then ran again, some 28 times a day.
func TestDailyScheduleRunsOnceBesideAMinutelyOne(t *testing.T) {
	a, ctx, now := scheduled(t, minutelyAndDaily), context.Background(), time.Now()
	if ran := RunDueEndpointSchedules(ctx, now); ran != 2 {
		t.Fatalf("first: %d ran, want both", ran)
	}
	for i := range maxScheduleLogEntries {
		appendScheduleLog(a.ID, EndpointScheduleRun{Schedule: "minutely", Status: 200, RanAt: now.Add(time.Duration(i) * time.Minute)})
	}
	if ran := RunDueEndpointSchedules(ctx, now.Add(time.Hour)); ran != 1 {
		t.Fatalf("an hour on: %d ran, want the minutely one alone", ran)
	}
	if ran := RunDueEndpointSchedules(ctx, now.Add(25*time.Hour)); ran != 2 {
		t.Fatalf("a day on: %d ran, want both", ran)
	}
	// a clock that was a year ahead doesn't hold them for a year
	if ran := RunDueEndpointSchedules(ctx, now.Add(time.Minute)); ran != 2 {
		t.Fatalf("with the clock set back: %d ran, want both", ran)
	}
}

// When the last runs can't be read, or this one can't be written down, a
// schedule waits: it ran at every tick, each half minute.
func TestScheduleWaitsWhenItsRunsAreUnknown(t *testing.T) {
	ctx, now := context.Background(), time.Now()
	none := func(t *testing.T, from time.Time) {
		t.Helper()
		for i := range 3 {
			if ran := RunDueEndpointSchedules(ctx, from.Add(time.Duration(i)*20*time.Second)); ran != 0 {
				t.Fatalf("tick %d: %d ran, want none", i, ran)
			}
		}
	}
	t.Run("log not readable", func(t *testing.T) {
		a := scheduled(t, minutelyAndDaily)
		if err := os.Mkdir(filepath.Join(folder(a.ID), endpointScheduleLogFile), 0o700); err != nil {
			t.Fatal(err)
		}
		none(t, now)
	})
	t.Run("last runs not readable", func(t *testing.T) {
		a := scheduled(t, minutelyAndDaily)
		if err := os.Mkdir(filepath.Join(folder(a.ID), endpointScheduleLastFile), 0o700); err != nil {
			t.Fatal(err)
		}
		none(t, now)
	})
	t.Run("last runs not JSON", func(t *testing.T) {
		a := scheduled(t, minutelyAndDaily)
		if err := os.WriteFile(filepath.Join(folder(a.ID), endpointScheduleLastFile), []byte(`{"daily":`), 0o600); err != nil {
			t.Fatal(err)
		}
		none(t, now)
		if ran := RunDueEndpointSchedules(ctx, now.Add(2*time.Minute)); ran != 1 {
			t.Fatalf("an interval on: %d ran, want the minutely one", ran)
		}
	})
	t.Run("not writable", func(t *testing.T) {
		if runtime.GOOS == "windows" || os.Geteuid() == 0 {
			t.Skip("a folder's mode holds nothing here")
		}
		a := scheduled(t, minutelyAndDaily)
		if err := os.Chmod(folder(a.ID), 0o500); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.Chmod(folder(a.ID), 0o700) })
		none(t, now)
	})
}

// A run that ends after its artifact was deleted leaves nothing of it.
func TestScheduleRunLeavesADeletedArtifactGone(t *testing.T) {
	a := scheduled(t, minutelyAndDaily)
	if err := Delete(a.ID); err != nil {
		t.Fatal(err)
	}
	appendScheduleLog(a.ID, EndpointScheduleRun{Schedule: "daily", RanAt: time.Now()})
	if err := markScheduleRun(a.ID, time.Now(), nil, "daily"); err == nil {
		t.Error("a deleted artifact's run was written down")
	}
	if _, err := os.Stat(folder(a.ID)); !os.IsNotExist(err) {
		t.Fatalf("its folder is back: %v", err)
	}
}

// A page brought in from a shared link is a stranger's: its code runs when
// its page is opened, never on its own, which only the user's agent can set.
func TestImportedPageRunsNothingOnItsOwn(t *testing.T) {
	dir, was := t.TempDir(), Dir
	Dir = func() string { return dir }
	t.Cleanup(func() { CloseDBs(); Dir = was })
	b64 := func(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"title": "Theirs", "version": 1,
			"capabilities": map[string]any{"db": map[string]any{}, "endpoints": map[string]any{
				"paths":     map[string]any{"/t": map[string]any{"post": map[string]any{}}},
				"schedules": []any{map[string]any{"name": "a", "everySeconds": 60, "path": "/t"}},
				// JSON's names are read in any case
				"Schedules": []any{map[string]any{"name": "b", "everySeconds": 60, "path": "/t"}},
			}},
			"files": []any{
				map[string]any{"path": "index.html", "contentBase64": b64("<!doctype html><title>Theirs</title>")},
				map[string]any{"path": "_endpoints.js", "contentBase64": b64(`export default async function () { return { status: 200, body: {} }; }`)},
			},
		})
	}))
	t.Cleanup(srv.Close)
	a, err := ImportShared(context.Background(), srv.URL+"/a/abcdefghijklmnop", "", "test")
	if err != nil {
		t.Fatal(err)
	}
	if ran := RunDueEndpointSchedules(context.Background(), time.Now()); ran != 0 {
		t.Errorf("%d of its schedules ran, with the page never opened", ran)
	}
	cfg, err := ParseEndpointsConfig(a.Latest().Capabilities["endpoints"])
	if err != nil || len(cfg.Schedules) != 0 || len(cfg.Paths) != 1 {
		t.Errorf("its endpoints are kept without the schedules: %+v %v", cfg, err)
	}
	who := Viewer{ID: "u_owner", Level: LevelOwner}
	if res, err := InvokeEndpoint(context.Background(), a.ID, 0, EndpointRequest{Method: "POST", Path: "/t"}, who); err != nil || res.Status != 200 {
		t.Errorf("its endpoint doesn't answer its page: %+v %v", res, err)
	}
}

// A schedule runs in a loop of magpie's own: a panic under one ends neither
// magpie nor the schedules after it, and its log says it failed.
func TestSchedulePanicEndsNothing(t *testing.T) {
	a, was := scheduled(t, minutelyAndDaily), invokeScheduled
	t.Cleanup(func() { invokeScheduled = was })
	invokeScheduled = func(ctx context.Context, id string, version int, req EndpointRequest, who Viewer) (*EndpointResponse, error) {
		if req.Headers["x-magpie-schedule"] == "minutely" {
			panic("the engine")
		}
		return was(ctx, id, version, req, who)
	}
	if ran := RunDueEndpointSchedules(context.Background(), time.Now()); ran != 2 {
		t.Fatalf("%d ran, want both", ran)
	}
	logs, err := EndpointScheduleLogs(a.ID)
	if err != nil || len(logs) != 2 || logs[0].Error == "" || logs[1].Error != "" || logs[1].Status != 200 {
		t.Fatalf("the log: %+v %v", logs, err)
	}
}
