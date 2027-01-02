package artifact

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"maps"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/beat"
	"github.com/yetone/magpie/internal/edit"
)

// EndpointScheduleRun records one execution of a declarative endpoint schedule.
type EndpointScheduleRun struct {
	Schedule   string    `json:"schedule"`
	Method     string    `json:"method"`
	Path       string    `json:"path"`
	Status     int       `json:"status,omitempty"`
	Error      string    `json:"error,omitempty"`
	RanAt      time.Time `json:"ranAt"`
	DurationMs int64     `json:"durationMs"`
}

const (
	endpointScheduleLogFile  = "endpoint_schedules.json"
	endpointScheduleLastFile = "endpoint_schedules_last.json"
	maxScheduleLogEntries    = 50
)

var (
	scheduleLogMu  sync.Mutex
	scheduleLastMu sync.Mutex // held over a read and write of the last runs, never while a schedule runs
)

func scheduleLogPath(id string) string {
	return filepath.Join(folder(id), endpointScheduleLogFile)
}

// EndpointScheduleLogs returns recent schedule run entries for artifact id.
func EndpointScheduleLogs(id string) ([]EndpointScheduleRun, error) {
	scheduleLogMu.Lock()
	defer scheduleLogMu.Unlock()
	b, err := os.ReadFile(scheduleLogPath(id))
	if err != nil {
		if os.IsNotExist(err) {
			return []EndpointScheduleRun{}, nil
		}
		return nil, err
	}
	var out []EndpointScheduleRun
	if err := json.Unmarshal(b, &out); err != nil {
		return []EndpointScheduleRun{}, nil
	}
	return out, nil
}

func appendScheduleLog(id string, run EndpointScheduleRun) {
	scheduleLogMu.Lock()
	defer scheduleLogMu.Unlock()
	var list []EndpointScheduleRun
	if b, err := os.ReadFile(scheduleLogPath(id)); err == nil {
		_ = json.Unmarshal(b, &list)
	}
	list = append(list, run)
	if len(list) > maxScheduleLogEntries {
		list = list[len(list)-maxScheduleLogEntries:]
	}
	if b, err := json.MarshalIndent(list, "", "  "); err == nil {
		_ = writeSchedule(id, endpointScheduleLogFile, b)
	}
}

// writeSchedule writes one of the schedules' files of artifact id, unless it
// was deleted meanwhile: a run that ends after that must not make its folder
// anew.
func writeSchedule(id, name string, b []byte) error {
	if _, err := os.Stat(filepath.Join(folder(id), metaName)); err != nil {
		return err
	}
	return edit.WriteAtomic(filepath.Join(folder(id), name), b)
}

// errScheduleLast is a record of last runs that is there and isn't JSON.
var errScheduleLast = errors.New("the schedules' last runs don't read")

// scheduleLast is when each of artifact id's schedules last began, apart
// from the log: the log keeps the newest runs of all of them, so one run
// each minute would push a daily one's out and have it run again. Before the
// file is there, it is what the log says.
func scheduleLast(id string) (map[string]time.Time, error) {
	last := map[string]time.Time{}
	b, err := os.ReadFile(filepath.Join(folder(id), endpointScheduleLastFile))
	if errors.Is(err, fs.ErrNotExist) {
		logs, err := EndpointScheduleLogs(id)
		for _, r := range logs {
			if r.RanAt.After(last[r.Schedule]) {
				last[r.Schedule] = r.RanAt
			}
		}
		return last, err
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, &last); err != nil {
		return nil, fmt.Errorf("%w: %v", errScheduleLast, err)
	}
	return last, nil
}

// markScheduleRun writes down that the schedules named began at. What was
// there is kept, but for the names keep (nil: all) refuses; a record that
// isn't JSON is begun anew, and one that can't be read is left alone.
func markScheduleRun(id string, at time.Time, keep func(name string) bool, names ...string) error {
	scheduleLastMu.Lock()
	defer scheduleLastMu.Unlock()
	last, err := scheduleLast(id)
	if err != nil && !errors.Is(err, errScheduleLast) {
		return err
	}
	if last == nil {
		last = map[string]time.Time{}
	}
	if keep != nil {
		maps.DeleteFunc(last, func(name string, _ time.Time) bool { return !keep(name) })
	}
	for _, n := range names {
		last[n] = at.UTC()
	}
	b, err := json.Marshal(last)
	if err != nil {
		return err
	}
	return writeSchedule(id, endpointScheduleLastFile, b)
}

