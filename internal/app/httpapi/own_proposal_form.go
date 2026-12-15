package httpapi

import (
	"encoding/json"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection/intake"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/description"
	strict "sigs.k8s.io/json"
)

// The editor keeps unparsed strings (including empty and zero) until Save.
// Never treat an editor payload as a Collection command or model evidence.
type editorRow struct {
	ID         string            `json:"id"`
	Attributes map[string]string `json:"attributes"`
	SKU        string            `json:"sku"`
	Currency   string            `json:"currency"`
	Price      string            `json:"price"`
	Stock      string            `json:"stock"`
	Images     []string          `json:"images"`
	Packaging  map[string]string `json:"packaging,omitempty"`
}
type editorAttribute struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Value string `json:"value"`
}
type editorSpec struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Values string `json:"values"`
}
type proposalForm struct {
	Title       string            `json:"title"`
	Brand       string            `json:"brand"`
	Description string            `json:"description"`
	Format      string            `json:"descriptionFormat,omitempty"`
	Mode        string            `json:"mode"`
	Single      editorRow         `json:"single"`
	Rows        []editorRow       `json:"rows"`
	Images      []string          `json:"images"`
	Common      []string          `json:"commonImages"`
	Attributes  []editorAttribute `json:"attributes"`
	Specs       []editorSpec      `json:"specs"`
	Generated   string            `json:"generated"`
	Removed     []string          `json:"removed"`
	Bulk        struct {
		Prefix   string `json:"prefix"`
		Price    string `json:"price"`
		Stock    string `json:"stock"`
		Currency string `json:"currency"`
	} `json:"bulk"`
}

func readProposalForm(raw json.RawMessage, in proposalInput) (proposalForm, error) {
	var f proposalForm
	issues, err := strict.UnmarshalStrict(raw, &f, strict.DisallowUnknownFields, strict.DisallowDuplicateFields)
	if err != nil || len(issues) > 0 || len(raw) > 96<<10 || f.Mode != "single" && f.Mode != "multiple" || f.Images == nil || f.Common == nil || f.Rows == nil || f.Specs == nil || f.Attributes == nil || f.Removed == nil || len(f.Rows) > 256 || len(f.Attributes) > 256 || len(f.Images) != len(in.Photos) || description.Validate(f.Description, f.Format, f.Images) != nil {
		return f, aiworkbench.ErrInvalid
	}
	authorized := map[string]bool{}
	for _, p := range in.Photos {
		authorized[p.URL] = true
	}
	valid := func(list []string) bool {
		seen := map[string]bool{}
		for _, url := range list {
			if !authorized[url] || seen[url] {
				return false
			}
			seen[url] = true
		}
		return list != nil
	}
	if !valid(f.Images) || !valid(f.Common) {
		return f, aiworkbench.ErrInvalid
	}
	ids := map[string]bool{}
	for _, row := range append([]editorRow{f.Single}, f.Rows...) {
		if row.ID == "" || ids[row.ID] || row.Attributes == nil || !valid(row.Images) {
			return f, aiworkbench.ErrInvalid
		}
		ids[row.ID] = true
	}
	return f, nil
}

