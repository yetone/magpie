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

// ErrNoDashScopeList is a host with no native model list: a Token Plan's
// and Qwen Cloud's answer 404 there.
var ErrNoDashScopeList = errors.New("no DashScope model list here")

// dashScopeListPage is the rows asked a page, as the docs' example asks.
const dashScopeListPage = 100

// DashScopeEmbedders are the embedding models DashScope's own model list
// has at root, the host its native API is under. Its OpenAI-compatible
// /models leaves out those it can't serve there, the multimodal ones
// (qwen3-vl-embedding, tongyi-embedding-vision-plus), so a user who came
// for them found none to pick (TJHHHH on Discord). The list is
//
//	GET <root>/api/v1/models?capabilities=ME&capabilities=TR&page_no=&page_size=
//
// ME being multimodal and TR text embeddings, a repeated one meaning
// either, answered {"output": {"total", "models": [{"model", "name",
// "published_time"}]}} (help.aliyun.com, "模型列表"). Every page is read, and
// one that can't be is an error: half a list says nothing about the rest.
// The batch-only text-embedding-async-* are left out, as no request here
// reaches them.
func DashScopeEmbedders(ctx context.Context, root, key string, headers map[string]string) ([]Model, error) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	var out []Model
	for page, seen := 1, 0; ; page++ {
		rows, total, err := dashScopePage(ctx, root, key, headers, page)
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			if ServesOf(r.Model) != ServesEmbedding || strings.Contains(r.Model, "-async-") ||
				slices.ContainsFunc(out, func(m Model) bool { return m.ID == r.Model }) {
				continue
			}
			m := Model{ID: r.Model, Name: r.Name, Serves: ServesEmbedding}
			if m.Name == "" {
				m.Name = r.Model
			}
			if day, _, _ := strings.Cut(r.Published, " "); len(day) == len(time.DateOnly) {
				m.Released = day
			}
			out = append(out, m)
		}
		if seen += len(rows); len(rows) == 0 || seen >= total {
			return out, nil
		}
	}
}

// dashScopeRow is one model of DashScope's own list.
type dashScopeRow struct {
	Model     string `json:"model"`
	Name      string `json:"name"`
	Published string `json:"published_time"` // "2026-08-02 12:14:32"
}

func dashScopePage(ctx context.Context, root, key string, headers map[string]string, page int) ([]dashScopeRow, int, error) {
	u := root + "/api/v1/models?" + url.Values{
		"capabilities": {"ME", "TR"},
		"page_no":      {strconv.Itoa(page)},
		"page_size":    {strconv.Itoa(dashScopeListPage)},
	}.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "magpie")
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	for k, v := range headers {
		PutUserHeader(req.Header, k, v)
	}
	res, err := redirect.Keyed(http.DefaultClient).Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 8<<20))
	if err != nil {
		return nil, 0, err
	}
	if res.StatusCode == http.StatusNotFound {
		return nil, 0, ErrNoDashScopeList
	}
	if res.StatusCode != http.StatusOK {
		return nil, 0, listRefused(ctx, u, res, b)
	}
	var list struct {
		Output *struct {
			Total  int            `json:"total"`
			Models []dashScopeRow `json:"models"`
		} `json:"output"`
	}
	if err := json.Unmarshal(b, &list); err != nil || list.Output == nil {
		return nil, 0, fmt.Errorf("%s: not DashScope's model list", u)
	}
	return list.Output.Models, list.Output.Total, nil
}
