package testrates

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
)

func routerImageIDs(doc []byte) []string {
	var ids []string
	for id := range routerImageHints(doc) {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids
}

func routerImageHints(doc []byte) map[string]DirectoryHint {
	var list struct {
		Error any `json:"error"`
		Data  []struct {
			ID        string `json:"id"`
			Endpoints string `json:"endpoints"`
			Params    struct {
				Refs *routerImageLimit `json:"input_references"`
			} `json:"supported_parameters"`
			Architecture struct {
				In  []string `json:"input_modalities"`
				Out []string `json:"output_modalities"`
			} `json:"architecture"`
		} `json:"data"`
	}
	if !validDocumentJSON(doc, &list) || list.Error != nil || len(list.Data) > 4096 {
		return nil
	}
	seen := map[string]int{}
	hints := map[string]DirectoryHint{}
	for _, m := range list.Data {
		seen[m.ID]++
	}
	for _, m := range list.Data {
		if seen[m.ID] == 1 && validPublicID(m.ID) && routerSlug.MatchString(m.ID) &&
			m.Endpoints == "/api/v1/images/models/"+m.ID+"/endpoints" &&
			slices.Contains(m.Architecture.In, "text") && slices.Contains(m.Architecture.Out, "image") {
			refs := m.Params.Refs
			h := DirectoryHint{Generation: refs == nil || refs.Type == "range" && refs.permits(0),
				Editing: slices.Contains(m.Architecture.In, "image") && refs != nil && refs.Type == "range" && refs.permits(1)}
			if h.Generation || h.Editing {
				hints[m.ID] = h
			}
		}
	}
	return hints
}

type routerImageLimit struct {
	Type      string   `json:"type"`
	Min       *int64   `json:"min"`
	Max       *int64   `json:"max"`
	MinEdge   int64    `json:"min_edge"`
	MaxPixels int64    `json:"max_pixels"`
	Values    []string `json:"values"`
}
type routerImageEndpoint struct {
	Tag       string                      `json:"provider_tag"`
	Name      string                      `json:"provider_name"`
	InputRole string                      `json:"input_image_role"`
	Params    map[string]routerImageLimit `json:"supported_parameters"`
	In        []struct {
		Type      string `json:"type"`
		Supported struct {
			Refs *routerImageLimit `json:"references"`
		} `json:"supported_inputs"`
	} `json:"input_modalities"`
	Out []struct {
		Type string `json:"type"`
	} `json:"output_modalities"`
	Pricing []struct {
		Billable string          `json:"billable"`
		Unit     string          `json:"unit"`
		Variant  string          `json:"variant"`
		Cost     json.RawMessage `json:"cost_usd"`
	} `json:"pricing"`
}

func (p routerImageLimit) permits(x int64) bool {
	return p.Min != nil && p.Max != nil && *p.Min >= 0 && *p.Min <= x && x <= *p.Max
}

func (e routerImageEndpoint) supports(kind string) bool {
	res, ratio, n := e.Params["resolution"], e.Params["aspect_ratio"], e.Params["n"]
	if res.Type != "enum" || !slices.Contains(res.Values, "1K") || ratio.Type != "enum" || !slices.Contains(ratio.Values, "1:1") ||
		n.Type != "range" || !n.permits(1) || len(e.Out) != 1 || e.Out[0].Type != "image" {
		return false
	}
	var text, image bool
	var refs *routerImageLimit
	for _, v := range e.In {
		switch v.Type {
		case "text":
			text = true
		case "image":
			image = true
			refs = v.Supported.Refs
		}
	}
	if !text {
		return false
	}
	r, ok := e.Params["input_references"]
	if kind == "generation" {
		return (!ok || r.Type == "range" && r.permits(0)) && (!image || refs != nil && refs.Type == "integer" && refs.permits(0))
	}
	return e.InputRole == "edit" && r.Type == "range" && r.permits(1) && refs != nil && refs.Type == "integer" && refs.permits(1) &&
		r.MinEdge == 0 && refs.MinEdge == 0 && r.MaxPixels == 0 && refs.MaxPixels == 0
}

var routerTier = regexp.MustCompile(`^(512|768|1k|1\.5k|2k|2\.5k|3\.5k|4k|8k)$`)

// Price exactly one output plus the one submitted reference for editing.
// Do not infer a token/megapixel conversion or the meaning of an unknown tier.
func (e routerImageEndpoint) quote(kind string) int64 {
	var price int64
	tiers := map[string]bool{}
	var input bool
	for _, line := range e.Pricing {
		if line.Unit != "image" {
			return 0
		}
		raw := string(line.Cost)
		amount, ok := micros(raw)
		if !ok && (!decimal.MatchString(raw) || strings.Trim(raw, "0.") != "") {
			return 0
		}
		if amount > 1e12 {
			return 0
		}
		switch line.Billable {
		case "output_image":
			if tiers[line.Variant] || line.Variant != "" && !routerTier.MatchString(line.Variant) {
				return 0
			}
			tiers[line.Variant] = true
			if line.Variant == "" || line.Variant == "1k" {
				if amount <= 0 {
					return 0
				}
				price += amount
			}
		case "input_image", "input_reference":
			if input || line.Variant != "" {
				return 0
			}
			input = true
			if kind == "editing" {
				price += amount
			}
		default:
			return 0
		}
	}
	if tiers[""] && len(tiers) != 1 || !tiers[""] && !tiers["1k"] {
		return 0
	}
	return price
}

var routerImageTag = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)

func routerImages(model string, doc []byte) []ai.PresetImage {
	var list struct {
		ID        string                `json:"id"`
		Error     any                   `json:"error"`
		Endpoints []routerImageEndpoint `json:"endpoints"`
	}
	if !validPublicID(model) || !routerSlug.MatchString(model) || !validDocumentJSON(doc, &list) || list.ID != model || list.Error != nil {
		return nil
	}
	seen := map[string]int{}
	for _, e := range list.Endpoints {
		tag, _, _ := strings.Cut(e.Tag, "/")
		seen[tag]++
	}
	var rows []ai.PresetImage
	for _, kind := range []string{"generation", "editing"} {
		var best ai.PresetImage
		for _, e := range list.Endpoints {
			if !routerImageTag.MatchString(e.Tag) || seen[e.Tag] != 1 || strings.TrimSpace(e.Name) != e.Name || !e.supports(kind) {
				continue
			}
			r := ai.PresetImage{Provider: "openrouter", Model: model, Variant: "router-1k", Route: e.Tag + "|" + e.Name, Ability: kind,
				Rates: ai.OfficialModelRates{OutputImagePerItem: e.quote(kind)},
				Bound: ai.BillableModelUsage{Complete: true, MappingVersion: ai.PresetImageItemsV1, OutputImageItems: 1}}
			if !r.Valid() {
				continue
			}
			// Freeze one endpoint per operation. A tie cannot cause the chosen
			// upstream to change merely because directory order changed.
			if best.Route == "" || r.Rates.OutputImagePerItem < best.Rates.OutputImagePerItem ||
				r.Rates.OutputImagePerItem == best.Rates.OutputImagePerItem && r.Route < best.Route {
				best = r
			}
		}
		if best.Route != "" {
			rows = append(rows, best)
		}
	}
	return rows
}