func (f proposalForm) active() []editorRow {
	if f.Mode == "single" {
		return []editorRow{f.Single}
	}
	return f.Rows
}
func (r editorRow) blank() bool {
	if len(r.Attributes)+len(r.Images) > 0 || strings.TrimSpace(r.SKU+r.Currency+r.Price+r.Stock) != "" {
		return false
	}
	for _, s := range r.Packaging {
		if strings.TrimSpace(s) != "" {
			return false
		}
	}
	return true
}
func (f proposalForm) confirms(p *collection.OwnProduct) bool {
	if p == nil || strings.TrimSpace(f.Title) != p.Title || strings.TrimSpace(f.Brand) != p.Brand || f.Description != p.Description || f.Format != p.DescriptionFormat || !slices.Equal(f.Common, p.Images) {
		return false
	}
	attrs := map[string]string{}
	for _, a := range f.Attributes {
		name, value := strings.TrimSpace(a.Name), strings.TrimSpace(a.Value)
		if name == "" && value == "" {
			continue
		}
		if name == "" || value == "" || attrs[name] != "" {
			return false
		}
		attrs[name] = value
	}
	if !maps.Equal(attrs, p.Attributes) {
		return false
	}
	rows := f.active()
	if f.Mode == "single" && f.Single.blank() {
		return len(p.Variants) == 0
	}
	if len(rows) != len(p.Variants) || len(rows) == 0 {
		return false
	}
	for i, r := range rows {
		v := p.Variants[i]
		price, e := strconv.ParseFloat(strings.TrimSpace(r.Price), 64)
		if e != nil || v.Price != price || v.SourceID != r.ID || strings.TrimSpace(r.SKU) != v.SKU || strings.TrimSpace(r.Currency) != v.Currency || !maps.Equal(r.Attributes, v.Attributes) || !slices.Equal(r.Images, v.Images) {
			return false
		}
		title := f.Title
		if len(r.Attributes) > 0 {
			parts := make([]string, 0, len(r.Attributes))
			for _, s := range f.Specs {
				if value, ok := r.Attributes[strings.TrimSpace(s.Name)]; ok {
					parts = append(parts, value)
				}
			}
			if len(parts) != len(r.Attributes) {
				return false
			}
			title = strings.Join(parts, " / ")
		}
		if v.Title != title {
			return false
		}
		stock := strings.TrimSpace(r.Stock)
		if (stock == "") != (v.Stock == nil) {
			return false
		}
		if stock != "" {
			qty, err := strconv.ParseFloat(stock, 64)
			if err != nil || float64(*v.Stock) != qty {
				return false
			}
		}
		measures := map[string]float64{}
		if v.Packaging != nil {
			data, _ := json.Marshal(v.Packaging)
			if json.Unmarshal(data, &measures) != nil {
				return false
			}
		}
		for k, s := range r.Packaging {
			if strings.TrimSpace(s) == "" {
				continue
			}
			n, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
			actual, ok := measures[k]
			if err != nil || !ok || n != actual {
				return false
			}
			delete(measures, k)
		}
		if len(measures) != 0 {
			return false
		}
	}
	return true
}