// RunEndpointSchedule executes one named schedule declared under
// capabilities.endpoints.schedules inside the isolated moejs sandbox and
// persists the execution outcome. The schedule's next run on its own is an
// interval from now.
func RunEndpointSchedule(ctx context.Context, id string, version int, scheduleName string, who Viewer) (*EndpointScheduleRun, *EndpointResponse, error) {
	a, err := Get(id)
	if err != nil {
		return nil, nil, err
	}
	v := a.Version(version)
	if v == nil {
		return nil, nil, ErrNotFound
	}
	raw, ok := v.Capabilities["endpoints"]
	if !ok {
		return nil, nil, errors.New("not_granted: artifact does not declare endpoints")
	}
	cfg, err := ParseEndpointsConfig(raw)
	if err != nil {
		return nil, nil, err
	}
	var target *EndpointSchedule
	for i := range cfg.Schedules {
		if cfg.Schedules[i].Name == scheduleName {
			target = &cfg.Schedules[i]
			break
		}
	}
	if target == nil {
		return nil, nil, fmt.Errorf("invalid_request: no schedule named %q", scheduleName)
	}
	_ = markScheduleRun(a.ID, time.Now(), nil, target.Name)
	return runSchedule(ctx, a.ID, v.N, target, who)
}

// invokeScheduled is InvokeEndpoint; a var for tests.
var invokeScheduled = InvokeEndpoint

// invokeGuarded is invokeScheduled with a Go panic as its error. A page's
// own request has net/http over it; a schedule runs in a loop of magpie's,
// where a fault of the script engine would end the whole gateway, again at
// each interval.
func invokeGuarded(ctx context.Context, id string, version int, req EndpointRequest, who Viewer) (res *EndpointResponse, err error) {
	defer func() {
		if x := recover(); x != nil {
			log.Printf("artifact: a schedule of %s panicked: %v\n%s", id, x, debug.Stack())
			res, err = nil, errors.New("tool_error: the script engine failed")
		}
	}()
	return invokeScheduled(ctx, id, version, req, who)
}

func runSchedule(ctx context.Context, id string, version int, target *EndpointSchedule, who Viewer) (*EndpointScheduleRun, *EndpointResponse, error) {
	start := time.Now()
	res, invErr := invokeGuarded(ctx, id, version, EndpointRequest{
		Method:  target.Method,
		Path:    target.Path,
		Headers: map[string]string{"x-magpie-schedule": target.Name},
	}, who)
	rec := EndpointScheduleRun{
		Schedule:   target.Name,
		Method:     target.Method,
		Path:       target.Path,
		RanAt:      start.UTC(),
		DurationMs: time.Since(start).Milliseconds(),
	}
	if invErr != nil {
		rec.Error = invErr.Error()
	} else if res != nil {
		rec.Status = res.Status
	}
	appendScheduleLog(id, rec)
	return &rec, res, invErr
}

// RunDueEndpointSchedules checks all active local artifacts declaring
// endpoints.schedules and executes any schedule whose interval has elapsed.
// Nobody has the page open to see it, so a schedule runs only once its run is
// written down: when the last ones can't be read, or this one can't be
// written, it waits, and never runs again each tick.
func RunDueEndpointSchedules(ctx context.Context, now time.Time) int {
	list, err := List()
	if err != nil {
		return 0
	}
	who, err := LocalViewer()
	if err != nil {
		return 0
	}
	who.Agent = true
	ran := 0
	for _, a := range list {
		if a.Archived {
			continue
		}
		v := a.Latest()
		if v == nil {
			continue
		}
		raw, ok := v.Capabilities["endpoints"]
		if !ok {
			continue
		}
		cfg, err := ParseEndpointsConfig(raw)
		if err != nil || len(cfg.Schedules) == 0 {
			continue
		}
		declared := func(name string) bool {
			return slices.ContainsFunc(cfg.Schedules, func(sc EndpointSchedule) bool { return sc.Name == name })
		}
		last, err := scheduleLast(a.ID)
		if errors.Is(err, errScheduleLast) {
			// when they ran is lost: each waits its interval from now
			names := make([]string, len(cfg.Schedules))
			for i, sc := range cfg.Schedules {
				names[i] = sc.Name
			}
			_ = markScheduleRun(a.ID, now, declared, names...)
		}
		if err != nil {
			continue
		}
		for i := range cfg.Schedules {
			sc := &cfg.Schedules[i]
			// a last run in the future is a clock that was wrong
			if since := now.Sub(last[sc.Name]); since >= 0 && since < time.Duration(sc.EverySeconds)*time.Second {
				continue
			}
			if ctx.Err() != nil || markScheduleRun(a.ID, now, declared, sc.Name) != nil {
				break
			}
			_, _, _ = runSchedule(ctx, a.ID, v.N, sc, who)
			ran++
		}
	}
	return ran
}

// endpointScheduleTick is how often KeepEndpointSchedules scans for due
// declarative endpoint schedules (minimum declared interval is 60s).
var endpointScheduleTick = 30 * time.Second

// KeepEndpointSchedules periodically runs due declarative endpoints.schedules
// for active local artifacts until ctx is canceled.
func KeepEndpointSchedules(ctx context.Context) {
	if ctx == nil {
		return
	}
	tick := endpointScheduleTick
	if tick <= 0 {
		tick = 30 * time.Second
	}
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-beat.Next(tick):
			RunDueEndpointSchedules(ctx, now)
		}
	}
}
