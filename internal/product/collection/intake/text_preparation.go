package intake

import (
	"encoding/json"

	strict "sigs.k8s.io/json"
)

const ChatCreateOperation = "collection.create_own_product"
const ChatCreateVersion = "v1.0.0"

type textAttribute struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}
type textFact struct {
	Name     string `json:"name"`
	Value    string `json:"value"`
	Evidence string `json:"evidence"`
}
type textVariant struct {
	Attributes      []textAttribute  `json:"attributes"`
	Evidence        string           `json:"evidence"`
	SKU             string           `json:"sku"`
	PriceSuggestion *PriceSuggestion `json:"priceSuggestion"`
	StockSuggestion *StockSuggestion `json:"stockSuggestion"`
}
type textArguments struct {
	Title       string        `json:"title"`
	Description string        `json:"description"`
	Brand       *Fact         `json:"brand"`
	Attributes  []textFact    `json:"attributes"`
	Variants    []textVariant `json:"variants"`
	Questions   []string      `json:"questions"`
}

// DecodeTextPreparation converts the closed v2 wire into our existing
// evidence-checked Candidate. Schema enforcement is also performed by the
// governed model decoder. Only supplied rows may enter; no image inference.
func DecodeTextPreparation(raw []byte, notes string) (Candidate, error) {
	var in textArguments
	errs, err := strict.UnmarshalStrict(raw, &in)
	if err != nil || len(errs) != 0 || in.Variants == nil {
		return Candidate{}, ErrInvalid
	}
	c := Candidate{Title: in.Title, Description: in.Description, Brand: in.Brand, Questions: in.Questions}
	if len(in.Attributes) > 0 {
		c.Attributes = make(map[string]Fact, len(in.Attributes))
		for _, f := range in.Attributes {
			if _, dup := c.Attributes[f.Name]; dup {
				return Candidate{}, ErrInvalid
			}
			c.Attributes[f.Name] = Fact{Value: f.Value, Evidence: f.Evidence}
		}
	}
	for _, v := range in.Variants {
		row := Row{Attributes: make(map[string]string, len(v.Attributes)), Evidence: v.Evidence, SKU: v.SKU, PriceSuggestion: v.PriceSuggestion, StockSuggestion: v.StockSuggestion}
		for _, a := range v.Attributes {
			if _, dup := row.Attributes[a.Name]; dup {
				return Candidate{}, ErrInvalid
			}
			row.Attributes[a.Name] = a.Value
		}
		c.Rows = append(c.Rows, row)
	}
	c, err = normalizeNativeTextFacts(c, Input{Notes: notes})
	if err != nil {
		return Candidate{}, err
	}
	canonical, err := json.Marshal(c)
	if err != nil {
		return Candidate{}, ErrInvalid
	}
	// Enforce the same existing bounded persisted Candidate, without truncating.
	return ReadTextPreparation(canonical, notes)
}

func ReadTextPreparation(raw []byte, notes string) (Candidate, error) {
	c, err := decode(raw, Input{Notes: notes}, true)
	if err != nil {
		return Candidate{}, ErrInvalid
	}
	checked, err := normalizeNativeTextFacts(c, Input{Notes: notes})
	if err != nil {
		return Candidate{}, err
	}
	canonical, err := json.Marshal(checked)
	if err != nil || string(canonical) != string(raw) {
		return Candidate{}, ErrInvalid
	}
	return checked, nil
}
