package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/redirect"
)

// FetchGemini lists the models at a Gemini API's base (…/v1beta), as
// Google's Gemini API lists them: GET models, the key in x-goog-api-key,
// a page at a time (nextPageToken), each named models/{id} with the
// methods it serves. Only those that serve generateContent are kept: the
// list also has embedding models (embedContent), Imagen's (predict) and
// Veo's (predictLongRunning), which no agent can talk to (#1346). It
// answers the URL it asked first.
func FetchGemini(ctx context.Context, base, key string, headers map[string]string) ([]Model, string, error) {
	return FetchGeminiAs(ctx, base, key, headers, GeminiAuth{})
}

// GeminiAuth is how FetchGeminiAs sends the key to a relay's Gemini API
// (#9764: GMI Cloud's answers x-goog-api-key "401 missing_token" and
// takes the key as a Bearer token alone). The zero value is Google's
// own: x-goog-api-key, never asked again.
type GeminiAuth struct {
	// Bearer sends the key as Authorization: Bearer, not x-goog-api-key
	Bearer bool
	// Retry asks a list refused 401 under x-goog-api-key again with the
	// key as a Bearer token, and the rest of its pages so; Learned is
	// told when that was answered
	Retry   bool
	Learned func()
}

// FetchGeminiAs is FetchGemini, the key sent as auth says.
func FetchGeminiAs(ctx context.Context, base, key string, headers map[string]string, auth GeminiAuth) ([]Model, string, error) {
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	if base == "" {
		return nil, "", errors.New("no base URL")
	}
	at := base + "/models"
	var out []Model
	token := ""
	// the page size asked: Google's most, 1000, lowered for a relay that
	// takes fewer (smallerPage), 0 for none asked
	size := 1000
	for range 20 {
		var page []Model
		var next string
		var status int
		var err error
		var u string
		for {
			q := url.Values{}
			if size > 0 {
				q.Set("pageSize", strconv.Itoa(size))
			}
			if token != "" {
				q.Set("pageToken", token)
			}
			u = at
			if len(q) > 0 {
				u += "?" + q.Encode()
			}
			page, next, status, err = geminiPage(ctx, u, key, headers, auth.Bearer)
			smaller, ok := smallerPage(err, size)
			if !ok {
				break
			}
			size = smaller
		}
		if err != nil && status == http.StatusUnauthorized && auth.Retry && !auth.Bearer && key != "" && !userAuthorization(headers) {
			// a relay that takes the key as a Bearer token alone
			var again error
			if page, next, _, again = geminiPage(ctx, u, key, headers, true); again == nil {
				err, auth.Bearer = nil, true
				if auth.Learned != nil {
					auth.Learned()
				}
			}
		}
		if err != nil {
			return nil, at, err
		}
		out = append(out, page...)
		if token = next; token == "" {
			break
		}
	}
	if len(out) == 0 {
		return nil, at, errors.New(at + ": no models listed")
	}
	return out, at, nil
}

// geminiModel is one model of a Gemini API's list.
type geminiModel struct {
	Name        string   `json:"name"`
	DisplayName string   `json:"displayName"`
	Methods     []string `json:"supportedGenerationMethods"`
	Input       int      `json:"inputTokenLimit"`
	Output      int      `json:"outputTokenLimit"`
}

// userAuthorization is that the user's own headers carry an
// Authorization, which is theirs.
func userAuthorization(headers map[string]string) bool {
	for k := range headers {
		if strings.EqualFold(k, "Authorization") {
			return true
		}
	}
	return false
}

// geminiPage is one page of a Gemini API's list, with the status it was
// answered (0 when none came), the key sent as a Bearer token when bearer.
func geminiPage(ctx context.Context, u, key string, headers map[string]string, bearer bool) ([]Model, string, int, error) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, "", 0, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "magpie")
	if key != "" && bearer {
		req.Header.Set("Authorization", "Bearer "+key)
	} else if key != "" {
		req.Header.Set("x-goog-api-key", key)
	}
	for k, v := range headers {
		PutUserHeader(req.Header, k, v)
	}
	res, err := redirect.Keyed(http.DefaultClient).Do(req)
	if err != nil {
		return nil, "", 0, err
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 8<<20))
	if res.StatusCode != http.StatusOK {
		return nil, "", res.StatusCode, listRefused(ctx, u, res, b)
	}
	var v struct {
		Models []geminiModel `json:"models"`
		Next   string        `json:"nextPageToken"`
	}
	if err := json.Unmarshal(b, &v); err != nil {
		return nil, "", res.StatusCode, fmt.Errorf("%s: not a model list", u)
	}
	var out []Model
	for _, r := range v.Models {
		id := strings.TrimPrefix(r.Name, "models/")
		if id == "" || len(r.Methods) > 0 && !slices.Contains(r.Methods, "generateContent") {
			continue
		}
		m := Model{ID: id, Name: id, Context: r.Input, Output: r.Output}
		if r.DisplayName != "" {
			m.Name = r.DisplayName
		}
		out = append(out, m)
	}
	return out, v.Next, res.StatusCode, nil
}
