package proposal

import (
	"strings"
	"unicode/utf8"

	"golang.org/x/text/language"
)

const ContentPolicyVersion = "product-content-review-v1"

// ContentSelection is comparable so it can be frozen in the original Request.
// The field set is code-owned; there are no paths or model-defined field names.
type ContentSelection struct {
	TargetLanguage string `json:"targetLanguage"`
	Title          bool   `json:"title,omitempty"`
	Description    bool   `json:"description,omitempty"`
	SellingPoints  bool   `json:"sellingPoints,omitempty"`
	// A nonzero count is the exact confirmed constraint for selling points.
	SellingPointPosition int  `json:"sellingPointPosition,omitempty"`
	SellingPointsCount   int  `json:"sellingPointsCount,omitempty"`
	SEOKeywords          bool `json:"seoKeywords,omitempty"`
}

// WithoutExecutionConstraints returns the field selection exposed to public callers.
func (s ContentSelection) WithoutExecutionConstraints() ContentSelection {
	s.SellingPointsCount = 0
	s.SellingPointPosition = 0
	return s
}

func (s ContentSelection) Absent() bool { return s == (ContentSelection{}) }

func (s ContentSelection) Valid() bool {
	if s.TargetLanguage == "" || len(s.TargetLanguage) > 128 || !utf8.ValidString(s.TargetLanguage) || strings.TrimSpace(s.TargetLanguage) != s.TargetLanguage || len(s.Fields()) == 0 {
		return false
	}
	if count := s.SellingPointsCount; count < 0 || count != 0 && !s.SellingPoints {
		return false
	}
	if pos := s.SellingPointPosition; pos != 0 && (pos < 1 || pos > s.SellingPointsCount || !s.SellingPoints || s.Title || s.Description || s.SEOKeywords) {
		return false
	}
	tag, err := language.Parse(s.TargetLanguage)
	if err != nil || tag.String() != s.TargetLanguage {
		return false
	}
	// Raw does not infer a likely language for an unspecified `und` tag.
	base, _, _ := tag.Raw()
	return base.String() != "und"
}

// ReadyForDirectGeneration requires the user to specify the quantity when
// their selection includes selling points.
func (s ContentSelection) ReadyForDirectGeneration() bool {
	return s.Valid() && (!s.SellingPoints || s.SellingPointsCount > 0)
}

func NewContentSelection(locale string, fields []string) (ContentSelection, error) {
	s := ContentSelection{TargetLanguage: locale}
	for _, field := range fields {
		var selected *bool
		switch field {
		case "title":
			selected = &s.Title
		case "description":
			selected = &s.Description
		case "selling_points":
			selected = &s.SellingPoints
		case "seo_keywords":
			selected = &s.SEOKeywords
		default:
			return ContentSelection{}, ErrInputInvalid
		}
		if *selected {
			return ContentSelection{}, ErrInputInvalid
		}
		*selected = true
	}
	if !s.Valid() {
		return ContentSelection{}, ErrInputInvalid
	}
	return s, nil
}

func (s ContentSelection) Fields() []string {
	var fields []string
	for _, item := range []struct {
		field string
		value bool
	}{{"title", s.Title}, {"description", s.Description}, {"selling_points", s.SellingPoints}, {"seo_keywords", s.SEOKeywords}} {
		if item.value {
			fields = append(fields, item.field)
		}
	}
	return fields
}

func (s ContentSelection) TitleOnly() bool {
	return s.Valid() && s.Title && !s.Description && !s.SellingPoints && !s.SEOKeywords
}

func (s ContentSelection) DescriptionOnly() bool {
	return s.Valid() && s.Description && !s.Title && !s.SellingPoints && !s.SEOKeywords
}

func (s ContentSelection) SellingPointsOnly() bool {
	return s.Valid() && s.SellingPoints && !s.Title && !s.Description && !s.SEOKeywords
}
