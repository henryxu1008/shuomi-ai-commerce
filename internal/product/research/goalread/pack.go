package goalread

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/research/analysis"
)

// Preserve other original descriptions for display, but do not infer a count
// from "assorted", a box dimension or an unrecognized multipack expression.
var declaredPackCount = regexp.MustCompile(`(?i)^[1-9][0-9]{0,8}(?:[ -]?(?:pieces?|pcs?|packs?|units?|count|件|个|只|片|套|包))?$`)

func knownSalesUnit(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	// Unrecognized units remain visible as quoted, but matching free text
	// (including arbitrary placeholders in any language) is not a sales basis.
	case "each", "piece", "pieces", "pc", "pcs", "unit", "units", "item", "items",
		"box", "boxes", "set", "sets", "pack", "packs", "pair", "pairs",
		"bag", "bags", "bottle", "bottles", "roll", "rolls", "case", "cases",
		"kg", "g", "lb", "oz", "l", "ml",
		"件", "个", "只", "片", "套", "包", "盒", "袋", "双", "瓶", "卷", "箱", "千克", "克", "升", "毫升":
		return true
	}
	return false
}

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
			case "unit", "sales unit", "销售单位":
				units[value] = true
			}
		}
	}
	if len(packs) == 1 {
		for value := range packs {
			r.Pack = value
			if !declaredPackCount.MatchString(value) {
				r.Gaps = append(r.Gaps, "pack_count_not_established")
			}
		}
	} else {
		r.Gaps = append(r.Gaps, "pack_missing_or_conflicting")
	}
	if len(units) == 1 {
		for value := range units {
			r.Unit = value
			if !knownSalesUnit(value) {
				r.Gaps = append(r.Gaps, "sales_unit_not_established")
			}
		}
	} else {
		r.Gaps = append(r.Gaps, "unit_missing_or_conflicting")
	}
}
