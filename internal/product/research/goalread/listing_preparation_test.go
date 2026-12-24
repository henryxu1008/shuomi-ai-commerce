package goalread

import (
	"encoding/json"
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/commercetool"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/research"
	"github.com/stretchr/testify/require"
)

func TestListingContinuationRequiresCitedComparableSamples(t *testing.T) {
	price := 12.0
	base := output{public: public{Status: "READY", Rows: []row{
		{Ref: "s1", Price: &price, Currency: "USD", Site: "us"}, {Ref: "s2", Price: &price, Currency: "USD", Site: "us"},
	}}, Proof: proof{Goal: "test", Pins: []pin{
		{Choice: &research.AnalysisChoice{}, Product: &agent.SelectionProductRef{}}, {Choice: &research.AnalysisChoice{}, Product: &agent.SelectionProductRef{}},
	}}}
	observation := func(o output) agent.Observation {
		raw, e := json.Marshal(o)
		require.NoError(t, e)
		return agent.Observation{Tool: InspectRef(), CallID: "inspect-one", AuditStatus: commercetool.AuditStatusRecorded, Output: raw}
	}
	source := []agent.ObservationInput{{CallID: "inspect-one", Refs: []string{"s1", "s2"}}}
	require.True(t, HasComparableSampleCitation([]agent.Observation{observation(base)}, source))
	require.False(t, HasComparableSampleCitation([]agent.Observation{observation(base)}, nil))
	require.False(t, HasComparableSampleCitation([]agent.Observation{observation(base)}, []agent.ObservationInput{{CallID: "inspect-one", Refs: []string{"s3"}}}))
	for _, status := range []string{"PRICE_BASIS_INCOMPLETE", "COMPARISON_BASIS_DIFFERS", "SOURCE_NOT_SUPPORTED"} {
		changed := base
		changed.Status = status
		require.False(t, HasComparableSampleCitation([]agent.Observation{observation(changed)}, source), status)
		require.False(t, HasComparableSampleCitation([]agent.Observation{observation(base), observation(changed)}, source), status)
	}
	changed := base
	changed.Incomplete = true
	require.False(t, HasComparableSampleCitation([]agent.Observation{observation(changed)}, source))
	sample := observation(base)
	sample.Tool = SamplesRef()
	require.False(t, HasComparableSampleCitation([]agent.Observation{sample}, source))
}
