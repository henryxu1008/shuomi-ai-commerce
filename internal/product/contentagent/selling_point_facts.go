package contentagent

import (
	"encoding/json"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog/tools/canonicalinspect"
)

// SellingPointFactSource records an eligible value in the buyer-copy projection.
type SellingPointFactSource struct {
	Value         string
	AllowFragment bool
}

// SellingPointFactSources indexes the buyer-copy evidence already selected for
// the request. It never reads a separate or newer product snapshot.
func SellingPointFactSources(raw json.RawMessage) (map[string]SellingPointFactSource, error) {
	var output canonicalinspect.Output
	if json.Unmarshal(raw, &output) != nil {
		return nil, agent.ErrUnavailable
	}
	snapshot := output.Snapshot
	sources := make(map[string]SellingPointFactSource)
	add := func(path, value string, fragment bool) {
		if value != "" {
			sources[path] = SellingPointFactSource{value, fragment}
		}
	}
	addAttributes := func(path string, attributes []catalog.Attribute) {
		for index, attribute := range attributes {
			add(path+strconv.Itoa(index)+"/value", attribute.Value, false)
		}
	}
	add("/title", snapshot.Title, true)
	add("/description", snapshot.Description, true)
	addAttributes("/attributes/", snapshot.Attributes)
	for index, point := range snapshot.SellingPoints {
		add("/selling_points/"+strconv.Itoa(index), point, false)
	}
	for index, variant := range snapshot.Variants {
		path := "/variants/" + strconv.Itoa(index)
		add(path+"/title", variant.Title, false)
		addAttributes(path+"/attributes/", variant.Attributes)
	}
	if spec := snapshot.Specifications; spec != nil {
		pointer := strings.NewReplacer("~", "~0", "/", "~1")
		for name, value := range spec.Technical {
			add("/specifications/technical/"+pointer.Replace(name), value, false)
		}
		if size := spec.Dimensions; size != nil && strings.TrimSpace(size.Unit) != "" &&
			size.Length >= 0 && size.Width >= 0 && size.Height >= 0 && (size.Length > 0 || size.Width > 0 || size.Height > 0) {
			raw, err := json.Marshal(size)
			if err != nil {
				return nil, agent.ErrUnavailable
			}
			add("/specifications/dimensions", string(raw), false)
		}
		if weight := spec.Weight; weight != nil && weight.Value > 0 && strings.TrimSpace(weight.Unit) != "" {
			raw, err := json.Marshal(weight)
			if err != nil {
				return nil, agent.ErrUnavailable
			}
			add("/specifications/weight", string(raw), false)
		}
	}
	return sources, nil
}

// SellingPointFact is one exact reference relative to the projected snapshot.
type SellingPointFact struct {
	Field string
	Quote string
}

// ConfirmedSellingPointEvidence is the approved inventory for one scoped
// product version. The approver confirms that entries describe distinct facts.
type ConfirmedSellingPointEvidence struct {
	Facts    []SellingPointFact `json:"facts"`
	Question string             `json:"question,omitempty"`
}

type SellingPointEvidenceGap struct {
	Available int    `json:"available"`
	Missing   int    `json:"missing"`
	Question  string `json:"question"`
}

func (gap *SellingPointEvidenceGap) Error() string {
	return "confirmed selling point evidence is insufficient"
}

func (e *ConfirmedSellingPointEvidence) Valid() bool {
	if e == nil || e.Facts == nil || (e.Question != "" &&
		(!agent.ValidGoalSummary(e.Question) || strings.ContainsFunc(e.Question, unicode.IsControl))) {
		return false
	}
	size := len(e.Question)
	for _, fact := range e.Facts {
		if !strings.HasPrefix(fact.Field, "/") || len(fact.Field) > 512 || !utf8.ValidString(fact.Field) ||
			strings.ContainsFunc(fact.Field, unicode.IsControl) || len(fact.Quote) > 2048 ||
			!utf8.ValidString(fact.Quote) || strings.TrimSpace(fact.Quote) != fact.Quote || fact.Quote == "" {
			return false
		}
		size += len(fact.Field) + len(fact.Quote)
		if size > 8192 {
			return false
		}
	}
	return true
}

// CheckSellingPointInventory verifies the approved references before counting.
// projected must be the existing BuyerCopyEvidence for the exact binding.
func (e *ConfirmedSellingPointEvidence) CheckSellingPointInventory(projected json.RawMessage, requested int) error {
	if !e.Valid() || requested <= 0 {
		return agent.ErrInvalid
	}
	sources, err := SellingPointFactSources(projected)
	if err != nil || SellingPointReferenceIssue(e.Facts, sources) != "" {
		return agent.ErrUnavailable
	}
	if missing := requested - len(e.Facts); missing > 0 {
		question := e.Question
		if question == "" {
			question = "请补充对应数量、可独立核实且尚未确认的商品规格。"
		}
		return &SellingPointEvidenceGap{Available: len(e.Facts), Missing: missing, Question: question}
	}
	return nil
}

func (e *ConfirmedSellingPointEvidence) Project(raw json.RawMessage, binding agent.Binding, attributes []ConfirmedTrialAttribute, requested int) (json.RawMessage, error) {
	projected, err := BuyerCopyEvidence(raw, binding, attributes)
	if err != nil {
		return nil, err
	}
	if err := e.CheckSellingPointInventory(projected, requested); err != nil {
		return nil, err
	}
	return projected, nil
}

// SellingPointReferenceIssue returns the first structurally unverified citation.
func SellingPointReferenceIssue(facts []SellingPointFact, sources map[string]SellingPointFactSource) string {
	type textSpan struct{ start, end int }
	seen := make(map[string]bool, len(facts))
	spans := make(map[string][]textSpan, len(facts))
	for _, fact := range facts {
		source, ok := sources[fact.Field]
		quote := fact.Quote
		if !ok || normalizeFactQuote(quote) == "" || len(quote) > 2048 || strings.TrimSpace(quote) != quote {
			return "unobserved_selling_point_fact"
		}
		start := strings.Index(source.Value, quote)
		if start < 0 || (source.AllowFragment && start != strings.LastIndex(source.Value, quote)) ||
			(!source.AllowFragment && source.Value != quote) {
			return "unobserved_selling_point_fact"
		}
		normalized := normalizeFactQuote(quote)
		if seen[normalized] {
			return "duplicate_selling_point_fact"
		}
		end := start + len(quote)
		for _, previous := range spans[fact.Field] {
			if start < previous.end && previous.start < end {
				return "overlapping_selling_point_facts"
			}
		}
		seen[normalized] = true
		spans[fact.Field] = append(spans[fact.Field], textSpan{start, end})
	}
	return ""
}

func normalizeFactQuote(value string) string {
	return strings.Join(strings.Fields(strings.ToLower(value)), " ")
}
