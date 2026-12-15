package review

import (
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestPointRevisionScope(t *testing.T) {
	s := reviewproposal.ContentSelection{SellingPoints: true, TargetLanguage: "en-US", SellingPointsCount: 2, SellingPointPosition: 2}
	row := func(v string) []ContentValue { return []ContentValue{{Field: "selling_points", Value: v}} }
	p := ContentPayload{Selection: s, Before: row(`["A","B"]`), After: row(`["A","C"]`)}
	require.True(t, p.valid(1, "pending", false))
	for _, raw := range []string{`["Z","C"]`, `["A"]`, `["A","C","D"]`, `["A","a"]`, `["A","B"]`} {
		p.After = row(raw)
		require.False(t, p.valid(1, "pending", false), raw)
	}
	for _, n := range []int{-1, 3} {
		s.SellingPointPosition = n
		require.False(t, s.Valid())
	}
	s.SellingPointPosition = 1
	s.Title = true
	require.False(t, s.Valid())
}
