package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"time"
)

// RemoteUsagePath is the gateway's answer of this computer's calls by day
// (GET ?from=&to=), for a key whose owner let it see them
// (access.Key.Usage): what a Remote magpie's Usage here is drawn from
// (#6211).
const RemoteUsagePath = "/v1/magpie/usage/days"

// KeyUsageCode is the error code a gateway answers a key with that may not
// see its computer's usage.
const KeyUsageCode = "gateway_key_no_usage"

// Why a Remote magpie's usage wasn't read.
var (
	// ErrRemoteUsageOff: the key may not see it there.
	ErrRemoteUsageOff = errors.New("this key may not see the remote magpie's usage")
	// ErrRemoteUsageOld: the magpie there is too old to tell it.
	ErrRemoteUsageOld = errors.New("the remote magpie is too old to share its usage")
	// ErrRemoteUsageAway: the computer isn't reached.
	ErrRemoteUsageAway = errors.New(errRemoteUnreachable)
)

// RemoteMagpies are the Remote magpies set up here, turned off or not, but
// for this magpie itself.
func RemoteMagpies() []Provider {
	var out []Provider
	for _, p := range sharedAll() {
		if p.IsRemoteMagpie() && !p.Hidden && !p.SelfLeftOut() && p.Anthropic != "" {
			out = append(out, p.clone())
		}
	}
	return out
}

// RemoteMagpieGone is whether id surely isn't a Remote magpie set up here
// any more: not while providers.json can't be read.
func RemoteMagpieGone(id string) bool {
	f, err := read()
	return err == nil && !slices.ContainsFunc(f.Providers, func(p Provider) bool { return p.ID == id && p.IsRemoteMagpie() })
}

// remoteUsageMost is the most bytes read of one answer.
const remoteUsageMost = 64 << 20

// RemoteUsage asks p, a Remote magpie, for the calls of the days from to to
// (YYYY-MM-DD), with the first of its keys that may see them. The answer
// is a usage.RemoteAnswer, as the remote sent it.
func RemoteUsage(ctx context.Context, p Provider, from, to string) (json.RawMessage, error) {
	if !p.IsRemoteMagpie() {
		return nil, fmt.Errorf("%s isn't a Remote magpie", p.Name)
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	err, tried := errors.New(errRemoteKey), map[string]bool{}
	for _, k := range append([]KeyAccount{{Key: p.Key}}, p.Keys...) {
		if k.Key == "" || tried[k.Key] {
			continue
		}
		tried[k.Key] = true
		b, e := readRemoteUsage(ctx, p, k.Key, from, to)
		if e == nil {
			return b, nil
		}
		// a key that isn't taken there says less than one that may not see it
		if !errors.Is(err, ErrRemoteUsageOff) {
			err = e
		}
		if errors.Is(e, ErrRemoteUsageAway) || errors.Is(e, ErrRemoteUsageOld) {
			return nil, e // the same for every key
		}
	}
	return nil, err
}

func readRemoteUsage(ctx context.Context, p Provider, secret, from, to string) (json.RawMessage, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.Anthropic+RemoteUsagePath+"?"+url.Values{"from": {from}, "to": {to}}.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+secret)
	req.Header.Set("Accept", "application/json")
	res, err := p.Do(http.DefaultClient, req)
	if err != nil {
		return nil, fmt.Errorf("%w %s: %w", ErrRemoteUsageAway, remoteName(p), err)
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, remoteUsageMost+1))
	if err != nil {
		return nil, fmt.Errorf("%w %s: %w", ErrRemoteUsageAway, remoteName(p), err)
	}
	switch {
	case len(b) > remoteUsageMost:
		return nil, errors.New("the remote magpie's answer is too large")
	case res.StatusCode == http.StatusForbidden && bytes.Contains(b, []byte(KeyUsageCode)):
		return nil, ErrRemoteUsageOff
	case res.StatusCode == http.StatusForbidden && bytes.Contains(b, []byte(KeyReadOnlyCode)):
		// a read-only key: one magpie doesn't let see it, whether it knows
		// the path or not
		return nil, ErrRemoteUsageOff
	case res.StatusCode == http.StatusForbidden:
		return nil, remoteRefused(p, res, b)
	case res.StatusCode == http.StatusUnauthorized:
		return nil, errors.New(errRemoteKey)
	case res.StatusCode == http.StatusNotFound || res.StatusCode == http.StatusMethodNotAllowed:
		return nil, ErrRemoteUsageOld
	case res.StatusCode < 200 || res.StatusCode >= 300:
		return nil, fmt.Errorf("remote magpie answered %d", res.StatusCode)
	}
	var got struct {
		Computer string            `json:"computer"`
		Days     []json.RawMessage `json:"days"`
	}
	if json.Unmarshal(b, &got) != nil || got.Computer == "" || got.Days == nil {
		return nil, ErrRemoteUsageOld // some other page at the address
	}
	return b, nil
}
