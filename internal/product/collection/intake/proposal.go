package intake

import (
	"encoding/hex"
	"encoding/json"
	"strings"
	"unicode/utf8"

	strict "sigs.k8s.io/json"
)

const ProposalSchema = "own-product-intake-proposal-v1"

// The ordered identifiers are verified content digests, not URLs. Only
// Photos can become product media. Goal/Style are not evidence of facts.
type Materials struct {
	Notes      string   `json:"notes"`
	Goal       string   `json:"goal"`
	Style      string   `json:"style"`
	Answers    string   `json:"answers"`
	Photos     []string `json:"photos"`
	References []string `json:"references"`
}

func (m Materials) Valid() bool {
	if !text(m.Notes, 4096, false) || !text(m.Goal, 1024, false) || !text(m.Style, 1024, false) || !text(m.Answers, 4096, false) || len(m.Photos) > 40 || len(m.References) > 40 {
		return false
	}
	ids := map[string]bool{}
	for _, group := range [][]string{m.Photos, m.References} {
		for _, id := range group {
			raw, err := hex.DecodeString(id)
			if err != nil || len(raw) != 32 || hex.EncodeToString(raw) != id || ids[id] {
				return false
			}
			ids[id] = true
		}
	}
	return true
}

type Evidence struct {
	Sources []string `json:"sources,omitempty"`
	Quote   string   `json:"quote,omitempty"`
}

type Suggestion struct {
	Value string `json:"value"`
	Evidence
}
type ProposedVariant struct {
	Attributes      map[string]string `json:"attributes"`
	SKU             string            `json:"sku,omitempty"`
	PriceSuggestion *PriceSuggestion  `json:"priceSuggestion,omitempty"`
	StockSuggestion *StockSuggestion  `json:"stockSuggestion,omitempty"`
	Evidence
}

type PhotoChoice struct {
	ID      string `json:"id"`
	Use     string `json:"use"`
	Variant int    `json:"variant,omitempty"`
	Reason  string `json:"reason"`
}
type Proposal struct {
	Title       *Suggestion           `json:"title,omitempty"`
	Description *Suggestion           `json:"description,omitempty"`
	Brand       *Suggestion           `json:"brand,omitempty"`
	Attributes  map[string]Suggestion `json:"attributes,omitempty"`
	Variants    []ProposedVariant     `json:"variants,omitempty"`
	Photos      []PhotoChoice         `json:"photos"`
	Gaps        []Suggestion          `json:"gaps,omitempty"`
	Questions   []Suggestion          `json:"questions,omitempty"`
}

func plain(s string, n int) bool {
	return text(s, n, true) && strings.TrimSpace(s) == s && !strings.ContainsAny(s, "<>")
}

func DecodeProposal(raw []byte, m Materials) (Proposal, error) {
	var p Proposal
	if !m.Valid() || len(m.Photos) == 0 || len(raw) == 0 || len(raw) > 28<<10 || !utf8.Valid(raw) {
		return Proposal{}, ErrInvalid
	}
	if !json.Valid(raw) {
		return Proposal{}, ValidationIssue{"candidate", "invalid_json"}
	}
	issues, err := strict.UnmarshalStrict(raw, &p, strict.DisallowDuplicateFields, strict.DisallowUnknownFields)
	if err != nil || len(issues) != 0 {
		return Proposal{}, ValidationIssue{"candidate", "invalid_schema"}
	}
	if err := p.validate(m); err != nil {
		return Proposal{}, err
	}
	return p, nil
}

