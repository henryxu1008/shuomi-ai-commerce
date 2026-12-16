package review

import (
	"testing"

	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
	"github.com/stretchr/testify/require"
)

func TestRestoreOnlySelectedCopy(t *testing.T) {
	before := []ContentValue{{"title", "Title"}, {"description", "Base text"}, {"selling_points", `["Old","Previous","Old third"]`}}
	after := []ContentValue{{"title", "New"}, {"description", "Current text"}, {"selling_points", `["A & B","Current","C"]`}}
	sel := reviewproposal.ContentSelection{TargetLanguage: "en-US", Title: true, Description: true, SellingPoints: true, SellingPointsCount: 3}
	parent := Record{Content: &ContentPayload{Selection: sel, Before: before, After: after}}
	targets := CopyTargets{Title: true, Positions: []int{1, 3}}
	base := []ContentValue{after[0], after[2]}
	s, v, err := (CopySource{Targets: targets}).compose(parent, nil, base)
	require.NoError(t, err)
	require.True(t, s.Valid())
	require.Zero(t, s.SellingPointPosition)
	require.Equal(t, []ContentValue{before[0], {"selling_points", `["Old","Current","Old third"]`}}, v)
	require.Equal(t, `["A & B","Current","C"]`, after[2].Value)
	require.True(t, targets.preserves(base, v))
	v[1].Value = `["Old","Changed","Old third"]`
	require.False(t, targets.preserves(base, v))
	require.False(t, CopyTargets{Positions: []int{1, 1}}.Valid())
	require.False(t, CopyTargets{Title: true, Positions: []int{2, 1}}.Valid())
	require.False(t, CopyTargets{Positions: []int{11}}.Valid())
	one := CopyTargets{Positions: []int{2}}
	s, v, err = (CopySource{Targets: one}).compose(parent, nil, after[2:])
	require.NoError(t, err)
	require.True(t, s.SellingPointsOnly())
	require.Equal(t, 2, s.SellingPointPosition)
	require.Equal(t, `["A & B","Previous","C"]`, v[0].Value)
	for _, old := range []string{`["Old"]`, `["Old","Current"]`, `["Old","a  & b"]`, `["Old",""]`, `null`} {
		before[2].Value = old
		_, _, err = (CopySource{Targets: one}).compose(parent, nil, after[2:])
		require.ErrorIs(t, err, ErrConflict, old)
	}
	before[2].Value = `["Old","Previous","Old third"]`
	_, _, err = (CopySource{Targets: one}).compose(parent, nil, []ContentValue{{"selling_points", `["changed","Current","C"]`}})
	require.ErrorIs(t, err, ErrConflict)
	before[0] = after[0]
	_, _, err = (CopySource{Targets: targets}).compose(parent, nil, base)
	require.ErrorIs(t, err, ErrConflict)
	limited := reviewproposal.ContentSelection{TargetLanguage: "en-US", SellingPoints: true, SellingPointsCount: 3, SellingPointPosition: 2}
	require.False(t, targets.allowed(limited))
	require.False(t, CopyTargets{Positions: []int{1, 2}}.allowed(limited))
	require.True(t, one.allowed(limited))
}