// The client assigns stable IDs to new rows. Check that adopting cannot
// alter any unselected facts, fill commercial values or invent combinations.
func (f proposalForm) accepts(after proposalForm, in proposalInput, p intake.Proposal, fields []string) bool {
	pick := func(k string) bool { return slices.Contains(fields, k) }
	if pick("title") {
		f.Title = p.Title.Value
	}
	if pick("brand") {
		f.Brand = p.Brand.Value
	}
	if pick("description") {
		f.Description = p.Description.Value
		f.Format = ""
	}
	if f.Title != after.Title || f.Brand != after.Brand || f.Description != after.Description || f.Format != after.Format || f.Bulk != after.Bulk || !slices.Equal(f.Removed, after.Removed) {
		return false
	}
	left := map[string]string{}
	for k, v := range p.Attributes {
		if pick("attribute:" + k) {
			left[k] = v.Value
		}
	}
	for i, a := range after.Attributes {
		name := strings.TrimSpace(a.Name)
		if value, ok := left[name]; ok {
			if value != a.Value || i < len(f.Attributes) && (a.Name != f.Attributes[i].Name || a.ID != f.Attributes[i].ID) {
				return false
			}
			delete(left, name)
		} else if i >= len(f.Attributes) || a != f.Attributes[i] {
			return false
		}
	}
	if len(after.Attributes) < len(f.Attributes) || len(left) > 0 {
		return false
	}
	before, rows := f.active(), after.active()
	if !pick("variants") {
		if f.Mode != after.Mode || !slices.Equal(f.Specs, after.Specs) || f.Generated != after.Generated || len(before) != len(rows) {
			return false
		}
	} else if f.Mode == "single" && f.Single.blank() {
		before = nil
	}
	if len(rows) < len(before) {
		return false
	}
	if after.Mode == "multiple" && !reflect.DeepEqual(f.Single, after.Single) || after.Mode == "single" && !reflect.DeepEqual(f.Rows, after.Rows) {
		return false
	}
	pos := func(attrs map[string]string) int {
		return slices.IndexFunc(rows, func(r editorRow) bool { return maps.Equal(r.Attributes, attrs) })
	}
	assignments := make([][]string, len(rows))
	if pick("variants") {
		// The editor records a deleted combination as name/value pairs.
		// Attribute order depends on the browser locale, not its identity.
		for _, key := range f.Removed {
			var pairs [][]string
			if json.Unmarshal([]byte(key), &pairs) != nil || pairs == nil {
				return false
			}
			attrs := make(map[string]string, len(pairs))
			for _, pair := range pairs {
				if len(pair) != 2 {
					return false
				}
				attrs[pair[0]] = pair[1]
			}
			if slices.ContainsFunc(p.Variants, func(v intake.ProposedVariant) bool { return maps.Equal(attrs, v.Attributes) }) {
				return false
			}
		}
		for _, v := range p.Variants {
			if pos(v.Attributes) < 0 {
				return false
			}
		}
	}
	if pick("photos") {
		f.Images = nil
		f.Common = nil
		byHash := map[string]string{}
		for _, img := range in.Photos {
			byHash[img.Hash] = img.URL
		}
		for _, img := range p.Photos {
			url := byHash[img.ID]
			if url == "" {
				return false
			}
			f.Images = append(f.Images, url)
			switch img.Use {
			case "common":
				f.Common = append(f.Common, url)
			case "variant":
				if img.Variant < 1 || img.Variant > len(p.Variants) {
					return false
				}
				idx := pos(p.Variants[img.Variant-1].Attributes)
				if idx < 0 {
					return false
				}
				assignments[idx] = append(assignments[idx], url)
			}
		}
	}
	if !slices.Equal(f.Images, after.Images) || !slices.Equal(f.Common, after.Common) {
		return false
	}
	// Compare the exact new values with the original suggested row, including
	// explicit zero. Never pair a price with another row's currency.
	checked := slices.Clone(rows)
	for n, v := range p.Variants {
		suffix := ":" + strconv.Itoa(n+1)
		price, stock, sku := pick("price"+suffix), pick("stock"+suffix), pick("sku"+suffix)
		if !price && !stock && !sku {
			continue
		}
		i := pos(v.Attributes)
		if i < 0 {
			return false
		}
		var old editorRow
		if i < len(before) {
			old = before[i]
		}
		r := &checked[i]
		if price {
			amount, err := strconv.ParseFloat(r.Price, 64)
			if err != nil || v.PriceSuggestion == nil || v.PriceSuggestion.Amount == nil || v.PriceSuggestion.Currency == "" || *v.PriceSuggestion.Amount != amount || r.Currency != v.PriceSuggestion.Currency {
				return false
			}
			r.Price, r.Currency = old.Price, old.Currency
		}
		if stock {
			if v.StockSuggestion == nil || v.StockSuggestion.Quantity == nil || r.Stock != strconv.FormatInt(*v.StockSuggestion.Quantity, 10) {
				return false
			}
			r.Stock = old.Stock
		}
		if sku {
			if v.SKU == "" || r.SKU != v.SKU {
				return false
			}
			r.SKU = old.SKU
		}
	}
	for i, r := range checked {
		if i < len(before) {
			prior := before[i]
			if pick("photos") {
				prior.Images = r.Images
			}
			if !reflect.DeepEqual(prior, r) {
				return false
			}
		} else {
			if !pick("variants") || pos(r.Attributes) != i || r.Stock != "" || r.Currency != "" || r.SKU != "" || r.Price != "" || len(r.Packaging) != 0 || !pick("photos") && len(r.Images) != 0 {
				return false
			}
			if !slices.ContainsFunc(p.Variants, func(v intake.ProposedVariant) bool { return maps.Equal(r.Attributes, v.Attributes) }) {
				return false
			}
		}
		if pick("photos") && !slices.Equal(assignments[i], r.Images) {
			return false
		}
	}
	return true
}
