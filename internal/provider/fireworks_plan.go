package provider

// A Fireworks Nexus plan's allowance: the month's, and the short window's
// once it has been used, told to the plan's key as Fireworks' own Nexus CLI
// asks for it (credit-standing.mjs in fw-ai-external/nexus-cli).
// Fireworks' pay-as-you-go keys are on the same host, and are told they
// have none.

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

const fireworksAPI = "https://api.fireworks.ai"

// fireworksOwner is whose a Fireworks key is: an account, and the user in
// it, "" for a service account's key.
type fireworksOwner struct{ account, user string }

// fireworksOwners: whose each key is, by its hash. A key's user, or its
// being a service account's, doesn't change, so it is asked once; that its
// user wasn't found is asked again after fireworksOwnerAge. Both ids can
// hold the start of the user's email: they stay in memory, and out of
// errors.
var fireworksOwners sync.Map

type fireworksOwnerSeen struct {
	fireworksOwner
	until time.Time // zero for good
}

const fireworksOwnerAge = 30 * time.Minute

// fireworksOwnerOf asks whose key is: its account and the email it was
// made with, then the account's user of that email.
func fireworksOwnerOf(ctx context.Context, key string) (fireworksOwner, error) {
	h := sha256.Sum256([]byte(key))
	if v, ok := fireworksOwners.Load(h); ok {
		if seen := v.(fireworksOwnerSeen); seen.until.IsZero() || time.Now().Before(seen.until) {
			return seen.fireworksOwner, nil
		}
	}
	head, _, status, err := fireworksGet(ctx, key, "/verifyApiKey")
	if err != nil {
		return fireworksOwner{}, err
	}
	o := fireworksOwner{account: strings.TrimPrefix(head.Get("x-fireworks-account-id"), "accounts/")}
	if status != http.StatusOK || !fireworksID(o.account) {
		return fireworksOwner{}, fireworksRefused(status)
	}
	var until time.Time
	if email := head.Get("x-fireworks-developer-email"); email != "" {
		q := url.Values{"filter": {"email=" + strconv.Quote(email)}, "pageSize": {"2"}}
		_, b, status, err := fireworksGet(ctx, key, "/v1/accounts/"+url.PathEscape(o.account)+"/users?"+q.Encode())
		if err != nil {
			return fireworksOwner{}, err
		}
		var r struct{ Users []struct{ Name string } }
		if !fireworksDenied(status) && (status != http.StatusOK || json.Unmarshal(b, &r) != nil) {
			return fireworksOwner{}, fireworksRefused(status)
		}
		// two users of one email: neither is known to be the key's
		if len(r.Users) == 1 {
			if user, ok := strings.CutPrefix(r.Users[0].Name, "accounts/"+o.account+"/users/"); ok && fireworksID(user) {
				o.user = user
			}
		}
		if o.user == "" {
			until = time.Now().Add(fireworksOwnerAge)
		}
	}
	fireworksOwners.Store(h, fireworksOwnerSeen{o, until})
	return o, nil
}

// fireworksID says s can be an id in a path of Fireworks' API: one part of
// it, that names nothing above it.
func fireworksID(s string) bool {
	return s != "" && s != "." && s != ".." && !strings.ContainsFunc(s, func(r rune) bool {
		return r == '/' || unicode.IsSpace(r) || unicode.IsControl(r)
	})
}

// fireworksGet asks Fireworks' API for path with key. Its error is without
// the URL, which names the account and may hold the email.
func fireworksGet(ctx context.Context, key, path string) (http.Header, []byte, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fireworksAPI+path, nil)
	if err != nil {
		return nil, nil, 0, errors.New("fireworks: not an address")
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Accept", "application/json")
	res, err := Keyed(http.DefaultClient).Do(req)
	for ue := (*url.Error)(nil); errors.As(err, &ue); {
		err = ue.Err
	}
	if err != nil {
		return nil, nil, 0, err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	return res.Header, b, res.StatusCode, err
}

// fireworksDenied says a status is Fireworks' "not for this key", rather
// than a failure that passes.
func fireworksDenied(status int) bool {
	return status == http.StatusForbidden || status == http.StatusNotFound
}

// fireworksRefused is a reply that told nothing, without its words, which
// name the account.
func fireworksRefused(status int) error {
	if status == http.StatusOK {
		return errors.New("fireworks: a reply that can't be read")
	}
	return fmt.Errorf("fireworks: HTTP %d", status)
}

// nexusKeyWindows is the allowance of the Nexus plan key is on; none for a
// key on no plan.
func nexusKeyWindows(ctx context.Context, key string) ([]QuotaWindow, error) {
	o, err := fireworksOwnerOf(ctx, key)
	if err != nil || o.user == "" {
		return nil, err
	}
	_, b, status, err := fireworksGet(ctx, key, "/v1/accounts/"+url.PathEscape(o.account)+"/users/"+url.PathEscape(o.user)+"/nexusPlanUsage")
	switch {
	case err != nil:
		return nil, err
	case fireworksDenied(status):
		return nil, nil
	case status != http.StatusOK:
		return nil, fireworksRefused(status)
	}
	return readNexusPlan(b)
}

// readNexusPlan reads
//
//	{"monthly":{"startTime":"2026-12-01T00:00:00Z","endTime":"2026-12-31T00:00:00Z","usedPercent":42.5},
//	 "rollingWindow":{"startTime":…,"endTime":…,"usedPercent":2.4},"overageStatus":…}
//
// rollingWindow isn't there until something is used in it. A window never
// holds the key (Aside): used up, it pauses the turns Fireworks' own models
// serve (docs.fireworks.ai/nexus/plans), while Nexus Auto still reaches
// Claude and GPT with the user's own keys, which may be set up on the
// account, where magpie can't see them. A request refused for it rests the
// key as any refusal does.
func readNexusPlan(b []byte) ([]QuotaWindow, error) {
	type window struct {
		StartTime, EndTime time.Time
		UsedPercent        *float64
	}
	var r struct{ Monthly, RollingWindow window }
	if json.Unmarshal(b, &r) != nil {
		return nil, fireworksRefused(http.StatusOK)
	}
	var ws []QuotaWindow
	add := func(name string, w window) {
		if w.UsedPercent == nil || !isAmount(*w.UsedPercent) {
			return
		}
		q := QuotaWindow{Name: name, Used: max(*w.UsedPercent, 0), Aside: true}
		if !w.EndTime.IsZero() {
			q.ResetsAt = &w.EndTime
			if !w.StartTime.IsZero() && w.EndTime.After(w.StartTime) {
				q.Span = w.EndTime.Sub(w.StartTime)
			}
		}
		if name == "" {
			q.Name = quotaDurationName(int64(q.Span.Round(time.Minute) / time.Second))
		}
		ws = append(ws, q)
	}
	add("", r.RollingWindow)
	add("Month", r.Monthly)
	return ws, nil
}
