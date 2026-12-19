package intake

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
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
type SceneSuggestion struct {
	Value string `json:"value"`
	ID    string `json:"id"`
}
type SceneAssessment struct {
	SceneSuggestion
	Decision string `json:"decision"`
}
type Proposal struct {
	SceneReview *SceneAssessment           `json:"sceneReview,omitempty"`
	Expansion   *GalleryExpansion          `json:"expansion,omitempty"`
	Gallery     map[string]SceneAssessment `json:"gallery,omitempty"`
	Scene       *SceneSuggestion           `json:"scene,omitempty"`
	Title       *Suggestion                `json:"title,omitempty"`
	Description *Suggestion                `json:"description,omitempty"`
	Brand       *Suggestion                `json:"brand,omitempty"`
	Attributes  map[string]Suggestion      `json:"attributes,omitempty"`
	Variants    []ProposedVariant          `json:"variants,omitempty"`
	Photos      []PhotoChoice              `json:"photos"`
	Gaps        []Suggestion               `json:"gaps,omitempty"`
	Questions   []Suggestion               `json:"questions,omitempty"`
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
	// The v1 wire never admitted a scene, including explicit null.
	var legacy struct {
		*Proposal
		SceneReview json.RawMessage `json:"sceneReview"`
		Expansion   json.RawMessage `json:"expansion"`
		Gallery     json.RawMessage `json:"gallery"`
		Scene       json.RawMessage `json:"scene"`
	}
	legacy.Proposal = &p
	issues, err := strict.UnmarshalStrict(raw, &legacy, strict.DisallowDuplicateFields, strict.DisallowUnknownFields)
	if err != nil || len(issues) != 0 || legacy.Scene != nil || legacy.SceneReview != nil || legacy.Gallery != nil || legacy.Expansion != nil {
		return Proposal{}, ValidationIssue{"candidate", "invalid_schema"}
	}
	if err := p.Validate(m); err != nil {
		return Proposal{}, err
	}
	return p, nil
}

// SupportsQuote is the exact literal evidence rule for suggestions and their source table.
func (m Materials) SupportsQuote(s string) bool {
	return text(s, 512, true) && (strings.Contains(m.Notes, s) || strings.Contains(m.Answers, s))
}

func (p Proposal) Validate(m Materials) error {
	if !m.Valid() || len(m.Photos) == 0 {
		return ErrInvalid
	}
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
	quoted := m.SupportsQuote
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
	validateSuggestion := func(field string, value *Suggestion, limit int) error {
		if value == nil {
			return nil
		}
		if !plain(value.Value, limit) {
			return ValidationIssue{field, "invalid_value"}
		}
		if !evidence(value.Evidence) {
			return ValidationIssue{field, "source_evidence"}
		}
		return nil
	}
	if err := validateSuggestion("title", p.Title, 2000); err != nil {
		return err
	}
	if err := validateSuggestion("description", p.Description, 8192); err != nil {
		return err
	}
	if err := validateSuggestion("brand", p.Brand, 512); err != nil {
		return err
	}
	for name, a := range p.Attributes {
		if !plain(name, 200) {
			return ValidationIssue{"attributes", "invalid_value"}
		}
		if err := validateSuggestion("attributes", &a, 512); err != nil {
			return err
		}
	}
	for _, list := range []struct {
		field  string
		values []Suggestion
	}{{"gaps", p.Gaps}, {"questions", p.Questions}} {
		for _, s := range list.values {
			if err := validateSuggestion(list.field, &s, 512); err != nil {
				return err
			}
		}
	}
	var foundScene bool
	seen := map[string]bool{}
	for _, choice := range p.Photos {
		if p.Scene != nil && p.Scene.ID == choice.ID && choice.Use == "common" {
			foundScene = true
		}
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
	if p.Scene != nil && (!foundScene || !plain(p.Scene.Value, 512)) {
		return ValidationIssue{"gaps", "image_reference"}
	}
	if review := p.SceneReview; review != nil {
		if p.Scene != nil || !seen[review.ID] || !plain(review.Value, 512) {
			return ValidationIssue{"gaps", "image_reference"}
		}
		switch review.Decision {
		case "covered", "unnecessary", "unsure", "photograph":
		default:
			return ValidationIssue{"gaps", "invalid_value"}
		}
	}
	if p.Expansion != nil && (p.Gallery == nil || !p.Expansion.valid(m, p.Photos)) {
		return ValidationIssue{"gallery", "source_evidence"}
	}
	if p.Gallery != nil {
		if len(p.Gallery) != 5 || p.SceneReview == nil && p.Scene == nil {
			return ValidationIssue{"gallery", "invalid_value"}
		}
		common := map[string]bool{}
		for _, c := range p.Photos {
			common[c.ID] = c.Use == "common"
		}
		valid := func(r SceneAssessment) bool {
			if !plain(r.Value, 512) || !seen[r.ID] {
				return false
			}
			switch r.Decision {
			case "recommend", "covered":
				return common[r.ID]
			case "photograph", "unnecessary", "unsure":
				return true
			}
			return false
		}
		if p.SceneReview != nil && !valid(*p.SceneReview) || p.Scene != nil && !common[p.Scene.ID] {
			return ValidationIssue{"gallery", "image_reference"}
		}
		for _, role := range []string{"product_identity", "structure", "detail_closeup", "product_overview", "key_benefits"} {
			if !valid(p.Gallery[role]) {
				return ValidationIssue{"gallery", "image_reference"}
			}
		}
	}
	combinations, skus := map[string]bool{}, map[string]bool{}
	for i, v := range p.Variants {
		issue := func(field, code string) error { return ValidationIssue{fmt.Sprintf("rows[%d].%s", i, field), code} }
		if !evidence(v.Evidence) {
			return issue("evidence", "source_evidence")
		}
		if v.Attributes == nil || len(v.Attributes) > 12 || len(v.Attributes) == 0 && len(p.Variants) > 1 {
			return issue("attributes", "invalid_value")
		}
		for name, value := range v.Attributes {
			if !plain(name, 200) || !plain(value, 512) || strings.ContainsAny(value, ",，、\r\n") {
				return issue("attributes", "invalid_value")
			}
			if len(v.Sources) == 0 && !containsValue(v.Quote, value) {
				return issue("attributes", "source_evidence")
			}
		}
		combo, _ := json.Marshal(v.Attributes)
		if combinations[string(combo)] {
			return issue("attributes", "duplicate_variant")
		}
		combinations[string(combo)] = true
		if v.SKU != "" {
			key := strings.ToLower(v.SKU)
			if !plain(v.SKU, 200) {
				return issue("sku", "invalid_value")
			}
			if !containsValue(v.Quote, v.SKU) {
				return issue("sku", "source_evidence")
			}
			if skus[key] {
				return issue("sku", "duplicate_sku")
			}
			skus[key] = true
		}
		// Preserve the existing literal evidence contract. A screenshot can support
		// a variation but is never transcribed into a price/quantity proof.
		if price := v.PriceSuggestion; price != nil && (!quoted(price.Evidence) || price.Amount == nil || *price.Amount < 0 || price.Currency != "" && !currencyCode.MatchString(price.Currency)) {
			return issue("price", "price_evidence")
		}
		if stock := v.StockSuggestion; stock != nil && (!quoted(stock.Evidence) || stock.Quantity == nil || *stock.Quantity < 0 || *stock.Quantity > 9007199254740991) {
			return issue("stock", "stock_evidence")
		}
	}
	return nil
}
