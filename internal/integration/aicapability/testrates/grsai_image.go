package testrates

import (
	"encoding/json"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	strictjson "sigs.k8s.io/json"
)

type grsaiImagePrice struct {
	Name            string  `json:"name"`
	Type            string  `json:"type"`
	Closed          *bool   `json:"closeModel"`
	Maintenance     *string `json:"maintenance"`
	ErrorRefund     bool    `json:"errorReturn"`
	ViolationRefund bool    `json:"violationReturn"`
	CostType        *int64  `json:"costType"`
	Credits         int64   `json:"cost"`
	Cache           *int64  `json:"cacheCost"`
	Input           *int64  `json:"inputTokens"`
	Output          *int64  `json:"outputTokens"`

	// A new price component must be reviewed. These non-billing fields never
	// participate in a quote or authorize an endpoint.
	Group         string `json:"group"`
	Description   string `json:"desc"`
	DescriptionEN string `json:"descEN"`
	Platform      string `json:"planfrom"`
}

// Resolve only active, fully refundable, flat single-call image tariffs.
// A different charging rule must never silently become a per-image price.
func grsaiImages(doc []byte) []ai.PresetImage {
	var rows []json.RawMessage
	if json.Unmarshal(consoleModels("grsai", doc), &rows) != nil {
		return nil
	}
	seen := make(map[string]int)
	var options []ai.PresetImage
	for _, raw := range rows {
		var id struct {
			Name string `json:"name"`
		}
		if !validDocumentJSON(raw, &id) {
			return nil
		}
		seen[id.Name]++
		variant := providerpreset.GRSaiImageVariant(id.Name)
		if variant == "" || !validPublicID(id.Name) {
			continue
		}
		var r grsaiImagePrice
		if problems, err := strictjson.UnmarshalStrict(raw, &r); err != nil || len(problems) > 0 || r.Type != "image" || r.Closed == nil || *r.Closed ||
			r.Maintenance == nil || *r.Maintenance != "" || !r.ErrorRefund || !r.ViolationRefund || r.CostType == nil || *r.CostType != 0 ||
			r.Input == nil || *r.Input != 0 || r.Output == nil || *r.Output != 0 || r.Cache == nil || *r.Cache != 0 {
			continue
		}
		price, ok := providerpreset.GRSaiImageMicros(r.Credits)
		if !ok {
			continue
		}
		for _, ability := range []string{"generation", "editing"} {
			p := ai.PresetImage{Provider: "grsai", Model: id.Name, Ability: ability, Variant: variant,
				Rates: ai.OfficialModelRates{OutputImagePerItem: price},
				Bound: ai.BillableModelUsage{MappingVersion: ai.PresetImageItemsV1, Complete: true, OutputImageItems: 1}}
			if p.Valid() {
				options = append(options, p)
			}
		}
	}
	unique := options[:0]
	for _, p := range options {
		if seen[p.Model] == 1 {
			unique = append(unique, p)
		}
	}
	return unique
}
