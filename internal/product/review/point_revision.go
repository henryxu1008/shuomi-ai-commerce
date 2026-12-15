package review

import (
	"bytes"
	"encoding/json"
	"strings"

	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
)

// A position is one-based. It limits which value in an existing complete
// list may change, never the quantity to generate or the scope of adoption.
func ValidRevisionPoints(points []string, count int) bool {
	if len(points) != count || count <= 0 {
		return false
	}
	seen := make(map[string]bool, len(points))
	for _, point := range points {
		key := strings.ToLower(strings.Join(strings.Fields(point), " "))
		if key == "" || seen[key] || ValidateTitle(point) != nil {
			return false
		}
		seen[key] = true
	}
	return true
}

func validPointChange(s reviewproposal.ContentSelection, before, after []string) bool {
	if !s.Valid() || s.SellingPointPosition == 0 || len(before) != s.SellingPointsCount || !ValidRevisionPoints(after, s.SellingPointsCount) {
		return false
	}
	for i, v := range before {
		if (i+1 == s.SellingPointPosition) != (v != after[i]) {
			return false
		}
	}
	return true
}

func (p *ContentPayload) respectsPosition(values []ContentValue) bool {
	if p.Selection.SellingPointPosition == 0 {
		return true
	}
	if len(p.Before) != 1 || len(values) != 1 {
		return false
	}
	var before, after []string
	return json.Unmarshal([]byte(p.Before[0].Value), &before) == nil && json.Unmarshal([]byte(values[0].Value), &after) == nil && validPointChange(p.Selection, before, after)
}

// ScopedSellingPoints runs before a model action becomes a hashed candidate.
// The caller supplies only a server-authorized, version-bound observation.
func ScopedSellingPoints(s reviewproposal.ContentSelection, base []string, generated string) (string, error) {
	if !s.Valid() || s.SellingPointPosition == 0 || !ValidRevisionPoints(base, s.SellingPointsCount) {
		return "", ErrInvalid
	}
	var points []string
	if json.Unmarshal([]byte(generated), &points) != nil || !ValidRevisionPoints(points, s.SellingPointsCount) {
		return "", ErrInvalid
	}
	next := append([]string(nil), base...)
	i := s.SellingPointPosition - 1
	next[i] = points[i]
	if !validPointChange(s, base, next) {
		return "", ErrInvalid
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if enc.Encode(next) != nil {
		return "", ErrInvalid
	}
	return strings.TrimSuffix(buf.String(), "\n"), nil
}
