package walmart

import (
	"encoding/json"
	"errors"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

var ErrGuidedRequirementsUnsupported = errors.New("the saved Walmart rule needs fields this editor cannot represent")

type CompletionField struct {
	Section string   `json:"section"`
	Name    string   `json:"name"`
	Label   string   `json:"label"`
	Kind    string   `json:"kind"`
	Choices []string `json:"choices,omitempty"`
}

const MaxCompletionFields = 32

var completionProperty = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]{0,79}$`)
var completionNumber = regexp.MustCompile(`^-?(0|[1-9][0-9]*)(\.[0-9]+)?$`)
var completionInteger = regexp.MustCompile(`^-?(0|[1-9][0-9]*)$`)

func completionNode(s *jsonschema.Schema) *jsonschema.Schema {
	// Draft-07 permits a local $ref. The existing compiler rejects external
	// URL loaders. Bound reference walks and fail on unrepresented branches.
	for range 12 {
		if s == nil || s.Bool != nil || s.DynamicRef != nil || s.RecursiveRef != nil || s.Not != nil ||
			len(s.AllOf)+len(s.AnyOf)+len(s.OneOf) > 0 || s.If != nil || s.Then != nil || s.Else != nil ||
			len(s.Dependencies)+len(s.DependentRequired)+len(s.DependentSchemas) > 0 {
			return nil
		}
		if s.Ref == nil {
			return s
		}
		s = s.Ref
	}
	return nil
}

func completionKnown(s *jsonschema.Schema, known ...string) bool {
	if s == nil {
		return false
	}
	for _, name := range s.Required {
		found := false
		for _, allowed := range known {
			if name == allowed {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func completionScalar(s *jsonschema.Schema) (string, []string) {
	s = completionNode(s)
	if s == nil || s.Const != nil || s.Format != nil {
		return "", nil
	}
	kind := ""
	if s.Types != nil {
		allowed := s.Types.ToStrings()
		if len(allowed) != 1 {
			return "", nil
		}
		kind = allowed[0]
	}
	var choices []string
	if s.Enum != nil {
		if len(s.Enum.Values) < 1 || len(s.Enum.Values) > 32 {
			return "", nil
		}
		for _, v := range s.Enum.Values {
			var name, option string
			switch x := v.(type) {
			case string:
				name, option = "string", x
			case bool:
				name, option = "boolean", strconv.FormatBool(x)
			case float64:
				name = "number"
				if kind == "integer" || kind == "" && math.Trunc(x) == x {
					name = "integer"
				}
				option = strconv.FormatFloat(x, 'f', -1, 64)
			case json.Number:
				name = "number"
				option = x.String()
				if kind == "integer" || kind == "" && completionInteger.MatchString(option) {
					name = "integer"
				}
			default:
				return "", nil
			}
			if kind == "" {
				kind = name
			}
			if kind != name || !validCompletionValue(option) {
				return "", nil
			}
			choices = append(choices, option)
		}
	}
	switch kind {
	case "string", "number", "integer", "boolean":
		return kind, choices
	}
	return "", nil
}

func validCompletionValue(v string) bool {
	return len(v) > 0 && len(v) <= 1024 && strings.TrimSpace(v) == v && utf8.ValidString(v) && strings.IndexFunc(v, unicode.IsControl) < 0
}

// CompletionFields is deliberately narrower than Validate/BuildDraft. It
// exposes only direct required scalar values of the selected type. Unsupported
// rules explicitly stop the guided path; they never become optional.
type CompletionRequirements struct {
	Fields           []CompletionField
	ConditionChoices []string
}

func (r RuleSnapshot) CompletionFields() ([]CompletionField, error) {
	fields, e := r.CompletionRequirements()
	return fields.Fields, e
}

func (r RuleSnapshot) CompletionRequirements() (CompletionRequirements, error) {
	if r.Selection.FeedType != FullFeed {
		return CompletionRequirements{}, ErrInvalid
	}
	root, err := r.compile()
	if err != nil {
		return CompletionRequirements{}, err
	}
	root = completionNode(root)
	if !completionKnown(root, "MPItemFeedHeader", "MPItem") {
		return CompletionRequirements{}, ErrGuidedRequirementsUnsupported
	}
	list := completionNode(root.Properties["MPItem"])
	if list == nil {
		return CompletionRequirements{}, ErrGuidedRequirementsUnsupported
	}
	item, _ := list.Items.(*jsonschema.Schema)
	item = completionNode(item)
	if !completionKnown(item, "Orderable", "Visible") {
		return CompletionRequirements{}, ErrGuidedRequirementsUnsupported
	}
	visible := completionNode(item.Properties["Visible"])
	if !completionKnown(visible, r.Selection.ProductType) {
		return CompletionRequirements{}, ErrGuidedRequirementsUnsupported
	}
	orderable := completionNode(item.Properties["Orderable"])
	if orderable == nil {
		return CompletionRequirements{}, ErrGuidedRequirementsUnsupported
	}
	kind, conditions := completionScalar(orderable.Properties["condition"])
	if kind != "string" {
		conditions = nil
	}
	var fields = []CompletionField{}
	for _, section := range []struct {
		name  string
		node  *jsonschema.Schema
		known map[string]bool
	}{
		{"orderable", orderable, map[string]bool{"sku": true, "productIdentifiers": true, "price": true, "condition": true, "ShippingWeight": true, "specProductType": true}},
		{"visible", completionNode(visible.Properties[r.Selection.ProductType]), map[string]bool{"productName": true, "shortDescription": true, "mainImageUrl": true}},
	} {
		if section.node == nil {
			return CompletionRequirements{}, ErrGuidedRequirementsUnsupported
		}
		fieldsSeen := make(map[string]bool)
		for _, name := range section.node.Required {
			if section.known[name] {
				continue
			}
			value := section.node.Properties[name]
			kind, options := completionScalar(value)
			lower := strings.ToLower(name)
			if len(fields) >= MaxCompletionFields || fieldsSeen[name] || !completionProperty.MatchString(name) || kind == "" ||
				strings.Contains(lower, "image") || strings.Contains(lower, "media") || strings.Contains(lower, "url") {
				return CompletionRequirements{}, ErrGuidedRequirementsUnsupported
			}
			fieldsSeen[name] = true
			label := name
			if def := completionNode(value); def != nil && validCompletionValue(def.Title) && len(def.Title) <= 160 {
				label = def.Title
			}
			fields = append(fields, CompletionField{Section: section.name, Name: name, Label: label, Kind: kind, Choices: options})
		}
	}
	sort.Slice(fields, func(i, j int) bool {
		if fields[i].Section == fields[j].Section {
			return fields[i].Name < fields[j].Name
		}
		return fields[i].Section < fields[j].Section
	})
	return CompletionRequirements{Fields: fields, ConditionChoices: conditions}, nil
}

// CompletionValues never takes a caller-defined JSON object under the raw
// Walmart slots. Only exact server-projected keys and typed entries are used.
func CompletionValues(fields []CompletionField, raw map[string]string) (map[string]any, map[string]any, error) {
	if len(fields) != len(raw) || len(fields) > MaxCompletionFields {
		return nil, nil, ErrInvalid
	}
	orderable, visible := make(map[string]any), make(map[string]any)
	for _, f := range fields {
		v := raw[f.Section+"."+f.Name]
		if !validCompletionValue(v) {
			return nil, nil, ErrInvalid
		}
		if len(f.Choices) > 0 {
			found := false
			for _, choice := range f.Choices {
				if choice == v {
					found = true
					break
				}
			}
			if !found {
				return nil, nil, ErrInvalid
			}
		}
		var converted any
		switch f.Kind {
		case "string":
			converted = v
		case "boolean":
			if v != "true" && v != "false" {
				return nil, nil, ErrInvalid
			}
			converted = v == "true"
		case "number", "integer":
			if len(v) > 40 || !completionNumber.MatchString(v) || f.Kind == "integer" && !completionInteger.MatchString(v) {
				return nil, nil, ErrInvalid
			}
			n, e := strconv.ParseFloat(v, 64)
			if e != nil || math.IsNaN(n) || math.IsInf(n, 0) || f.Kind == "integer" && math.Abs(n) > 1<<53-1 {
				return nil, nil, ErrInvalid
			}
			converted = json.Number(v)
		default:
			return nil, nil, ErrInvalid
		}
		switch f.Section {
		case "orderable":
			orderable[f.Name] = converted
		case "visible":
			visible[f.Name] = converted
		default:
			return nil, nil, ErrInvalid
		}
	}
	return orderable, visible, nil
}
