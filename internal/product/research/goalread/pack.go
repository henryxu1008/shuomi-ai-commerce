package goalread

import (
	"encoding/json"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/research/analysis"
	"strconv"
	"strings"
)

// A pack count or unit is evidence only when the saved owner declared it.
// Do not parse product names, silently reconcile disagreement, or reuse an
// inferred attribute as an observed specification.
func readCatalogFacts(r *row, c analysis.Candidate) {
	uncertain := map[string]bool{}
	for _, f := range c.Facts {
		if strings.HasSuffix(f.Path, ".uncertainty") {
			uncertain[strings.TrimSuffix(f.Path, ".uncertainty")] = true
		}
	}
	packs, units := map[string]bool{}, map[string]bool{}
	for _, f := range c.Facts {
		switch {
		case f.Path == "title":
			var title string
			if json.Unmarshal(f.Value, &title) == nil {
				r.Title = safe(title, 512)
			}
		case f.Path == "specifications":
			var v struct {
				Package *struct {
					Quantity int `json:"quantity"`
				} `json:"package"`
			}
			if json.Unmarshal(f.Value, &v) == nil && v.Package != nil && v.Package.Quantity > 0 {
				packs[strconv.Itoa(v.Package.Quantity)] = true
			}
		case strings.HasPrefix(f.Path, "attributes.") && !uncertain[f.Path]:
			var v struct{ Name, Value string }
			if json.Unmarshal(f.Value, &v) != nil {
				continue
			}
			value := safe(strings.TrimSpace(v.Value), 64)
			if value == "" {
				continue
			}
			key := strings.ToLower(strings.Join(strings.Fields(strings.NewReplacer("_", " ", "-", " ").Replace(v.Name)), " "))
			switch key {
			case "pack", "pack size", "pack quantity", "item package quantity", "units per pack", "包装数量", "件数":
				packs[value] = true
			case "unit", "sales unit", "measurement unit", "计量单位", "销售单位":
				units[value] = true
			}
		}
	}
	if len(packs) == 1 {
		for value := range packs {
			r.Pack = value
		}
	} else {
		r.Gaps = append(r.Gaps, "pack_missing_or_conflicting")
	}
	if len(units) == 1 {
		for value := range units {
			r.Unit = value
		}
	} else {
		r.Gaps = append(r.Gaps, "unit_missing_or_conflicting")
	}
}
