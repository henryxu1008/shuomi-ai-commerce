package review

import (
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestRestoreOnlyOnePreviousPoint(t *testing.T) {
	base := []string{"A & B", "Current"}
	r := Record{Content: &ContentPayload{Selection: reviewproposal.ContentSelection{TargetLanguage: "en-US", Title: true, SellingPoints: true}, Before: []ContentValue{{"title", "Title"}, {"selling_points", `["Old","Previous"]`}}, After: []ContentValue{{"title", "New"}, {"selling_points", `["A & B","Current"]`}}}}
	s, v, e := restoredPoint(r, 2, base)
	require.NoError(t, e)
	require.True(t, s.SellingPointsOnly())
	require.Equal(t, 2, s.SellingPointPosition)
	require.Equal(t, 2, s.SellingPointsCount)
	require.Equal(t, `["A & B","Previous"]`, v)
	require.Equal(t, []string{"A & B", "Current"}, base)
	for _, before := range []string{`["Old"]`, `["Old","Current"]`, `["Old","a  & b"]`, `["Old",""]`, `null`} {
		r.Content.Before[1].Value = before
		_, _, err := restoredPoint(r, 2, base)
		require.ErrorIs(t, err, ErrConflict, before)
	}
	r.Content.Before[1].Value = `["Old","Previous"]`
	_, _, err := restoredPoint(r, 2, []string{"changed", "Current"})
	require.ErrorIs(t, err, ErrConflict)
}
