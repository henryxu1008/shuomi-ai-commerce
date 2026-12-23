package goalread

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/commercetool"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/research"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/research/analysis"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/selection"
	"github.com/stretchr/testify/require"
)

func TestNoInferredPackOrUnit(t *testing.T) {
	c := analysis.Candidate{Facts: []selection.Fact{
		{Path: "title", Value: json.RawMessage(`"Box 30pc"`)},
		{Path: "attributes.0", Value: json.RawMessage(`{"Name":"pack_size","Value":"2 pieces"}`)},
		{Path: "attributes.1", Value: json.RawMessage(`{"Name":"sales unit","Value":"box"}`)},
	}}
	var r row
	readCatalogFacts(&r, c)
	require.Equal(t, "2 pieces", r.Pack)
	require.Equal(t, "box", r.Unit)
	c.Facts = append(c.Facts, selection.Fact{Path: "attributes.0.uncertainty", Value: json.RawMessage("true")})
	r = row{}
	readCatalogFacts(&r, c)
	require.Empty(t, r.Pack)
	require.Contains(t, r.Gaps, "pack_missing_or_conflicting")
	c.Facts = append(c.Facts, selection.Fact{Path: "specifications", Value: json.RawMessage(`{"package":{"quantity":2},"dimensions":{"unit":"cm"}}`)})
	r = row{}
	readCatalogFacts(&r, c)
	require.Equal(t, "2", r.Pack)
	require.Equal(t, "box", r.Unit)
	c.Facts = append(c.Facts, selection.Fact{Path: "attributes.2", Value: json.RawMessage(`{"Name":"pack","Value":"3"}`)})
	r = row{}
	readCatalogFacts(&r, c)
	require.Empty(t, r.Pack)
	require.Contains(t, r.Gaps, "pack_missing_or_conflicting")
}
func TestPositiveReadbackChecksOriginalSourcesAndNeverLeaksHistoricalAfterRevocation(t *testing.T) {
	r := setup(t, 2)
	if r.samples.Items[1].Observation.Ref.Selection.ItemID < r.samples.Items[0].Observation.Ref.Selection.ItemID {
		r.samples.Items[0], r.samples.Items[1] = r.samples.Items[1], r.samples.Items[0]
	}
	id := uuid.NewString()
	ar := research.AssessmentRef{ID: id, Revision: 1, InputHash: strings.Repeat("a", 64), ContextHash: strings.Repeat("b", 64)}
	r.assessmentCandidate = r.samples.Items[0].ID
	r.assessments.Items = []research.AssessmentView{{ID: id, Revision: 7, At: time.Now().UTC(), Applicability: "CURRENT", Detail: &research.AssessmentDetail{Ref: ar, Market: r.samples.Items[0].Observation.Ref.Selection, RuleVersion: research.CostRuleVersion, Result: research.CostResult{Status: "INSUFFICIENT_INPUT", Fields: []string{"shipping"}}}}}
	r.ok(DiscoverRef(), 0)
	r.ok(SamplesRef(), 1, "s1")
	r.ok(InspectRef(), 2, "s1", "s2")
	r.ok(AssessmentRef(), 3, "s1")
	require.NoError(t, r.g.AuthorizeReadback(r.ctx, r.b, r.observations))
	// A new unrelated sample is not an owner change to a positive saved result.
	r.samples.Items = append([]research.CandidateView{sample(9)}, r.samples.Items...)
	require.NoError(t, r.g.AuthorizeReadback(r.ctx, r.b, r.observations))
	require.Error(t, r.g.Revalidate(r.ctx, r.b, r.observations))
	r.assessments.Items[0].Applicability = "HISTORICAL"
	r.samples.Items[1].Revision++
	require.ErrorIs(t, r.g.AuthorizeReadback(r.ctx, r.b, r.observations), ErrHistorical)
	// Denied inspect after the old assessment must suppress even the history notice.
	r.denyInspect = true
	err := r.g.AuthorizeReadback(r.ctx, r.b, r.observations)
	require.Error(t, err)
	require.False(t, errors.Is(err, ErrHistorical))
	r.denyInspect = false
	// Future unrecognized tools cannot inherit existing history permissions.
	unknown := append([]agent.Observation{}, r.observations...)
	unknown = append(unknown, agent.Observation{Tool: commercetool.ToolRef{ID: "unknown.read", Version: version}})
	require.ErrorIs(t, r.g.AuthorizeReadback(r.ctx, r.b, unknown), agent.ErrInvalid)
	r.samples.Items[2].Observation = nil
	err = r.g.AuthorizeReadback(r.ctx, r.b, r.observations)
	require.Error(t, err)
	require.False(t, errors.Is(err, ErrHistorical))
}