func (p Proposal) validate(m Materials) error {
	if len(p.Photos) != len(m.Photos) {
		return ValidationIssue{"candidate", "image_reference"}
	}
	if len(p.Variants) > 256 || len(p.Attributes) > 64 || len(p.Gaps) > 12 || len(p.Questions) > 12 {
		return ValidationIssue{"candidate", "invalid_schema"}
	}
	inputs := map[string]bool{}
	for _, id := range m.References {
		inputs[id] = false
	}
	for _, id := range m.Photos {
		inputs[id] = true
	}
	quoted := func(s string) bool {
		return text(s, 512, true) && (strings.Contains(m.Notes, s) || strings.Contains(m.Answers, s))
	}
	evidence := func(e Evidence) bool {
		if e.Quote != "" && !quoted(e.Quote) {
			return false
		}
		seen := map[string]bool{}
		for _, id := range e.Sources {
			if _, ok := inputs[id]; !ok || seen[id] {
				return false
			}
			seen[id] = true
		}
		return len(seen) > 0 || e.Quote != ""
	}
	valid := func(value *Suggestion, limit int) bool {
		return value == nil || plain(value.Value, limit) && evidence(value.Evidence)
	}
	if !valid(p.Title, 2000) || !valid(p.Description, 8192) || !valid(p.Brand, 512) {
		return ValidationIssue{"candidate", "invalid_value"}
	}
	for name, a := range p.Attributes {
		if !plain(name, 200) || !valid(&a, 512) {
			return ValidationIssue{"attributes", "invalid_value"}
		}
	}
	for _, list := range [][]Suggestion{p.Gaps, p.Questions} {
		for _, s := range list {
			if !valid(&s, 512) {
				return ValidationIssue{"questions", "invalid_value"}
			}
		}
	}
	seen := map[string]bool{}
	for _, choice := range p.Photos {
		if !inputs[choice.ID] || seen[choice.ID] || !plain(choice.Reason, 512) {
			return ValidationIssue{"candidate", "image_reference"}
		}
		seen[choice.ID] = true
		switch choice.Use {
		case "common", "skip":
			if choice.Variant != 0 {
				return ValidationIssue{"candidate", "image_reference"}
			}
		case "variant":
			if choice.Variant < 1 || choice.Variant > len(p.Variants) {
				return ValidationIssue{"candidate", "image_reference"}
			}
		default:
			return ValidationIssue{"candidate", "image_reference"}
		}
	}
	combinations, skus := map[string]bool{}, map[string]bool{}
	for _, v := range p.Variants {
		if !evidence(v.Evidence) {
			return ValidationIssue{"rows", "source_evidence"}
		}
		if v.Attributes == nil || len(v.Attributes) > 12 || len(v.Attributes) == 0 && len(p.Variants) > 1 {
			return ValidationIssue{"rows", "invalid_value"}
		}
		for name, value := range v.Attributes {
			if !plain(name, 200) || !plain(value, 512) || strings.ContainsAny(value, ",，、\r\n") || len(v.Sources) == 0 && !containsValue(v.Quote, value) {
				return ValidationIssue{"attributes", "invalid_value"}
			}
		}
		combo, _ := json.Marshal(v.Attributes)
		if combinations[string(combo)] {
			return ValidationIssue{"rows", "duplicate_variant"}
		}
		combinations[string(combo)] = true
		if v.SKU != "" {
			key := strings.ToLower(v.SKU)
			if !plain(v.SKU, 200) || skus[key] || !containsValue(v.Quote, v.SKU) {
				return ValidationIssue{"rows", "source_evidence"}
			}
			skus[key] = true
		}
		// Preserve the existing literal evidence contract. A screenshot can support
		// a variation but is never transcribed into a price/quantity proof.
		if price := v.PriceSuggestion; price != nil && (!quoted(price.Evidence) || price.Amount == nil || *price.Amount < 0 || price.Currency != "" && !currencyCode.MatchString(price.Currency)) {
			return ValidationIssue{"rows", "price_evidence"}
		}
		if stock := v.StockSuggestion; stock != nil && (!quoted(stock.Evidence) || stock.Quantity == nil || *stock.Quantity < 0 || *stock.Quantity > 9007199254740991) {
			return ValidationIssue{"rows", "stock_evidence"}
		}
	}
	return nil
}
