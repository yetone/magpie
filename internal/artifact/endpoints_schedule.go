package artifact

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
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
	endpointScheduleLogFile = "endpoint_schedules.json"
	maxScheduleLogEntries   = 50
)

var scheduleLogMu sync.Mutex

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
		_ = os.WriteFile(scheduleLogPath(id), b, 0o600)
	}
}

// RunEndpointSchedule executes one named schedule declared under
// capabilities.endpoints.schedules inside the isolated moejs sandbox and
// persists the execution outcome.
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
	start := time.Now()
	res, invErr := InvokeEndpoint(ctx, a.ID, v.N, EndpointRequest{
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
	appendScheduleLog(a.ID, rec)
	return &rec, res, invErr
}

// RunDueEndpointSchedules checks all active local artifacts declaring
// endpoints.schedules and executes any schedule whose interval has elapsed.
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
		logs, _ := EndpointScheduleLogs(a.ID)
		lastByName := map[string]time.Time{}
		for _, r := range logs {
			if r.RanAt.After(lastByName[r.Schedule]) {
				lastByName[r.Schedule] = r.RanAt
			}
		}
		for _, sc := range cfg.Schedules {
			last := lastByName[sc.Name]
			if !last.IsZero() && now.Sub(last) < time.Duration(sc.EverySeconds)*time.Second {
				continue
			}
			_, _, _ = RunEndpointSchedule(ctx, a.ID, v.N, sc.Name, who)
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
	t := time.NewTicker(tick)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-t.C:
			RunDueEndpointSchedules(ctx, now)
		}
	}
}
