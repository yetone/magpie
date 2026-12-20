package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// RemoteRoutePath is the gateway's answer of one of its routes by id
// (GET /v1/magpie/route?id=): what a Remote magpie did with a request
// this magpie sent it, for the Routing page's step of it (enocxzlw on X).
const RemoteRoutePath = "/v1/magpie/route"

// errRemoteNoRoute is a route the remote magpie doesn't have: gone from
// its history, or a magpie too old to tell a route by its id.
const errRemoteNoRoute = "the remote magpie no longer has this request's routing"

// errRemoteRouteKey is a try asked with a key this provider no longer has.
const errRemoteRouteKey = "the gateway key this request was sent with is no longer in this provider"

// AskRemoteRoute asks p, a Remote magpie, for its route id, with the
// gateway key whose fingerprint (KeyID) is key: the key the request went
// with, as a key held to a budget, models or accounts is told only its
// own requests' routes there. at is when the request went, for the
// history of its day. The answer is the remote's JSON, as it sent it.
func AskRemoteRoute(ctx context.Context, p Provider, key string, id int64, at time.Time) (json.RawMessage, error) {
	if !p.IsRemoteMagpie() {
		return nil, fmt.Errorf("%s isn't a Remote magpie", p.Name)
	}
	secret := ""
	for _, k := range append([]KeyAccount{{Key: p.Key}}, p.Keys...) {
		if k.Key != "" && keyID(k.Key) == key {
			secret = k.Key
			break
		}
	}
	if secret == "" {
		return nil, errors.New(errRemoteRouteKey)
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	q := url.Values{"id": {strconv.FormatInt(id, 10)}}
	if !at.IsZero() {
		q.Set("at", strconv.FormatInt(at.Unix(), 10))
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.Anthropic+RemoteRoutePath+"?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+secret)
	req.Header.Set("Accept", "application/json")
	res, err := p.Do(http.DefaultClient, req)
	if err != nil {
		return nil, fmt.Errorf("%s %s: %w", errRemoteUnreachable, remoteName(p), err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	switch {
	case res.StatusCode == http.StatusNotFound || res.StatusCode == http.StatusBadRequest:
		// 400: a magpie before routes by id, asking for a session
		return nil, errors.New(errRemoteNoRoute)
	case res.StatusCode == http.StatusForbidden:
		return nil, errors.New(errRemoteNotShared)
	case res.StatusCode == http.StatusUnauthorized:
		return nil, errors.New(errRemoteKey)
	case res.StatusCode < 200 || res.StatusCode >= 300:
		return nil, fmt.Errorf("remote magpie answered %d", res.StatusCode)
	}
	var got struct {
		Route json.RawMessage `json:"route"`
	}
	if err := json.Unmarshal(b, &got); err != nil || len(got.Route) == 0 || string(got.Route) == "null" {
		// a magpie before routes by id answers the session's form: no
		// session named, a 400, or a body with no route
		return nil, errors.New(errRemoteNoRoute)
	}
	return got.Route, nil
}
