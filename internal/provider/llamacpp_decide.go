package provider

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/catalog"
)

// llama.cpp's llama-server serves decision models at POST /v1/systemone.
// Its /v1/models lists them beside the chat models the same process
// serves, marking them with architecture.output_modalities ["decisions"]
// (#9009). That list is the provider's decision models, as MLX-Serve's is,
// and a model without the mark stays a chat model.
func (p *Provider) llamaCppDecides() bool {
	return p.Preset == LlamaCppPreset && p.Decide != "" && !p.DecideOnly()
}

// llamaCppDecisions is where llama-server lists its models.
func llamaCppDecisions(base string) string {
	return strings.TrimRight(base, "/") + "/models"
}

// listedLlamaCppDecide are the decision models in llama-server's
// /v1/models: those whose output modalities include "decisions", with the
// window (meta.n_ctx) and input modalities it serves them with.
func listedLlamaCppDecide(b []byte) ([]catalog.Model, error) {
	var out struct {
		Data *[]struct {
			ID           string `json:"id"`
			Architecture struct {
				InputModalities  []string `json:"input_modalities"`
				OutputModalities []string `json:"output_modalities"`
			} `json:"architecture"`
			Meta struct {
				Context int `json:"n_ctx"`
			} `json:"meta"`
		} `json:"data"`
	}
	if err := json.Unmarshal(b, &out); err != nil || out.Data == nil {
		return nil, fmt.Errorf("not llama-server's model list")
	}
	ms := []catalog.Model{}
	for _, row := range *out.Data {
		if row.ID == "" || !slices.Contains(row.Architecture.OutputModalities, "decisions") {
			continue
		}
		m := catalog.Model{ID: row.ID, Name: row.ID, Context: row.Meta.Context, InputModalities: row.Architecture.InputModalities}
		if len(row.Architecture.InputModalities) > 0 {
			images := slices.Contains(row.Architecture.InputModalities, "image")
			m.ImageInput, m.Images = &images, images
		}
		ms = append(ms, m)
	}
	return ms, nil
}
