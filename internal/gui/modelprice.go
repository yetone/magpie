package gui

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// modelPriceJSON is a model's price from any provider (*/model), the one
// `magpie model price '*/model'` sets: what the user said it costs, if
// anything, and its maker's list price on models.dev, which is what the
// sheet shows greyed while nothing is typed.
//
// Like is the model the user said it is priced like (provider.SetPriceLike)
// and the price that is; Likely, while it has no price at all, the model it
// most likely is under a relay's renaming (provider.LikelyPricedLike), for
// the sheet to offer (Kelen_Yc on X).
type modelPriceJSON struct {
	Model  string         `json:"model"`
	Price  *catalog.Price `json:"price"`
	Maker  *catalog.Price `json:"maker,omitempty"`
	Like   *likeJSON      `json:"like,omitempty"`
	Likely *likeJSON      `json:"likely,omitempty"`
}

// likeJSON is a model one is priced like, at the price a call is counted at.
type likeJSON struct {
	Model string         `json:"model"`
	Name  string         `json:"name,omitempty"`
	Price *catalog.Price `json:"price,omitempty"`
}

func anyModelPrice(model string) modelPriceJSON {
	out := modelPriceJSON{Model: model}
	s := settings.Shared()
	if m, ok := s.ModelPrices[provider.AnyPriceKey(model)]; ok {
		if p, bad := m.Price(); bad == "" {
			out.Price = &p
		}
	}
	// not a price the model they said it is goes before (SaidBeforeDated)
	if _, said := provider.SaidBeforeDated(&s, "", model); !said {
		if p, ok := provider.MakerPrice(model); ok {
			out.Maker = &p
		}
	}
	if like := provider.PriceLikeIn(&s, model); like != "" {
		out.Like = &likeJSON{Model: like}
		if p, ok := provider.MakerPrice(like); ok {
			out.Like.Price = &p
		}
	} else if out.Price == nil && out.Maker == nil {
		if m, ok := provider.LikelyPricedLike(model); ok {
			out.Likely = &likeJSON{Model: m.ID, Name: m.Name, Price: m.Price}
		}
	}
	return out
}

// pricedModel is the model a price is asked for, or "" when it names none:
// one id, not every model ("*") nor a provider's ("*/…").
func pricedModel(s string) string {
	s = strings.TrimSpace(s)
	if s == "" || s == "*" || len(s) > 200 || strings.HasPrefix(s, settings.AnyProvider) {
		return ""
	}
	return s
}

// modelPriceRoutes: the Usage page's Set price… on a model's row
// (soilzhu80 on X). A model an agent ran is often not in any provider's
// list, so the provider editor's Model settings can't price it; this sets
// what it costs from any provider not priced for it, the price a session's
// model is counted at. GET ?model= reads it; POST {"model","price"} sets
// it, a null price takes it away, and the model it is priced like with it;
// POST {"model","like"} prices it like another model (Kelen_Yc on X),
// "" for none.
func modelPriceRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/model-price", func(rw http.ResponseWriter, r *http.Request) {
		model := pricedModel(r.URL.Query().Get("model"))
		if model == "" {
			http.Error(rw, "name one model", http.StatusBadRequest)
			return
		}
		writeJSON(rw, anyModelPrice(model))
	})
	// the models one can be priced like, for the sheet's search
	mux.HandleFunc("GET /api/model-price/models", func(rw http.ResponseWriter, r *http.Request) {
		known := provider.PricedModels()
		out := make([]likeJSON, len(known))
		for i, m := range known {
			out[i] = likeJSON{Model: m.ID, Name: m.Name, Price: m.Price}
		}
		writeJSON(rw, out)
	})
	mux.HandleFunc("POST /api/model-price", func(rw http.ResponseWriter, r *http.Request) {
		var in struct {
			Model string         `json:"model"`
			Price *catalog.Price `json:"price"`
			// Like, when given, says which model it is priced like ("" for
			// none) and leaves its price as it is
			Like *string `json:"like"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(rw, r.Body, 16<<10)).Decode(&in); err != nil {
			http.Error(rw, err.Error(), http.StatusBadRequest)
			return
		}
		model := pricedModel(in.Model)
		if model == "" {
			http.Error(rw, "name one model", http.StatusBadRequest)
			return
		}
		switch {
		case in.Like != nil:
			if err := provider.SetPriceLike(model, *in.Like); err != nil {
				http.Error(rw, err.Error(), http.StatusBadRequest)
				return
			}
		default:
			if in.Price != nil {
				// a price typed in the sheet has no tiers or peak hours
				in.Price.Tiers, in.Price.Peak = nil, ""
			}
			if err := provider.SetModelPrice(provider.AnyPriceKey(model), in.Price); err != nil {
				http.Error(rw, err.Error(), http.StatusBadRequest)
				return
			}
			// Restore default: back to what lists say, so not priced like
			// another model either
			if in.Price == nil {
				if err := provider.SetPriceLike(model, ""); err != nil {
					http.Error(rw, err.Error(), http.StatusBadRequest)
					return
				}
			}
		}
		// the Sessions tab's stats are priced when they are read
		forgetStats()
		writeJSON(rw, anyModelPrice(model))
	})
}
